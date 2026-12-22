package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/validate"
	"github.com/irisbooks/iris/validate/verdict"
)

// validateIssueToBookIssue converts a write-boundary / invariant Issue
// into the book.Issue shape ValidateBook returns. Used by the CLI to
// merge server-style rejection causes into the existing report stream.
// The severity vocabulary differs across the two layers (validate uses
// constants; book uses strings) so we map explicitly.
func validateIssueToBookIssue(iss validate.Issue, rel string) book.Issue {
	sev := "error"
	if iss.Severity == validate.SeverityWarning {
		sev = "warning"
	}
	// book.Issue has no Field column; mirror accounting.ValidationError.
	// ToIssue and prefix the field selector into the rendered Message
	// and into Args["field"] so Localize keeps the "field: msg" shape.
	msg := iss.Message
	if iss.Field != "" {
		msg = fmt.Sprintf("%s: %s", iss.Field, iss.Message)
	}
	args := iss.Args
	if iss.Field != "" {
		merged := make(map[string]any, len(args)+1)
		for k, v := range args {
			merged[k] = v
		}
		merged["field"] = iss.Field
		args = merged
	}
	return book.Issue{
		Severity: sev,
		FilePath: rel,
		Code:     iss.MsgCode,
		Args:     args,
		Message:  msg,
	}
}

// assetIssuesForCLI runs both layers of asset validation against a
// parsed Asset: the universal structural rules (mirrors what the
// write-boundary applies) and the book's region overlay rules (e.g. JP
// regime checks), when the book has one. Returns book.Issue values ready
// to drop into the ValidateBook report.
func assetIssuesForCLI(cfg book.Config, a book.Asset, ov *overlay.Overlay) []book.Issue {
	var out []book.Issue
	for _, vi := range validate.StructuralAssetIssues(a, cfg.Scale) {
		sev := "error"
		if vi.Severity == validate.SeverityWarning {
			sev = "warning"
		}
		out = append(out, book.Issue{
			Severity: sev,
			Code:     vi.MsgCode,
			Args:     assetIssueArgs(vi),
			Message:  vi.Message,
		})
	}
	if ov != nil {
		out = append(out, ov.ValidateAsset(cfg, a)...)
	}
	return ov.ReferenceIssues(out, overlay.TargetAsset)
}

func assetIssueArgs(issue validate.Issue) map[string]any {
	args := map[string]any{"field": issue.Field}
	for key, value := range issue.Args {
		args[key] = value
	}
	return args
}

// assetAccountIssues judges an asset's accounts as the cloud does when the
// asset syncs (verdict.UnlistedAssetAccounts): only the refusals, since a
// lenient book's accepted accounts are hinted at once for the book instead
// (accountHints). A book whose chart can't be read isn't judged.
func assetAccountIssues(a book.Asset, chart *accounting.Chart, strict bool) []book.Issue {
	if chart == nil {
		return nil
	}
	var unlisted []verdict.AssetAccountRef
	for _, r := range verdict.AssetAccountRefs(&a) {
		if chart.Lookup(r.Path) == nil {
			unlisted = append(unlisted, r)
		}
	}
	_, refusals := verdict.UnlistedAssetAccounts(unlisted, strict)
	out := make([]book.Issue, 0, len(refusals))
	for _, vi := range refusals {
		out = append(out, book.Issue{Severity: "error", Code: vi.MsgCode, Args: assetIssueArgs(vi), Message: vi.Message})
	}
	return out
}

// bookValidation is one pass of `iris validate`: native and overlay checks over
// the whole book. It only reads, so the local page can run it after a save.
type bookValidation struct {
	report        book.Report
	chartIssues   []book.Issue
	pinIssues     []book.Issue
	proposals     []overlay.Proposal
	checks        *overlay.Validation
	journalsError error
	// stats is what the pass read and recalculated, for `checked`.
	stats validateStats
	// overlay is the selection the pass ran, nil without packages.
	overlay *overlay.Overlay
}

func validateBookAt(e *env, path string, cfg book.Config, ask *env) (*bookValidation, error) {
	// Load chart of accounts once so journals can be validated against it.
	// Chart-level issues are collected (not printed inline) so they merge
	// into both the text report's error stream and the --json issue array.
	var chart *accounting.Chart
	var chartIssues []book.Issue
	var stats validateStats
	if chartFile, err := book.ParseChartFile(filepath.Join(path, book.FileChart)); err == nil {
		stats.countChart(chartFile.Accounts)
		if c, err := accounting.NewChart(chartFile); err == nil {
			chart = c
		} else {
			fmt.Fprintf(e.Err, "warning: chart-of-accounts has issues: %v\n", err)
		}
		for _, verr := range accounting.ValidateChart(chartFile) {
			chartIssues = append(chartIssues, verr.ToIssue("error", book.FileChart))
		}
	}

	// The book's region overlay (nil for a region without one), with the
	// book's own layer when present and trusted. Pin / layer warnings go
	// on config/.
	ov, pinIssues := resolveBookOverlay(path, cfg, ask)
	checks := overlay.NewValidation(ov, cfg, bookOverlaySource(path))

	// Journals are loaded once, lazily, for the filing replays.
	var journalsForFilings []book.Journal
	var journalsError error
	journalsLoaded := false
	loadJournals := func() ([]book.Journal, error) {
		if !journalsLoaded {
			journalsForFilings, journalsError = loadAllJournals(path)
			journalsLoaded = true
		}
		return journalsForFilings, journalsError
	}

	// Validate book, providing journal + asset validators. Asset
	// validation runs in two layers: structural (validate.validateAsset,
	// region-neutral) and the overlay's rules (optional — only fires when
	// the book's region has an overlay, like JP).

	// The book's date, not UTC's: at 01:00 on 1 January in Tokyo, UTC is
	// still in the old year, and DATE_OUT_OF_RANGE's year range would end
	// a year early.
	today := book.Today(cfg.Region)

	// rawAttachmentExists answers JournalSourceRef's MISSING_REF check
	// using the local file system. Treats any stat error (Stat fails,
	// IsNotExist, permission) as "doesn't exist" so the user sees a
	// rejection here rather than at sync time. Closes over `path`
	// (the absolute book root).
	// A citation is composed when parsed; the file may be stored decomposed
	// (named on a Mac, or synced from an older client), so any spelling counts.
	rawAttachmentExists := func(rawPath string) bool {
		for _, spelling := range book.PathSpellings(rawPath) {
			if _, err := os.Stat(filepath.Join(path, filepath.FromSlash(spelling))); err == nil {
				return true
			}
		}
		return false
	}

	// With strict_accounts: false the chart doesn't bound a line's account;
	// the cloud's rule for an unlisted one (accounting.UnlistedAccount)
	// applies instead.
	strict := cfg.StrictAccountsEnabled()
	stats.lenientAccounts = !strict
	listed := chart
	if !strict {
		listed = nil
	}
	// So may a package setting: its unlisted accounts are hinted at with
	// the lines' (accountHints). A setting's problems are reported on
	// config/book.yaml by resolveBookOverlay.
	if !strict && chart != nil {
		for _, setting := range ov.BookSettings(cfg, &book.ChartOfAccounts{Accounts: chart.Accounts}) {
			if setting.Applies && setting.Problem == nil {
				for _, account := range setting.Accounts() {
					if chart.Lookup(account) == nil {
						stats.use(account)
					}
				}
			}
		}
	}

	var proposals []overlay.Proposal
	rep, err := book.ValidateBook(path,
		book.WithJournalValidator(func(j book.Journal, rel string) []book.Issue {
			stats.countJournal(j)
			errs := accounting.ValidateJournal(j, listed)
			out := make([]book.Issue, 0, len(errs))
			// Leave FilePath empty — ValidateBook fills it with the
			// book-relative path so output is consistent with
			// structural issues emitted by the book package.
			for _, verr := range errs {
				out = append(out, verr.AtScale(cfg.Scale).ToIssue("error", ""))
			}
			if !strict && chart != nil {
				// A prefixed unlisted account is hinted at once for the
				// book (accountHints), not on every journal that uses it.
				_, refusals := accounting.UnlistedAccounts(j, chart)
				for _, verr := range refusals {
					out = append(out, verr.ToIssue("error", ""))
				}
			}
			for _, verr := range accounting.ClosedAccountLines(j, chart) {
				out = append(out, verr.ToIssue("warning", ""))
			}
			out = append(out, checks.ReplayPreparedFields(j, rel)...)
			// Server-side invariants that don't need DSQL — surface
			// them here so users see MISSING_REF, DATE_OUT_OF_RANGE,
			// and PATH_DATE_MISMATCH before pushing rather than after.
			// The journal's FilePath is absolute (ParseJournalFile
			// sets it); the invariants expect the book-relative path,
			// so build a fresh payload with the rel we receive from
			// ValidateBook.
			payload := &validate.ParsedPayload{
				Kind:    validate.KindJournal,
				Path:    rel,
				Journal: &j,
			}
			for _, iss := range verdict.OfflineJournalChecks(
				payload, rawAttachmentExists, today,
			) {
				out = append(out, validateIssueToBookIssue(iss, rel))
			}
			for _, iss := range validate.UnlinkedRawWarnings(&j) {
				out = append(out, validateIssueToBookIssue(iss, rel))
			}
			for _, iss := range validate.OpenTodoWarnings(&j) {
				out = append(out, validateIssueToBookIssue(iss, rel))
			}
			// Region overlay journal + line rules (JP 税区分 / 税率).
			// No-op when the book has no overlay or is a 免税事業者.
			// Derivations are reported as hints; --apply records them.
			out = append(out, checks.ValidateJournal(j, rel)...)
			props, warns := checks.DeriveJournal(j, rel)
			out = append(out, warns...)
			for _, p := range props {
				out = append(out, p.Issue)
				proposals = append(proposals, p)
			}
			return out
		}),
		book.WithAssetValidator(func(a book.Asset) []book.Issue {
			stats.countAsset(a)
			out := assetIssuesForCLI(cfg, a, nil)
			out = append(out, assetAccountIssues(a, chart, strict)...)
			out = append(out, checks.ValidateAsset(a)...)
			props, warns := checks.DeriveAsset(a)
			out = append(out, warns...)
			for _, p := range props {
				out = append(out, p.Issue)
				proposals = append(proposals, p)
			}
			return out
		}),
		book.WithBookAssetsValidator(func(assets []book.Asset) []book.Issue {
			return checks.ValidateAssets(assets)
		}),
		book.WithFilingValidator(func(f book.Filing, rel string) []book.Issue {
			journals, err := loadJournals()
			if err != nil {
				return []book.Issue{book.NewIssue("error", rel, book.MsgOverlayChecksIncomplete, map[string]any{"err": err.Error()})}
			}
			if f.Source.JournalPaths == book.JournalPathsBookRelativeV1 {
				journals = append([]book.Journal(nil), journals...)
				relativizeJournalPaths(journals, path)
			}
			issues := checks.ValidateFiling(f, rel, journals)
			stats.countFiling(f, rel, issues)
			return issues
		}),
	)
	if err != nil {
		return nil, err
	}
	rep.Issues = append(rep.Issues, checks.ValidateOpenings()...)
	rep.Issues = append(rep.Issues, checks.PendingIssues()...)
	if rep.AssertionsOK && rep.AssertionCount > 0 && rep.BookOK && rep.ChartOK {
		issues, replays := balanceAssertionChecks(path)
		rep.Issues = append(rep.Issues, issues...)
		stats.assertions = replays
	}
	if rep.BookOK && rep.ChartOK {
		rep.Issues = append(rep.Issues, priorYearIssues(path, cfg, loadJournals)...)
		rep.Issues = append(rep.Issues, sameDayOrderIssues(path, loadJournals)...)
		if chart != nil {
			rep.Issues = append(rep.Issues, accountHints(chart.Accounts, stats.used, strict)...)
		}
	}
	return &bookValidation{rep, chartIssues, pinIssues, proposals, checks, journalsError, stats, ov}, nil
}

func cmdValidate(e *env, args []string) int {
	fs := flag.NewFlagSet("iris validate", flag.ContinueOnError)
	verbose := fs.Bool("v", false, "Verbose output — print all files scanned")
	jsonOut := fs.Bool("json", false, "Print the result as JSON instead of text: issues and counts; exit 1 if any error")
	fix := fs.Bool("apply", false, "Record the values the book's packages derive (reported as hints) into the files, then validate again")
	only := fs.String("file", "", "With --apply, record only the suggestions for this book-relative file")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: iris validate [flags] [path]")
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "Checks the book's structure, every journal and asset, and the rules of its")
		fmt.Fprintln(fs.Output(), "selected packages, and replays recorded calculations. Changes nothing unless")
		fmt.Fprintln(fs.Output(), "--apply; exits 1 when any error is found. Offline.")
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
	path, code := resolveBookPath("iris validate", arg, e.Err)
	if code != 0 {
		return code
	}

	if !book.IsBook(path) {
		fmt.Fprintf(e.Err, "iris validate: %s is not an IrisBooks book (missing config/book.yaml)\n", path)
		return 1
	}

	// Read the book's language so error messages localize to match. A book
	// that fails to parse (shouldn't happen above — IsBook passed) falls
	// back to English. Surface the archive banner here too — validate is
	// a read command and works fine on archives, but the user should
	// know they're inspecting a frozen FY snapshot.
	lang := "en"
	var cfg book.Config
	if c, err := book.ParseConfigFile(filepath.Join(path, book.FileBook)); err == nil {
		cfg = c
		lang = cfg.Language
		// With --json, stdout holds the one JSON document an MCP client
		// decodes as structuredContent; the banner would break it.
		banner := e.Out
		if *jsonOut {
			banner = e.Err
		}
		book.PrintArchiveBanner(banner, cfg)
	}

	if *only != "" && !*fix {
		fmt.Fprintln(e.Err, "iris validate: --file records one file's suggestions and needs --apply")
		return 2
	}
	run, err := validateBookAt(e, path, cfg, e.asking(!*jsonOut))
	if err != nil {
		fmt.Fprintf(e.Err, "iris validate: %v\n", err)
		return 1
	}
	rep, chartIssues := run.report, run.chartIssues
	proposals := proposalsFor(run.proposals, filepath.ToSlash(*only))
	if *fix && len(proposals) > 0 && run.checks.Err() == nil && run.journalsError == nil {
		n, ferr := applyProposals(path, cfg, proposals)
		if ferr != nil {
			fmt.Fprintf(e.Err, "iris validate --apply: %v\n", ferr)
			return 1
		}
		fmt.Fprintf(e.Err, "iris validate --apply: recorded %d derived value(s); validating again\n", n)
		// Re-run without --apply so the report reflects the files as they
		// are now; a second pass has nothing left to derive.
		return cmdValidate(e, withoutFixFlag(args))
	}
	if *jsonOut {
		return emitValidateJSON(e, run.body(lang))
	}
	rep.Issues = append(run.pinIssues, rep.Issues...)

	// Chart issues print first (preserving the prior inline placement) so
	// the text stream is unchanged for existing scripts.
	for _, iss := range chartIssues {
		fmt.Fprintf(e.Err, "error: %s: %s\n", termSafeLine(iss.FilePath), termSafe(iss.Localize(lang)))
	}

	// Print report.
	if *verbose || len(rep.Issues) > 0 {
		fmt.Fprintf(e.Out, "Book: %s\n", rep.BookRoot)
		fmt.Fprintf(e.Out, "  book.yaml:               %s\n", okOrFail(rep.BookOK))
		fmt.Fprintf(e.Out, "  chart-of-accounts.yaml:  %s\n", okOrFail(rep.ChartOK))
		if rep.RulesOK {
			fmt.Fprintf(e.Out, "  rules.yaml:              OK\n")
		}
		fmt.Fprintf(e.Out, "  journals:                %d\n", rep.JournalCount)
		fmt.Fprintf(e.Out, "  assets:                  %d\n", rep.AssetCount)
		fmt.Fprintf(e.Out, "  notes:                   %d\n", rep.NoteCount)
		fmt.Fprintln(e.Out)
	}

	errors := 0
	warnings := 0
	hints := 0
	for _, issue := range rep.Issues {
		// Messages quote book data (file names, account names), which a
		// collaborator may have written; print it inert.
		msg, file := termSafe(issue.Localize(lang)), termSafeLine(issue.FilePath)
		switch issue.Severity {
		case "error":
			errors++
			fmt.Fprintf(e.Err, "error: %s: %s\n", file, msg)
		case "warning":
			warnings++
			fmt.Fprintf(e.Err, "warning: %s: %s\n", file, msg)
		case "hint":
			hints++
			fmt.Fprintf(e.Err, "hint: %s: %s\n", file, msg)
		}
	}

	if errors > 0 {
		fmt.Fprintf(e.Err, "\n%d error(s), %d warning(s), %d hint(s)\n", errors, warnings, hints)
		printAttentionFooter(e, path)
		return 1
	}
	if warnings > 0 || hints > 0 {
		fmt.Fprintf(e.Err, "\n%d warning(s), %d hint(s)\n", warnings, hints)
	}
	if *verbose || errors == 0 {
		fmt.Fprintf(e.Out, "OK: %d journal(s), %d note(s)\n", rep.JournalCount, rep.NoteCount)
	}
	printAttentionFooter(e, path)
	return 0
}

// printAttentionFooter prints non-fatal notes when the sync engine has
// unresolved server-side rejections or write conflicts for this book. Sync state
// is per-machine and per-book (`.iris/sync/attention.json`) — clones
// and never-synced books skip silently. The footer is the LLM-visible
// bridge from "validate clean" to "but the server didn't accept your
// last few edits"; the records are queue state, not file state, so
// validate stays pure (file-level pass/fail) and only annotates.
func printAttentionFooter(e *env, bookPath string) {
	if records, err := readAttentionFile(bookPath); err == nil && len(records) > 0 {
		plural := "s"
		if len(records) == 1 {
			plural = ""
		}
		fmt.Fprintf(e.Out, "Note: the server refused %d file%s at the last sync; `iris sync` sends them again:\n", len(records), plural)
		for _, r := range records {
			reason := r.Reason
			if reason == "" {
				reason = r.Code
			}
			fmt.Fprintf(e.Out, "  %s: %s\n", r.Path, reason)
			for _, iss := range r.Issues {
				fmt.Fprintf(e.Out, "    - %s: %s%s\n", iss.Field, iss.Message, ruleSuffix(iss.Rule))
			}
		}
	}
	if n := conflictRecordCount(bookPath); n > 0 {
		plural := "s"
		if n == 1 {
			plural = ""
		}
		fmt.Fprintf(e.Out, "Note: %d unresolved write conflict%s blocking sync: merge each into its file and delete the .conflicted copy beside it (`iris diff %s` lists them; iris view can keep one side).\n", n, plural, bookPath)
	}
}

// validateBody is the machine-readable shape of `iris validate --json`.
// Messages are localized to the book's language so they match the text
// report; Code stays machine-stable for programmatic handling.
type validateBody struct {
	Book       string              `json:"book"`
	BookOK     bool                `json:"bookOk"`
	ChartOK    bool                `json:"chartOk"`
	Journals   int                 `json:"journals"`
	Assets     int                 `json:"assets"`
	Notes      int                 `json:"notes"`
	Assertions int                 `json:"assertions,omitzero"`
	Errors     int                 `json:"errors"`
	Warnings   int                 `json:"warnings"`
	Hints      int                 `json:"hints"`
	OK         bool                `json:"ok"`
	Issues     []validateIssueJSON `json:"issues"`
	// Checked is what the pass read, what held and what it recalculated, so a
	// clean result shows its work.
	Checked validateChecked `json:"checked"`
}

type validateIssueJSON struct {
	Severity   string       `json:"severity"`
	File       string       `json:"file"`
	Code       book.MsgCode `json:"code,omitempty"`
	Message    string       `json:"message"`
	References []string     `json:"references,omitempty"`
	// Source is the package that raised it, or "book" for the book's own
	// package layer; absent for iris's own checks.
	Source string `json:"source,omitempty"`
	// Recordable marks a suggestion `iris validate --apply` records.
	Recordable bool `json:"recordable,omitzero"`
}

// emitValidateJSON renders the validation outcome as JSON and returns the
// process exit code (1 when any error-severity issue is present, else 0),
// matching the text command's exit semantics.
func emitValidateJSON(e *env, body validateBody) int {
	if code := emitJSON(e, body); code != 0 {
		return code
	}
	if !body.OK {
		return 1
	}
	return 0
}

// issues is the pass's one combined stream: chart issues, then package-pin
// issues, then every file's, in the order the text report prints them.
func (run *bookValidation) issues() []book.Issue {
	out := append([]book.Issue{}, run.chartIssues...)
	out = append(out, run.pinIssues...)
	return append(out, run.report.Issues...)
}

// body is the `iris validate --json` result, with messages in lang. The
// local MCP tool and iris view's Checks page answer with the same shape, so a
// person and their AI read the same findings.
func (run *bookValidation) body(lang string) validateBody {
	rep, issues := run.report, run.issues()
	body := validateBody{
		Book:       rep.BookRoot,
		BookOK:     rep.BookOK,
		ChartOK:    rep.ChartOK,
		Journals:   rep.JournalCount,
		Assets:     rep.AssetCount,
		Notes:      rep.NoteCount,
		Assertions: rep.AssertionCount,
		Issues:     make([]validateIssueJSON, 0, len(issues)),
	}
	// A suggestion --apply records is marked, so the page can offer to record it.
	recordable := map[string]bool{}
	for _, p := range run.proposals {
		recordable[p.File+"\x00"+string(p.Issue.Code)+"\x00"+p.Issue.Message] = true
	}
	for _, iss := range issues {
		switch iss.Severity {
		case "error":
			body.Errors++
		case "warning":
			body.Warnings++
		case "hint":
			body.Hints++
		}
		body.Issues = append(body.Issues, validateIssueJSON{
			Severity:   iss.Severity,
			File:       iss.FilePath,
			Code:       iss.Code,
			Message:    iss.Localize(lang),
			References: iss.References,
			Source:     iss.Source,
			Recordable: recordable[iss.FilePath+"\x00"+string(iss.Code)+"\x00"+iss.Message],
		})
	}
	body.OK = body.Errors == 0
	body.Checked = run.checked(issues)
	return body
}

func okOrFail(ok bool) string {
	if ok {
		return "OK"
	}
	return "FAIL"
}

// proposalsFor keeps the suggestions for one book-relative file; all of
// them when file is empty.
func proposalsFor(proposals []overlay.Proposal, file string) []overlay.Proposal {
	if file == "" {
		return proposals
	}
	var out []overlay.Proposal
	for _, p := range proposals {
		if p.File == file {
			out = append(out, p)
		}
	}
	return out
}

// withoutFixFlag strips the apply switch before the read-only validation pass.
func withoutFixFlag(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return append(out, args[i:]...)
		}
		if a == "--apply" || a == "-apply" || strings.HasPrefix(a, "--apply=") || strings.HasPrefix(a, "-apply=") {
			continue
		}
		// --file only narrows --apply; its value goes with it.
		if a == "--file" || a == "-file" {
			i++
			continue
		}
		if strings.HasPrefix(a, "--file=") || strings.HasPrefix(a, "-file=") {
			continue
		}
		out = append(out, a)
	}
	return out
}

// applyProposals records derived concern-field values into their files:
// journals per line, assets at the top level. Files are grouped so each
// is parsed and rewritten once; a proposal whose line no longer exists
// is skipped rather than guessed at.
func applyProposals(bookPath string, cfg book.Config, proposals []overlay.Proposal) (int, error) {
	units, err := book.LoadUnits(bookPath)
	if err != nil {
		return 0, err
	}
	byFile := map[string][]overlay.Proposal{}
	var order []string
	for _, p := range proposals {
		if _, ok := byFile[p.File]; !ok {
			order = append(order, p.File)
		}
		byFile[p.File] = append(byFile[p.File], p)
	}
	n := 0
	for _, rel := range order {
		abs := filepath.Join(bookPath, filepath.FromSlash(rel))
		ps := byFile[rel]
		switch {
		case strings.HasPrefix(rel, book.DirJournals+"/"):
			j, err := book.ParseJournalFile(abs, cfg.Scale, units)
			if err != nil {
				return n, err
			}
			for _, p := range ps {
				if p.Line < 0 || p.Line >= len(j.Lines) {
					continue
				}
				extra, err := overlay.SetExtraField(j.Lines[p.Line].Extra, p.Field, p.Value)
				if err != nil {
					return n, fmt.Errorf("%s line %d: %w", rel, p.Line, err)
				}
				j.Lines[p.Line].Extra = extra
				n++
			}
			if err := book.WriteJournal(abs, j, cfg.Scale, units); err != nil {
				return n, err
			}
		case strings.HasPrefix(rel, book.DirAssets+"/"):
			a, err := book.ParseAssetFile(abs, cfg.Scale)
			if err != nil {
				return n, err
			}
			for _, p := range ps {
				extra, err := overlay.SetExtraField(a.Extra, p.Field, p.Value)
				if err != nil {
					return n, fmt.Errorf("%s: %w", rel, err)
				}
				a.Extra = extra
				n++
			}
			if err := book.WriteAsset(abs, a, cfg.Scale); err != nil {
				return n, err
			}
		}
	}
	return n, nil
}
