package validate

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/irisbooks/iris/book"
)

// validateAsset parses an assets/**/*.md file and applies structural
// checks. Reuses StructuralAssetIssues for the post-parse rule set so
// CLI callers (iris validate) that already have a parsed Asset don't
// need to re-serialize.
//
// Chart membership of the referenced accounts is left to
// invariants.AssetReferentialIntegrity — that's a stateful check
// against the chart projection.
func validateAsset(path string, body []byte, scale int) (*ParsedPayload, error) {
	// Asset files must end in .md — same rationale as journals: the sync
	// walker (book.IsSyncable) only enumerates assets/**/*.md, so a non-.md
	// asset accepted here would be a server-only ghost. Reject at the write
	// boundary so both definitions agree.
	if !strings.HasSuffix(path, ".md") {
		return nil, &Error{
			Path:   path,
			Issues: []Issue{MsgError("path", "ASSET_EXTENSION", book.MsgAssetExtension, nil)},
		}
	}

	if len(body) == 0 {
		return nil, &Error{
			Path:   path,
			Issues: []Issue{MsgError("body", "", book.MsgBodyEmptyAsset, nil)},
		}
	}

	a, perr := book.ParseAssetBytes(path, body, scale)
	if perr != nil {
		return nil, &Error{Path: path, Issues: classifyAssetParseError(perr)}
	}

	if issues := StructuralAssetIssues(a, scale); len(issues) > 0 {
		return nil, &Error{Path: path, Issues: issues}
	}

	return &ParsedPayload{
		Kind:  KindAsset,
		Path:  path,
		Size:  len(body),
		Asset: &a,
	}, nil
}

// StructuralAssetIssues is the region-neutral, post-parse rule set for
// a single asset. Exposed so file-mode tooling (iris validate) can run
// the same checks as the write-boundary against an already-parsed
// Asset without re-serializing through YAML. Returns nil when the
// asset passes.
//
// Amounts in the messages are written at scale, as the asset file writes
// them ("1234.56"), never the engine's minor units.
func StructuralAssetIssues(a book.Asset, scale int) []Issue {
	var issues []Issue
	for _, limit := range []struct {
		field string
		count int
	}{{"useful_life_months", a.UsefulLifeMonths}, {"schedule", len(a.Schedule)}} {
		if limit.count > book.MaxAssetScheduleRows {
			issues = append(issues, MsgError("frontmatter."+limit.field, "ASSET_SCHEDULE_LIMIT", book.MsgAssetScheduleLimit,
				map[string]any{"field": limit.field, "limit": book.MaxAssetScheduleRows}))
		}
	}

	if strings.TrimSpace(a.Name) == "" {
		issues = append(issues, MsgError("frontmatter.name", "PARSE_ERROR", book.MsgAssetNameMissing, nil))
	}
	if a.AcquisitionDate.IsZero() {
		issues = append(issues, MsgError("frontmatter.acquisition_date", "PARSE_ERROR", book.MsgAssetAcquisitionDateMissing, nil))
	}
	if a.AcquisitionCost <= 0 {
		issues = append(issues, MsgError("frontmatter.acquisition_cost", "PARSE_ERROR", book.MsgAssetAcquisitionCostNonPositive,
			map[string]any{"got": a.AcquisitionCost}))
	}
	if a.SalvageValue < 0 {
		issues = append(issues, MsgError("frontmatter.salvage_value", "PARSE_ERROR", book.MsgAssetSalvageNegative,
			map[string]any{"got": book.FormatDecimalAmount(a.SalvageValue, scale)}))
	}
	if a.AcquisitionCost > 0 && a.SalvageValue > a.AcquisitionCost {
		issues = append(issues, MsgError("frontmatter.salvage_value", "PARSE_ERROR", book.MsgAssetSalvageExceedsCost,
			map[string]any{"salvage": book.FormatDecimalAmount(a.SalvageValue, scale), "cost": book.FormatDecimalAmount(a.AcquisitionCost, scale)}))
	}

	if a.Method == "" {
		issues = append(issues, MsgError("frontmatter.method", "PARSE_ERROR", book.MsgAssetMethodMissing, nil))
	} else if !a.Method.IsValid() {
		issues = append(issues, MsgError("frontmatter.method", "PARSE_ERROR", book.MsgAssetMethodInvalid,
			map[string]any{"got": string(a.Method), "allowed": assetMethodList()}))
	} else {
		switch a.Method {
		case book.AssetMethodExpensed:
			if a.UsefulLifeMonths != 0 {
				issues = append(issues, MsgError("frontmatter.useful_life_months", "PARSE_ERROR",
					book.MsgAssetUsefulLifeForExpensed,
					map[string]any{"got": a.UsefulLifeMonths}))
			}
		case book.AssetMethodDecliningBalance:
			if a.UsefulLifeMonths <= 0 {
				issues = append(issues, MsgError("frontmatter.useful_life_months", "PARSE_ERROR",
					book.MsgAssetUsefulLifeRequired,
					map[string]any{"method": string(a.Method)}))
			}
			// The engine has no declining-balance math — where the
			// switch falls is a jurisdictional rule — so the method
			// label requires a recorded table (a region-overlay recipe
			// writes one, with provenance the validator replays).
			if len(a.Schedule) == 0 {
				issues = append(issues, MsgError("frontmatter.schedule", "PARSE_ERROR",
					book.MsgAssetScheduleRequired, map[string]any{"method": string(a.Method)}))
			}
		default:
			if a.UsefulLifeMonths <= 0 {
				issues = append(issues, MsgError("frontmatter.useful_life_months", "PARSE_ERROR",
					book.MsgAssetUsefulLifeRequired,
					map[string]any{"method": string(a.Method)}))
			}
		}
	}

	issues = append(issues, scheduleIssues(a, scale)...)
	if src := a.ScheduleSource; src != nil {
		// Provenance is only meaningful with a table to replay, and only
		// complete when it names what to replay. The replay itself runs
		// in the region overlay (iris/overlay), which is where the recipe
		// lives; here the shape is what can be checked without it.
		if len(a.Schedule) == 0 {
			issues = append(issues, MsgError("frontmatter.schedule_source", "PARSE_ERROR",
				book.MsgAssetScheduleSourceWithoutSchedule, nil))
		}
		if strings.TrimSpace(src.Overlay) == "" || strings.TrimSpace(src.Recipe) == "" {
			issues = append(issues, MsgError("frontmatter.schedule_source", "PARSE_ERROR",
				book.MsgAssetScheduleSourceIncomplete,
				map[string]any{"overlay": fmt.Sprintf("%q", src.Overlay), "recipe": fmt.Sprintf("%q", src.Recipe)}))
		}
	}

	requireAccount := func(field, val string) {
		if strings.TrimSpace(val) == "" {
			issues = append(issues, MsgError("frontmatter."+field, "PARSE_ERROR", book.MsgAssetAccountMissing,
				map[string]any{"field": field}))
		}
	}
	requireAccount("asset_account", a.AssetAccount)
	requireAccount("depreciation_expense_account", a.DepreciationExpenseAccount)
	requireAccount("accumulated_depreciation_account", a.AccumulatedDepreciationAccount)

	if a.Disposal != nil {
		if a.Disposal.Date.IsZero() {
			issues = append(issues, MsgError("frontmatter.disposal.date", "PARSE_ERROR",
				book.MsgAssetDisposalDateMissing, nil))
		}
		if a.Disposal.Proceeds < 0 {
			issues = append(issues, MsgError("frontmatter.disposal.proceeds", "PARSE_ERROR",
				book.MsgAssetDisposalProceedsNegative,
				map[string]any{"got": a.Disposal.Proceeds}))
		}
		if !a.Disposal.Date.IsZero() && !a.AcquisitionDate.IsZero() &&
			a.Disposal.Date.Before(a.AcquisitionDate.Time) {
			issues = append(issues, MsgError("frontmatter.disposal.date", "PARSE_ERROR",
				book.MsgAssetDisposalBeforeAcquisition,
				map[string]any{
					"disposal": a.Disposal.Date.Format("2006-01-02"),
					"acquired": a.AcquisitionDate.Format("2006-01-02"),
				}))
		}
	}

	return issues
}

// scheduleIssues checks a recorded depreciation table. A recorded
// schedule is authoritative — the engine emits it verbatim — so these
// are the only checks standing between an LLM-composed table and the
// books.
//
// What this deliberately CANNOT check: whether a two-phase switch
// landed in the right period. A table that switches a year late still
// ascends and still sums to (cost - salvage), because the final row
// absorbs the remainder. The sum invariant is blind exactly where
// carry-forward arithmetic is weakest, which is why the engine offers
// DecliningTable / StraightLineTable rather than leaving the caller to
// multiply by hand.
func scheduleIssues(a book.Asset, scale int) []Issue {
	if len(a.Schedule) == 0 || len(a.Schedule) > book.MaxAssetScheduleRows {
		return nil
	}

	var issues []Issue

	// expensed is computed as a single write-off row in the acquisition
	// month; a recorded table would replace or double that write-off.
	if a.Method == book.AssetMethodExpensed {
		issues = append(issues, MsgError("frontmatter.schedule", "PARSE_ERROR",
			book.MsgAssetScheduleForExpensed, nil))
	}

	acqMonth := monthFloor(a.AcquisitionDate.Time)

	// lastMonth is the final month the asset may depreciate in:
	// acquisition month + useful_life_months - 1. Zero when the life
	// isn't set (another rule already flagged that), which disables the
	// range check rather than reporting a bogus window.
	var lastMonth time.Time
	if a.UsefulLifeMonths > 0 && a.UsefulLifeMonths <= book.MaxAssetScheduleRows && !a.AcquisitionDate.IsZero() {
		lastMonth = acqMonth.AddDate(0, a.UsefulLifeMonths-1, 0)
	}

	var disposalMonth time.Time
	if a.Disposal != nil && !a.Disposal.Date.IsZero() {
		disposalMonth = monthFloor(a.Disposal.Date.Time)
	}

	var total big.Int
	var prev time.Time
	for i, r := range a.Schedule {
		p := monthFloor(r.Period.Time)
		total.Add(&total, big.NewInt(r.Amount))

		if i > 0 && !p.After(prev) {
			issues = append(issues, MsgError("frontmatter.schedule", "PARSE_ERROR",
				book.MsgAssetScheduleNotAscending,
				map[string]any{"prev": prev.Format("2006-01"), "got": p.Format("2006-01")}))
		}
		prev = p

		if r.Amount < 0 {
			issues = append(issues, MsgError("frontmatter.schedule", "PARSE_ERROR",
				book.MsgAssetScheduleAmountNegative,
				map[string]any{"period": p.Format("2006-01"), "got": r.Amount}))
		}
		if !a.AcquisitionDate.IsZero() && p.Before(acqMonth) {
			issues = append(issues, MsgError("frontmatter.schedule", "PARSE_ERROR",
				book.MsgAssetScheduleBeforeAcquisition,
				map[string]any{"period": p.Format("2006-01"), "acquired": acqMonth.Format("2006-01")}))
		}
		if !lastMonth.IsZero() && p.After(lastMonth) {
			issues = append(issues, MsgError("frontmatter.schedule", "PARSE_ERROR",
				book.MsgAssetScheduleBeyondLife,
				map[string]any{"period": p.Format("2006-01"), "last": lastMonth.Format("2006-01")}))
		}
		if !disposalMonth.IsZero() && p.After(disposalMonth) {
			issues = append(issues, MsgError("frontmatter.schedule", "PARSE_ERROR",
				book.MsgAssetScheduleAfterDisposal,
				map[string]any{"period": p.Format("2006-01"), "disposed": disposalMonth.Format("2006-01")}))
		}
	}

	// The totals check only means something once the cost/salvage pair
	// is itself sane — otherwise it piles a derived complaint on top of
	// the real one. A disposed asset's table stops at disposal and leaves
	// the remainder as its disposal book value, so it may fall short of
	// the depreciable amount — never exceed it.
	if a.Method != book.AssetMethodExpensed &&
		a.AcquisitionCost > 0 && a.SalvageValue >= 0 && a.SalvageValue <= a.AcquisitionCost {
		want := a.AcquisitionCost - a.SalvageValue
		cmp := total.Cmp(big.NewInt(want))
		diff := new(big.Int).Sub(&total, big.NewInt(want))
		decimal := func(n *big.Int) string {
			s, _ := book.FormatDecimalDigits(n.String(), scale)
			return s
		}
		args := map[string]any{"total": decimal(&total), "want": decimal(big.NewInt(want)), "diff": decimal(diff)}
		switch {
		case !disposalMonth.IsZero() && cmp > 0:
			issues = append(issues, MsgError("frontmatter.schedule", "PARSE_ERROR",
				book.MsgAssetScheduleExceedsTotal, args))
		case disposalMonth.IsZero() && cmp != 0:
			issues = append(issues, MsgError("frontmatter.schedule", "PARSE_ERROR",
				book.MsgAssetScheduleTotalMismatch, args))
		}
	}

	return issues
}

// monthFloor returns midnight UTC on the first of t's calendar month,
// mirroring the engine's canonicalization so period comparisons here
// and in accounting/asset agree.
func monthFloor(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// assetMethodList returns the spec'd methods as a comma-separated string
// for inclusion in error messages.
func assetMethodList() string {
	ms := book.ValidAssetMethods()
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = string(m)
	}
	return strings.Join(out, ", ")
}

// classifyAssetParseError maps the parser's error into field-level
// Issues, matching the journal-side helper.
func classifyAssetParseError(err error) []Issue {
	switch {
	case errors.Is(err, book.ErrMissingFrontmatter):
		return []Issue{MsgError("frontmatter", "", book.MsgFrontmatterMissing, nil)}
	case errors.Is(err, book.ErrUnterminatedFrontmatter):
		return []Issue{MsgError("frontmatter", "", book.MsgFrontmatterUnterminated, nil)}
	case errors.Is(err, book.ErrEmptyFrontmatter):
		return []Issue{MsgError("frontmatter", "", book.MsgFrontmatterEmpty, nil)}
	default:
		// Left un-coded: external yaml.v3 text, nothing to localize.
		msg := err.Error()
		if i := strings.Index(msg, ": "); i > 0 && strings.HasSuffix(msg[:i], ".md") {
			msg = strings.TrimSpace(msg[i+1:])
		}
		return []Issue{{Field: "frontmatter", Message: msg}}
	}
}
