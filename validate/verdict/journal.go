package verdict

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/validate"
)

// minPlausibleYear is the floor for the inside-FY check. Year 0 is the only
// impossible value (Go time.Date treats it as -0001 BC), so we accept anything
// from 1 AD onward — historical books backfilling pre-2000 entries should not
// be blocked.
const minPlausibleYear = 1

// futureYearBuffer is how many calendar years past "now" the inside-FY check
// tolerates. One year buffer covers fiscal-year-end books drafting next-year
// entries early.
const futureYearBuffer = 1

// OfflineJournalChecks runs every per-payload journal invariant that can decide
// without server state. Used by `iris validate` so the user sees server-side
// rejection causes (MISSING_REF, DATE_OUT_OF_RANGE, PATH_DATE_MISMATCH) before
// the bytes ever leave the disk.
//
// The DSQL-backed checks (JournalAccountsExist's strict_accounts gate) are NOT
// included — they read book_config_projection. Account existence against the
// chart-of-accounts file is already handled by accounting.ValidateJournal at
// the CLI layer, so the bookmsg.AccountNotInChart issue surfaces with the same code
// the server would emit for an UNKNOWN_ACCOUNT rejection.
//
// rawAttachmentExists is called once per raw/* attachment referenced from the
// journal. Pass a function that stats the local file system (CLI) or `nil` to
// skip the check.
//
// now is the book's today (book.Today).
func OfflineJournalChecks(
	payload *validate.ParsedPayload,
	rawAttachmentExists func(rawPath string) bool,
	now time.Time,
) []validate.Issue {
	if payload == nil || payload.Journal == nil {
		return nil
	}

	var out []validate.Issue

	// MISSING_REF — each raw/* attachment must already exist on disk.
	// Mirrors JournalSourceRef. Empty rawAttachmentExists means skip
	// (caller doesn't know how to check existence).
	if rawAttachmentExists != nil {
		for i, a := range payload.Journal.Attachments {
			if !strings.HasPrefix(a.Path, book.DirRaw+"/") {
				continue
			}
			if rawAttachmentExists(a.Path) {
				continue
			}
			collectViolationIssues(&out, JournalSourceRefVerdict(payload.Path, a.Path, i, false))
		}
	}

	// PATH_DATE_MISMATCH (warning) — the dated folder vs the date in the
	// file. Reuses the live invariant's verdict but downgrades to warning per
	// architecture/2026-05-06-conventions-over-validators.md.
	if v := JournalFolderVerdict(payload); v != nil {
		var violation *Violation
		if errors.As(v, &violation) {
			for _, iss := range violation.Issues {
				iss.Severity = validate.SeverityWarning
				out = append(out, iss)
			}
		}
	}

	// DATE_OUT_OF_RANGE — date.Year outside [minPlausibleYear, now+buffer].
	collectViolationIssues(&out, JournalDateInsideFYVerdict(payload, now))

	return out
}

// JournalSourceRefVerdict is the pure pass/fail decision behind the
// JournalSourceRef invariant; tests drive it without a DB. Returns `error` —
// true-nil on pass, *Violation boxed into the interface on fail.
func JournalSourceRefVerdict(path, ref string, index int, exists bool) error {
	if exists {
		return nil
	}
	return &Violation{
		Code: "MISSING_REF",
		Path: path,
		Issues: []validate.Issue{validate.MsgError(
			fmt.Sprintf("attachments[%d].path", index), "MISSING_REF", bookmsg.MissingRefForward,
			map[string]any{"ref": ref},
		)},
	}
}

// JournalFolderVerdict is the pure decision behind the
// JournalDateMatchesFolder invariant: a journal filed under a
// journals/YYYY-MM/ folder must be dated in that month. Paths without a
// month folder pass — the engine is path-agnostic.
func JournalFolderVerdict(payload *validate.ParsedPayload) error {
	if y, m, ok := FolderMonth(payload.Path); ok {
		return JournalDateMatchesMonthFolderVerdict(payload, y, m)
	}
	return nil
}

// JournalDateMatchesMonthFolderVerdict checks a journal filed under
// journals/YYYY-MM/ against its date: the folder must be the date's
// calendar month.
func JournalDateMatchesMonthFolderVerdict(payload *validate.ParsedPayload, year, month int) error {
	d := payload.Journal.Date.Time
	if d.Year() == year && int(d.Month()) == month {
		return nil
	}
	return &Violation{
		Code: "PATH_DATE_MISMATCH",
		Path: payload.Path,
		Issues: []validate.Issue{validate.MsgError(
			"date", "PATH_DATE_MISMATCH", bookmsg.PathMonthMismatch,
			map[string]any{
				"date":   d.Format("2006-01-02"),
				"folder": fmt.Sprintf("%s/%04d-%02d", book.DirJournals, year, month),
				"want":   book.CanonicalJournalDir(d),
			},
		)},
	}
}

// JournalDateInsideFYVerdict is the pure decision behind
// JournalDateInsideFiscalYear: date.Year ∈ [minPlausibleYear,
// now.Year()+futureYearBuffer].
func JournalDateInsideFYVerdict(payload *validate.ParsedPayload, now time.Time) error {
	yr := payload.Journal.Date.Time.Year()
	minYr := minPlausibleYear
	maxYr := now.Year() + futureYearBuffer
	if yr >= minYr && yr <= maxYr {
		return nil
	}
	return &Violation{
		Code: "DATE_OUT_OF_RANGE",
		Path: payload.Path,
		Issues: []validate.Issue{validate.MsgError(
			"date", "DATE_OUT_OF_RANGE", bookmsg.DateOutOfRange,
			map[string]any{
				"date": payload.Journal.Date.Time.Format("2006-01-02"),
				"min":  minYr,
				"max":  maxYr,
			},
		)},
	}
}

// FolderMonth parses the canonical "journals/YYYY-MM/..." folder, returning
// the calendar year and month. Only an exact YYYY-MM segment with a month in
// 1..12 qualifies; anything else is a legacy or free-form folder.
func FolderMonth(path string) (year, month int, ok bool) {
	parts := strings.Split(path, "/")
	if len(parts) < 3 || parts[0] != book.DirJournals {
		return 0, 0, false
	}
	seg := parts[1]
	if len(seg) != 7 || seg[4] != '-' {
		return 0, 0, false
	}
	y, err := strconv.Atoi(seg[:4])
	if err != nil || y < 1900 || y > 9999 {
		return 0, 0, false
	}
	m, err := strconv.Atoi(seg[5:])
	if err != nil || m < 1 || m > 12 {
		return 0, 0, false
	}
	return y, m, true
}
