package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/irisbooks/iris/accounting/asset"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/validate"
)

// cmdAsset dispatches `iris asset <subcommand>`. All subcommands are
// jurisdiction-neutral — region-specific behavior is selected
// internally via book.yaml.region. There is no `iris jp asset …`
// namespace.
func cmdAsset(e *env, args []string) int {
	return dispatch(e, "iris asset", assetSubcommands, args, printAssetUsage)
}

var assetSubcommands = []cmd{
	{name: "depreciate", run: cmdAssetDepreciate},
	{name: "schedule", run: cmdAssetSchedule},
}

func printAssetUsage(w io.Writer) {
	fmt.Fprintln(w, "iris asset — fixed-asset depreciation and reporting")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Usage: iris asset <subcommand> [flags] [book-path]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Subcommands:")
	fmt.Fprintln(w, "  depreciate  Preview depreciation drafts, annual or --month; --apply writes them")
	fmt.Fprintln(w, "  schedule    Print a per-asset depreciation schedule summary")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Universal CSV export is at `iris export assets`.")
	fmt.Fprintln(w, "Run 'iris asset <subcommand> -h' for flags.")
}

// cmdAssetDepreciate implements `iris asset depreciate`, in one of two
// cadences. It is a calculation: it previews by default and writes the
// proposed drafts only with --apply.
//
//   - `--month YYYY-MM` proposes one draft-status journal per asset
//     whose schedule covers the month, under
//     journals/YYYY-MM/auto/dep-<basename>.md (canonical placement
//     for the month-end date). The cadence for books that close monthly.
//   - Without --month it proposes one FY-total journal per asset for the
//     book's fiscal year, dated the year's last day, under
//     journals/YYYY-MM/auto/dep-annual-<basename>.md. The
//     cadence for books that record depreciation once at year end.
//     The amount is the sum of the engine's monthly schedule over the
//     FY, so mid-year acquisitions prorate by month exactly as the
//     monthly cadence would.
//
// Each journal carries two lines:
//
//	D depreciation_expense_account
//	C accumulated_depreciation_account
//
// Journals at existing paths are NOT overwritten — running the command
// twice is safe and skips already-proposed entries. To regenerate,
// delete the target file first.
//
// The two cadences refuse to mix within one fiscal year: --year refuses
// the whole run when any asset already has a monthly dep-*.md in the
// target FY, and --month refuses when the FY already holds a
// dep-annual-*.md — the guard is path-based, all-or-nothing, and names
// the conflicting files. One cadence per book per fiscal year.
func cmdAssetDepreciate(e *env, args []string) int {
	fs := flag.NewFlagSet("iris asset depreciate", flag.ContinueOnError)
	monthStr := fs.String("month", "", "Month to depreciate (YYYY-MM), in the book's fiscal year. Default: one fiscal-year total per asset.")
	apply := fs.Bool("apply", false, "Write the proposed draft journals; without it nothing is written")
	asJSON := addJSONFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: iris asset depreciate [--month YYYY-MM] [--apply] [--json] [book-path]")
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "Calculates depreciation journals as drafts. Without --apply it only previews")
		fmt.Fprintln(fs.Output(), "and changes nothing; --apply writes the drafts. It never posts or syncs.")
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "By default it proposes one total per asset for the book's fiscal year, dated")
		fmt.Fprintln(fs.Output(), "the year's last day (dep-annual-<basename>.md), for books that record")
		fmt.Fprintln(fs.Output(), "depreciation once at year end. --month proposes a draft under")
		fmt.Fprintln(fs.Output(), "journals/YYYY-MM/auto/dep-<basename>.md for each asset whose schedule covers")
		fmt.Fprintln(fs.Output(), "that month. The two cadences refuse to mix within one fiscal year. A draft")
		fmt.Fprintln(fs.Output(), "already on disk is left as it is; delete it to propose it again.")
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "Flags:")
		fs.PrintDefaults()
	}
	if err := parseBookFlags(e, fs, args, 0); err != nil {
		return flagExitCode(err)
	}
	annual := *monthStr == ""
	var periodStart time.Time
	if *monthStr != "" {
		var err error
		periodStart, err = time.Parse("2006-01", *monthStr)
		if err != nil {
			fmt.Fprintf(e.Err, "iris asset depreciate: invalid --month %q (expected YYYY-MM): %v\n", *monthStr, err)
			return 2
		}
	}
	if fs.NArg() > 1 {
		fs.Usage()
		return 2
	}
	arg := ""
	if fs.NArg() == 1 {
		arg = fs.Arg(0)
	}
	bookPath, rc := resolveBookPath("iris asset depreciate", arg, e.Err)
	if rc != 0 {
		return rc
	}
	if !book.IsBook(bookPath) {
		fmt.Fprintf(e.Err, "iris asset depreciate: %v\n", &book.NotBookError{Path: bookPath})
		return 1
	}
	unlock, err := book.LockSync(bookPath)
	if err != nil {
		fmt.Fprintf(e.Err, "iris asset depreciate: %v\n", err)
		return 1
	}
	defer unlock()
	if err := book.EnsureWritable(bookPath); err != nil {
		fmt.Fprintln(e.Err, err)
		return 1
	}
	cfg, err := book.ParseConfigFile(filepath.Join(bookPath, book.FileBook))
	if err != nil {
		fmt.Fprintf(e.Err, "iris asset depreciate: load book: %v\n", err)
		return 1
	}
	fy, _, _ := bookYearRange(cfg)
	if !annual {
		fy = book.FiscalYearForDate(periodStart, cfg.FiscalStartMonth)
	}
	if fy < 1 || fy > 9998 || (cfg.FiscalYear != 0 && fy != cfg.FiscalYear) {
		fmt.Fprintf(e.Err, "iris asset depreciate: requested FY %d is outside this book's FY %d; use the matching year's book\n", fy, cfg.FiscalYear)
		return 1
	}
	if closedFYsForLockedBook(bookPath)[fy] {
		fmt.Fprintf(e.Err, "iris asset depreciate: FY %d is sealed; reopen it before writing proposals\n", fy)
		return 1
	}
	assets, err := loadAllAssets(bookPath)
	if err != nil {
		fmt.Fprintf(e.Err, "iris asset depreciate: load assets: %v\n", err)
		return 1
	}
	res := assetDepreciationResult{Cadence: "monthly", FiscalYear: fy, Currency: cfg.Currency, Applied: *apply,
		Proposals: []assetDepreciationEntry{}, Skipped: []assetDepreciationEntry{}, Failed: []assetDepreciationFailure{}}
	if annual {
		res.Cadence = "annual"
		res.Date = book.FiscalYearLastDay(fy, cfg.FiscalStartMonth).Format("2006-01-02")
	} else {
		res.Month = periodStart.Format("2006-01")
		res.Date = periodStart.AddDate(0, 1, -1).Format("2006-01-02")
	}
	// Progress lines are the text result; with --json the result is res.
	var w io.Writer = e.Out
	if *asJSON {
		w = io.Discard
	}
	if len(assets) == 0 {
		fmt.Fprintf(w, "No assets found under %s/assets/\n", bookPath)
		return assetDepreciationDone(e, &res, *asJSON)
	}

	// Refuse the depreciation run when any asset has structural or
	// regional-regime errors. Producing journal entries from a broken
	// asset would propagate the error into the books.
	if rc := refuseOnAssetErrors(e, bookPath, cfg, assets); rc != 0 {
		return rc
	}

	if annual {
		return runAnnualDepreciation(e, bookPath, cfg, assets, fy, &res, w, *asJSON)
	}

	if conflicts := monthlyDepreciation(e, bookPath, cfg, assets, periodStart, &res, w); len(conflicts) > 0 {
		refuseCadenceMix(e, fmt.Sprintf("FY%d already has annual depreciation entries", fy), conflicts)
		return 1
	}
	fmt.Fprintf(w, "\nDepreciation for %s — %s, skipped %d existing, %d assets with no activity.\n",
		periodStart.Format("January 2006"), res.proposedCount(), len(res.Skipped), res.NoActivity)
	return assetDepreciationDone(e, &res, *asJSON)
}

// monthlyDepreciation is one month's run, shared with iris view's Fixed
// assets: it fills res, writing the drafts when res.Applied, or returns the
// annual entries already in the year that refuse it (the two cadences would
// count the year twice) and leaves res empty.
func monthlyDepreciation(e *env, bookPath string, cfg book.Config, assets []book.Asset, periodStart time.Time, res *assetDepreciationResult, w io.Writer) []string {
	fy := book.FiscalYearForDate(periodStart, cfg.FiscalStartMonth)
	if conflicts := existingAnnualDepJournals(bookPath, cfg, assets, fy); len(conflicts) > 0 {
		return conflicts
	}
	monthLabel := periodStart.Format("January 2006")
	year, month := periodStart.Year(), periodStart.Month()
	lastDay := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC)

	for _, a := range assets {
		amount, err := asset.MonthlyDepreciation(a, periodStart)
		if err != nil {
			fmt.Fprintf(e.Err, "  %s: %v\n", a.FilePath, err)
			res.fail(bookPath, a, err)
			continue
		}
		if amount <= 0 {
			res.NoActivity++
			continue
		}
		basename := strings.TrimSuffix(filepath.Base(a.FilePath), ".md")
		if rel, ok := existingDepJournal(bookPath, lastDay, basename, false); ok {
			fmt.Fprintf(w, "  skip (exists): %s\n", rel)
			res.Skipped = append(res.Skipped, assetDepreciationEntry{Path: filepath.ToSlash(rel), Asset: assetRelPath(bookPath, a)})
			continue
		}
		j := buildDepreciationJournal(a, basename, amount, book.NewDate(year, month, lastDay.Day()), monthLabel, "Monthly")
		res.propose(bookPath, cfg, a, depJournalRel(lastDay, basename, false), j, amount, w, e.Err)
	}
	return nil
}

// assetDepreciationResult is what `iris asset depreciate --json` prints:
// the run's proposals (written when applied is true), the ones already on
// disk, and the assets it could not compute or write (which the text output
// reports on stderr without failing the run). Amounts are decimal strings
// in the book currency; paths are book-relative with forward slashes.
type assetDepreciationResult struct {
	Cadence    string                     `json:"cadence"` // monthly | annual
	FiscalYear int                        `json:"fiscalYear"`
	Month      string                     `json:"month,omitempty"` // monthly only, YYYY-MM
	Date       string                     `json:"date"`            // the entries' date
	Currency   string                     `json:"currency"`
	Applied    bool                       `json:"applied"`
	Proposals  []assetDepreciationEntry   `json:"proposals"`
	Skipped    []assetDepreciationEntry   `json:"skipped"`
	NoActivity int                        `json:"noActivity"`
	Failed     []assetDepreciationFailure `json:"failed"`
}

type assetDepreciationEntry struct {
	Path   string `json:"path"`
	Asset  string `json:"asset"`
	Amount string `json:"amount,omitempty"` // proposals only
}

// propose records one draft journal and, when the run applies, writes it
// to relPath. A failed write is reported under failed, not proposals, and
// told on errOut.
func (r *assetDepreciationResult) propose(bookPath string, cfg book.Config, a book.Asset, relPath string, j book.Journal, amount int64, w, errOut io.Writer) {
	formatted := book.FormatDecimalAmount(amount, cfg.Scale)
	verb := "would write"
	if r.Applied {
		if err := book.WriteJournal(filepath.Join(bookPath, relPath), j, cfg.Scale, book.Units{}); err != nil {
			fmt.Fprintf(errOut, "  %s: write: %v\n", relPath, err)
			r.fail(bookPath, a, fmt.Errorf("write %s: %w", filepath.ToSlash(relPath), err))
			return
		}
		verb = "wrote"
	}
	fmt.Fprintf(w, "  %s: %s (%s)\n", verb, relPath, formatted)
	r.Proposals = append(r.Proposals, assetDepreciationEntry{Path: filepath.ToSlash(relPath), Asset: assetRelPath(bookPath, a), Amount: formatted})
}

// proposedCount is the summary's count: "wrote N", or "would write N" for
// a preview.
func (r *assetDepreciationResult) proposedCount() string {
	if r.Applied {
		return fmt.Sprintf("wrote %d", len(r.Proposals))
	}
	return fmt.Sprintf("would write %d", len(r.Proposals))
}

type assetDepreciationFailure struct {
	Asset string `json:"asset"`
	Error string `json:"error"`
}

func (r *assetDepreciationResult) fail(bookPath string, a book.Asset, err error) {
	r.Failed = append(r.Failed, assetDepreciationFailure{Asset: assetRelPath(bookPath, a), Error: err.Error()})
}

// assetDepreciationDone finishes a run that got past its refusals: the
// JSON result, or the text closing hint.
func assetDepreciationDone(e *env, r *assetDepreciationResult, asJSON bool) int {
	if asJSON {
		return emitJSON(e, r)
	}
	switch {
	case len(r.Proposals) == 0:
	case !r.Applied:
		fmt.Fprintln(e.Out, "Nothing was written. Run again with --apply to write these drafts.")
	default:
		fmt.Fprintln(e.Out, "Review each proposed journal and change `status: draft` to `posted` when satisfied.")
	}
	return 0
}

func assetRelPath(bookPath string, a book.Asset) string {
	rel, err := filepath.Rel(bookPath, a.FilePath)
	if err != nil {
		return filepath.ToSlash(a.FilePath)
	}
	return filepath.ToSlash(rel)
}

// runAnnualDepreciation proposes one FY-total draft per asset, dated the
// fiscal year's last day — the single entry a book that records
// depreciation once a year makes at close. Amounts sum the engine's
// month-granular schedule over the FY window, so mid-year acquisitions
// prorate by month exactly as twelve monthly runs would; the annual entry
// and a full year of monthly entries always total the same.
func runAnnualDepreciation(e *env, bookPath string, cfg book.Config, assets []book.Asset, year int, res *assetDepreciationResult, w io.Writer, asJSON bool) int {
	if conflicts := annualDepreciation(e, bookPath, cfg, assets, year, res, w); len(conflicts) > 0 {
		refuseCadenceMix(e, fmt.Sprintf("FY%d already has monthly depreciation entries", year), conflicts)
		return 1
	}
	return assetDepreciationDone(e, res, asJSON)
}

// annualDepreciation is the annual run itself, shared with iris view's Fixed
// assets: it fills res, writing the drafts when res.Applied, or returns the
// monthly drafts already in the year that refuse it and leaves res empty.
func annualDepreciation(e *env, bookPath string, cfg book.Config, assets []book.Asset, year int, res *assetDepreciationResult, w io.Writer) []string {
	if conflicts := existingMonthlyDepJournals(bookPath, cfg, assets, year); len(conflicts) > 0 {
		return conflicts
	}
	fyStart, fyEnd := book.FiscalYearRange(year, cfg.FiscalStartMonth)
	fyLastDay := fyEnd.AddDate(0, 0, -1)
	label := fmt.Sprintf("FY%d", year)

	for _, a := range assets {
		s, err := asset.ComputeSchedule(a)
		if err != nil {
			fmt.Fprintf(e.Err, "  %s: %v\n", a.FilePath, err)
			res.fail(bookPath, a, err)
			continue
		}
		var amount int64
		for _, item := range s.Entries {
			if !item.Period.Before(fyStart) && item.Period.Before(fyEnd) {
				amount += item.Amount
			}
		}
		if amount <= 0 {
			res.NoActivity++
			continue
		}
		basename := strings.TrimSuffix(filepath.Base(a.FilePath), ".md")
		if rel, ok := existingDepJournal(bookPath, fyLastDay, basename, true); ok {
			fmt.Fprintf(w, "  skip (exists): %s\n", rel)
			res.Skipped = append(res.Skipped, assetDepreciationEntry{Path: filepath.ToSlash(rel), Asset: assetRelPath(bookPath, a)})
			continue
		}
		j := buildDepreciationJournal(a, basename, amount,
			book.NewDate(fyLastDay.Year(), fyLastDay.Month(), fyLastDay.Day()), label, "Annual")
		res.propose(bookPath, cfg, a, depJournalRel(fyLastDay, basename, true), j, amount, w, e.Err)
	}
	fmt.Fprintf(w, "\nAnnual depreciation for %s — %s, skipped %d existing, %d assets with no activity.\n",
		label, res.proposedCount(), len(res.Skipped), res.NoActivity)
	return nil
}

// depJournalRel returns the canonical book-relative path of a
// depreciation proposal. The month directory comes from the entry's
// date; the cadence is encoded in the filename (dep-<basename>.md
// monthly, dep-annual-<basename>.md yearly) so the two cadences are
// never ambiguous by path — the mixed-cadence guards rely on that.
func depJournalRel(dated time.Time, basename string, annual bool) string {
	return filepath.Join(filepath.FromSlash(book.CanonicalJournalDir(dated)), "auto", depJournalName(basename, annual))
}

func depJournalName(basename string, annual bool) string {
	if annual {
		return "dep-annual-" + basename + ".md"
	}
	return "dep-" + basename + ".md"
}

// existingDepJournal reports the proposal already on disk for this asset,
// cadence and date, if any.
func existingDepJournal(bookPath string, dated time.Time, basename string, annual bool) (string, bool) {
	rel := depJournalRel(dated, basename, annual)
	if _, err := os.Stat(filepath.Join(bookPath, rel)); err == nil {
		return rel, true
	}
	return "", false
}

// existingAnnualDepJournals lists the annual depreciation proposals
// already on disk for fy.
func existingAnnualDepJournals(bookPath string, cfg book.Config, assets []book.Asset, fy int) []string {
	fyLast := book.FiscalYearLastDay(fy, cfg.FiscalStartMonth)
	var found []string
	for _, a := range assets {
		basename := strings.TrimSuffix(filepath.Base(a.FilePath), ".md")
		if rel, ok := existingDepJournal(bookPath, fyLast, basename, true); ok {
			found = append(found, rel)
		}
	}
	return found
}

// existingMonthlyDepJournals lists the monthly depreciation proposals
// already on disk anywhere inside fy, checking all twelve months.
func existingMonthlyDepJournals(bookPath string, cfg book.Config, assets []book.Asset, fy int) []string {
	fyStart, fyEnd := book.FiscalYearRange(fy, cfg.FiscalStartMonth)
	var found []string
	for _, a := range assets {
		basename := strings.TrimSuffix(filepath.Base(a.FilePath), ".md")
		for m := fyStart; m.Before(fyEnd); m = m.AddDate(0, 1, 0) {
			monthEnd := time.Date(m.Year(), m.Month()+1, 0, 0, 0, 0, 0, time.UTC)
			if rel, ok := existingDepJournal(bookPath, monthEnd, basename, false); ok {
				found = append(found, rel)
			}
		}
	}
	return found
}

// refuseCadenceMix prints the conflicting proposal paths and the
// one-cadence-per-FY rule. All-or-nothing: a run that would mix
// cadences writes nothing.
func refuseCadenceMix(e *env, headline string, conflicts []string) {
	fmt.Fprintf(e.Err, "iris asset depreciate: %s; refusing to mix cadences.\n", headline)
	for _, c := range conflicts {
		fmt.Fprintf(e.Err, "  %s\n", c)
	}
	fmt.Fprintln(e.Err, "Pick one cadence per fiscal year — keep using the cadence the listed files belong to, or delete them (if still drafts) to switch.")
}

// refuseOnAssetErrors prints any structural or region-specific
// validation errors and returns a non-zero exit code when present.
// Pure-error gate; warnings don't block.
func refuseOnAssetErrors(e *env, bookPath string, cfg book.Config, assets []book.Asset) int {
	// Render in the book's language, as `iris validate` does.
	blockers, selection := assetBlockers(bookPath, cfg, assets, cfg.Language)
	if len(blockers) == 0 {
		return 0
	}
	if selection {
		for _, line := range blockers[0].Messages {
			fmt.Fprintln(e.Err, line)
		}
		return 1
	}
	fmt.Fprintln(e.Err, "iris asset depreciate: assets have validation errors; refusing to write journals.")
	for _, f := range blockers {
		fmt.Fprintf(e.Err, "%s:\n", f.File)
		for _, l := range f.Messages {
			fmt.Fprintln(e.Err, "  "+l)
		}
	}
	fmt.Fprintln(e.Err, "Run `iris validate` for the full report; fix the asset frontmatter, then retry.")
	return 1
}

// depreciationBlocker is a file whose errors stop a depreciation run, with
// every message on it, warnings included, as the refusal lists them.
type depreciationBlocker struct {
	File     string   `json:"file"`
	Messages []string `json:"messages"`
}

// assetBlockers lists what refuses a depreciation run, in lang: a package
// selection that doesn't resolve (selection is true, one entry), or assets
// with a structural or package error. None when nothing blocks.
func assetBlockers(bookPath string, cfg book.Config, assets []book.Asset, lang string) (blockers []depreciationBlocker, selection bool) {
	ov, issues := resolveBookOverlay(bookPath, cfg, nil)
	if overlayHasErrors(issues) {
		messages := make([]string, 0, len(issues))
		for _, issue := range issues {
			messages = append(messages, issue.Localize(lang))
		}
		return []depreciationBlocker{{File: book.FileBook, Messages: messages}}, true
	}
	checks := overlay.NewValidation(ov, cfg, bookOverlaySource(bookPath))
	type issuesForFile struct {
		path  string
		lines []string
	}
	var perFile []issuesForFile
	hasError := false
	for _, a := range assets {
		rel, _ := filepath.Rel(bookPath, a.FilePath)
		var lines []string
		for _, vi := range validate.StructuralAssetIssues(a, cfg.Scale) {
			lines = append(lines, fmt.Sprintf("%s: %s", vi.Field, vi.Localize(lang)))
			hasError = true
		}
		for _, bi := range checks.ValidateAsset(a) {
			lines = append(lines, bi.Localize(lang))
			if bi.Severity != "warning" {
				hasError = true
			}
		}
		if len(lines) > 0 {
			perFile = append(perFile, issuesForFile{path: rel, lines: lines})
		}
	}
	for _, bi := range checks.ValidateAssets(assets) {
		rel, _ := filepath.Rel(bookPath, bi.FilePath)
		perFile = append(perFile, issuesForFile{path: rel, lines: []string{bi.Localize(lang)}})
		if bi.Severity != "warning" {
			hasError = true
		}
	}
	if !hasError {
		return nil, false
	}
	for _, f := range perFile {
		blockers = append(blockers, depreciationBlocker{File: filepath.ToSlash(f.path), Messages: f.lines})
	}
	return blockers, false
}

// buildDepreciationJournal constructs the draft-status journal for
// one asset's depreciation over one period (a month or a fiscal year —
// cadence names the period kind in the body, label names the period).
// The body wikilinks back to the asset file so future Cross References
// (slice 4) can build the asset→journal index without any frontmatter
// schema change.
func buildDepreciationJournal(a book.Asset, basename string, amount int64, date book.Date, label, cadence string) book.Journal {
	return book.Journal{
		SchemaVersion: 1,
		Date:          date,
		Status:        book.StatusDraft,
		Tags:          []string{"auto-depreciation"},
		Lines: []book.JournalLine{
			{
				Account: a.DepreciationExpenseAccount,
				Side:    book.SideDebit,
				Debit:   amount,
				Memo:    fmt.Sprintf("%s — %s", a.Name, label),
			},
			{
				Account: a.AccumulatedDepreciationAccount,
				Side:    book.SideCredit,
				Credit:  amount,
				Memo:    fmt.Sprintf("%s — %s", a.Name, label),
			},
		},
		Body: fmt.Sprintf(
			"%s depreciation for [[%s]] (%s).\n\n"+
				"Auto-generated by `iris asset depreciate`; review and promote to `posted` when satisfied.\n",
			cadence, basename, label),
	}
}

// cmdAssetSchedule prints a per-asset summary table to stdout: each asset's
// opening and closing book value and depreciation over the book's fiscal
// year.
func cmdAssetSchedule(e *env, args []string) int {
	fs := flag.NewFlagSet("iris asset schedule", flag.ContinueOnError)
	asJSON := addJSONFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: iris asset schedule [--json] [book-path]")
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "Prints each asset's book value at the start and end of the book's fiscal")
		fmt.Fprintln(fs.Output(), "year and its depreciation in the year. Offline.")
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "Flags:")
		fs.PrintDefaults()
	}
	if err := parseBookFlags(e, fs, args, 0); err != nil {
		return flagExitCode(err)
	}
	if fs.NArg() > 1 {
		fs.Usage()
		return 2
	}
	arg := ""
	if fs.NArg() == 1 {
		arg = fs.Arg(0)
	}
	bookPath, rc := resolveBookPath("iris asset schedule", arg, e.Err)
	if rc != 0 {
		return rc
	}
	if !book.IsBook(bookPath) {
		fmt.Fprintf(e.Err, "iris asset schedule: %v\n", &book.NotBookError{Path: bookPath})
		return 1
	}
	cfg, err := book.ParseConfigFile(filepath.Join(bookPath, book.FileBook))
	if err != nil {
		fmt.Fprintf(e.Err, "iris asset schedule: load book: %v\n", err)
		return 1
	}
	if *asJSON {
		book.PrintArchiveBanner(e.Err, cfg)
	} else {
		book.PrintArchiveBanner(e.Out, cfg)
	}
	assets, err := loadAllAssets(bookPath)
	if err != nil {
		fmt.Fprintf(e.Err, "iris asset schedule: load assets: %v\n", err)
		return 1
	}
	year, fyStart, fyEnd := bookYearRange(cfg)
	result := assetScheduleResult{FiscalYear: year, PeriodStart: fyStart.Format("2006-01-02"), AsOf: fyEnd.AddDate(0, 0, -1).Format("2006-01-02"), Currency: cfg.Currency, Assets: []scheduleRow{}}
	if len(assets) == 0 {
		if *asJSON {
			result.Totals = scheduleTotals(nil, fyStart, fyEnd, cfg.Scale)
			return emitJSON(e, result)
		}
		fmt.Fprintf(e.Out, "No assets found under %s/assets/\n", bookPath)
		return 0
	}

	rows, err := buildScheduleRows(bookPath, cfg, assets, fyStart, fyEnd)
	if err != nil {
		fmt.Fprintf(e.Err, "iris asset schedule: %v\n", err)
		return 1
	}
	if *asJSON {
		result.Assets = rows
		result.Totals = scheduleTotals(rows, fyStart, fyEnd, cfg.Scale)
		return emitJSON(e, result)
	}

	tw := tabwriter.NewWriter(e.Out, 0, 2, 2, ' ', 0)
	fmt.Fprintf(tw, "FY%d (%s — %s)\n",
		year, fyStart.Format("2006-01-02"), fyEnd.AddDate(0, 0, -1).Format("2006-01-02"))
	fmt.Fprintln(tw, "NAME\tACQUIRED\tMETHOD\tLIFE\tCOST\tOPEN_NBV\tPERIOD_DEP\tCLOSE_NBV\tACCUMULATED\tDISPOSAL_NBV")
	for _, r := range rows {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%dm\t%s\t%s\t%s\t%s\t%s\t%s\n",
			r.Name, r.Acquired, r.Method, r.LifeMonths,
			r.Cost, r.OpenNBV, r.PeriodDep, r.CloseNBV, r.Accumulated, r.DisposalNBV,
		)
	}
	tw.Flush()
	return 0
}

// assetScheduleResult is `iris asset schedule --json`: the book's fiscal
// year, from periodStart to asOf, the date the closing figures are at.
type assetScheduleResult struct {
	FiscalYear  int           `json:"fiscalYear"`
	PeriodStart string        `json:"periodStart"`
	AsOf        string        `json:"asOf"`
	Currency    string        `json:"currency"`
	Assets      []scheduleRow `json:"assets"`
	// Totals rolls the year forward: opening + acquired − depreciation −
	// disposed = closing, over every asset.
	Totals scheduleTotal `json:"totals"`
}

// scheduleTotal is the year's book value over every asset, as decimal
// strings: opening + acquired − depreciation − disposed = closing.
type scheduleTotal struct {
	Cost         string `json:"cost"`
	Opening      string `json:"openingBookValue"`
	Acquired     string `json:"acquired"`
	Depreciation string `json:"depreciation"`
	Disposed     string `json:"disposedBookValue"`
	Closing      string `json:"closingBookValue"`
}

// scheduleRow is the table row shape shared by `iris asset schedule`
// (human-readable tabwriter output, or JSON) and `iris export assets`
// (CSV). Amounts are decimal strings in the book currency.
type scheduleRow struct {
	// File is the asset's file, book-relative.
	File        string `json:"file"`
	Name        string `json:"name"`
	Acquired    string `json:"acquired"`
	Method      string `json:"method"`
	LifeMonths  int    `json:"lifeMonths"`
	Cost        string `json:"cost"`
	OpenNBV     string `json:"openingBookValue"`
	PeriodDep   string `json:"periodDepreciation"`
	CloseNBV    string `json:"closingBookValue"`
	Accumulated string `json:"accumulatedDepreciation"`
	DisposalNBV string `json:"disposalBookValue,omitempty"` // blank unless disposed
	Disposed    string `json:"disposed,omitempty"`          // the disposal date, when disposed
	// Booked is the fiscal year's depreciation draft for this asset, when
	// `iris asset depreciate` wrote one: its path and status.
	Booked *scheduleBooked `json:"booked,omitempty"`
}

type scheduleBooked struct {
	Cadence string   `json:"cadence"` // annual | monthly
	Status  string   `json:"status"`  // draft | posted | mixed
	Paths   []string `json:"paths"`
}

// buildScheduleRows computes the per-asset display rows over the FY
// [fyStart, fyEnd) window (fyEnd is exclusive — book.FiscalYearRange
// semantics). The figures follow the same contract as export.WriteAssets.
func buildScheduleRows(bookPath string, cfg book.Config, assets []book.Asset, fyStart, fyEnd time.Time) ([]scheduleRow, error) {
	out := make([]scheduleRow, 0, len(assets))
	for _, a := range assets {
		row, err := scheduleRowFor(bookPath, cfg, a, fyStart, fyEnd)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", a.FilePath, err)
		}
		out = append(out, row)
	}
	sortScheduleRows(out)
	return out, nil
}

func sortScheduleRows(rows []scheduleRow) {
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].Acquired < rows[j].Acquired || (rows[i].Acquired == rows[j].Acquired && rows[i].Name < rows[j].Name)
	})
}

// scheduleRowFor is one asset's row; iris view's Fixed assets builds each
// row on its own, so one broken asset doesn't hide the rest.
func scheduleRowFor(bookPath string, cfg book.Config, a book.Asset, fyStart, fyEnd time.Time) (scheduleRow, error) {
	scale := cfg.Scale
	// Refuse errors before rendering; subsequent calculations use this same
	// immutable input and cannot silently turn invalid schedules into zero.
	if _, err := asset.ComputeSchedule(a); err != nil {
		return scheduleRow{}, err
	}
	openNBV, _ := asset.BookValue(a, fyStart.AddDate(0, 0, -1))
	closeNBV, _ := asset.BookValue(a, fyEnd.AddDate(0, 0, -1))
	periodDep := sumDepreciationInRange(a, fyStart, fyEnd)
	accumulated, _ := asset.Accumulated(a, fyEnd.AddDate(0, 0, -1))
	var disposalNBV string
	if bv, ok, err := asset.DisposalBookValue(a); ok && err == nil {
		disposalNBV = book.FormatDecimalAmount(bv, scale)
	}
	row := scheduleRow{
		File:        assetRelPath(bookPath, a),
		Name:        a.Name,
		Acquired:    a.AcquisitionDate.Format("2006-01-02"),
		Method:      string(a.Method),
		LifeMonths:  a.UsefulLifeMonths,
		Cost:        book.FormatDecimalAmount(a.AcquisitionCost, scale),
		OpenNBV:     book.FormatDecimalAmount(openNBV, scale),
		PeriodDep:   book.FormatDecimalAmount(periodDep, scale),
		CloseNBV:    book.FormatDecimalAmount(closeNBV, scale),
		Accumulated: book.FormatDecimalAmount(accumulated, scale),
		DisposalNBV: disposalNBV,
		Booked:      bookedDepreciation(bookPath, cfg, a, fyStart, fyEnd),
	}
	if a.Disposal != nil && !a.Disposal.Date.IsZero() {
		row.Disposed = a.Disposal.Date.Format("2006-01-02")
	}
	return row, nil
}

// bookedDepreciation finds the year's depreciation drafts `iris asset
// depreciate` writes for a: the annual one, or the monthly ones.
func bookedDepreciation(bookPath string, cfg book.Config, a book.Asset, fyStart, fyEnd time.Time) *scheduleBooked {
	basename := strings.TrimSuffix(filepath.Base(a.FilePath), ".md")
	var found []string
	cadence := "annual"
	if rel, ok := existingDepJournal(bookPath, fyEnd.AddDate(0, 0, -1), basename, true); ok {
		found = append(found, rel)
	} else {
		cadence = "monthly"
		for m := fyStart; m.Before(fyEnd); m = m.AddDate(0, 1, 0) {
			if rel, ok := existingDepJournal(bookPath, time.Date(m.Year(), m.Month()+1, 0, 0, 0, 0, 0, time.UTC), basename, false); ok {
				found = append(found, rel)
			}
		}
	}
	if len(found) == 0 {
		return nil
	}
	booked := &scheduleBooked{Cadence: cadence, Paths: make([]string, 0, len(found))}
	for _, rel := range found {
		status := string(book.StatusDraft)
		if j, err := book.ParseJournalFile(filepath.Join(bookPath, rel), cfg.Scale, cfg.UnitTable()); err == nil {
			status = string(j.Status)
		}
		switch {
		case booked.Status == "":
			booked.Status = status
		case booked.Status != status:
			booked.Status = "mixed"
		}
		booked.Paths = append(booked.Paths, filepath.ToSlash(rel))
	}
	return booked
}

// scheduleTotals rolls the year forward over rows (one per asset, in any
// order). An asset bought this year counts its cost as acquired; the
// engine's schedule already writes one expensed on purchase off in full.
func scheduleTotals(rows []scheduleRow, fyStart, fyEnd time.Time, scale int) scheduleTotal {
	var cost, opening, acquired, depreciation, disposed, closing int64
	for _, row := range rows {
		parse := func(value string) int64 {
			amount, _ := book.ParseDecimalAmount(value, scale)
			return amount
		}
		rowCost := parse(row.Cost)
		cost += rowCost
		opening += parse(row.OpenNBV)
		depreciation += parse(row.PeriodDep)
		closing += parse(row.CloseNBV)
		acquiredOn, _ := time.Parse("2006-01-02", row.Acquired)
		inYear := !acquiredOn.Before(fyStart) && acquiredOn.Before(fyEnd)
		if inYear {
			acquired += rowCost
		}
		if row.Disposed != "" {
			if on, err := time.Parse("2006-01-02", row.Disposed); err == nil && !on.Before(fyStart) && on.Before(fyEnd) {
				disposed += parse(row.DisposalNBV)
			}
		}
	}
	f := func(amount int64) string { return book.FormatDecimalAmount(amount, scale) }
	return scheduleTotal{Cost: f(cost), Opening: f(opening), Acquired: f(acquired), Depreciation: f(depreciation), Disposed: f(disposed), Closing: f(closing)}
}

// sumDepreciationInRange totals the depreciation entries whose Period
// falls in [start, end) — caller passes book.FiscalYearRange's
// half-open window.
// bookYearRange is the book's fiscal year as [start, end), the window the
// asset lenses and exports cover. A book without fiscal_year, which
// validate refuses, uses the year holding today, as the report window does.
func bookYearRange(cfg book.Config) (int, time.Time, time.Time) {
	fy := cfg.FiscalYear
	if fy == 0 {
		fy = book.FiscalYearForDate(book.Today(cfg.Region), cfg.FiscalStartMonth)
	}
	start, end := book.FiscalYearRange(fy, cfg.FiscalStartMonth)
	return fy, start, end
}

func sumDepreciationInRange(a book.Asset, start, end time.Time) int64 {
	s, err := asset.ComputeSchedule(a)
	if err != nil {
		return 0
	}
	var total int64
	for _, item := range s.Entries {
		if !item.Period.Before(start) && item.Period.Before(end) {
			total += item.Amount
		}
	}
	return total
}
