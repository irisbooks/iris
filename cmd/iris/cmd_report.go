package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
)

// `iris report` produces the core financial statements from the book
// files on disk — trial balance (tb), profit & loss (pl), balance sheet
// (bs), ledger, and group-by sums. It is a **file-mode, read-only**
// command: it parses the journals fresh (no index, no server) and
// classifies accounts via the chart-of-accounts when present, falling
// back to the path-prefix heuristic. Numbers match the indexed web
// reports because both sides share accounting's builders +
// classifier.
//
// Statements print as text by default and as JSON with --json: the same
// DTOs the web API serves, amounts as decimal strings in the book
// currency. The text is rendered from that JSON (textout.go), so both carry
// the same figures; tables align by display width, so CJK account names
// line up (East Asian ambiguous-width characters count as one column).
//
//	iris report tb [--as-of YYYY-MM-DD] [book-path]
//	iris report pl [--from YYYY-MM-DD] [--to YYYY-MM-DD] [book-path]
//	iris report bs [--as-of YYYY-MM-DD] [book-path]
//
// Unnamed dates default to one window shared by every lens — the working
// fiscal year up to today (defaultWindow). Stock and flow statements
// therefore reconcile at their defaults: bs/tb cut where pl/sum end.

func cmdReport(e *env, args []string) int {
	return dispatch(e, "iris report", reportSubcommands, args, printReportUsage)
}

var reportSubcommands = []cmd{
	{name: "tb", run: cmdReportTB},
	{name: "pl", run: cmdReportPL},
	{name: "bs", run: cmdReportBS},
	{name: "trend", run: cmdReportTrend},
	{name: "cf", run: cmdReportCF},
	{name: "ledger", run: cmdReportLedger},
	{name: "sum", run: cmdReportSum},
}

func printReportUsage(w io.Writer) {
	fmt.Fprintln(w, "iris report — financial statements from the book on disk")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  iris report tb [--from D] [--as-of YYYY-MM-DD] [book-path]  trial balance (period form with --from)")
	fmt.Fprintln(w, "  iris report pl [--from D] [--to D] [book-path]              profit & loss")
	fmt.Fprintln(w, "  iris report bs [--as-of YYYY-MM-DD] [book-path]             balance sheet")
	fmt.Fprintln(w, "  iris report trend [--from D] [--to D] [book-path]           monthly trend: P&L per month, balances at each month-end")
	fmt.Fprintln(w, "  iris report cf [--from D] [--to D] [book-path]              cash flow statement (the chart's cash: true accounts)")
	fmt.Fprintln(w, "  iris report ledger --account PATH [--from D] [--as-of D] [book-path]")
	fmt.Fprintln(w, "                                                              general ledger for one account (or a parent path)")
	fmt.Fprintln(w, "  iris report sum --by KEY[,KEY...] [--from D] [--to D] [book-path]")
	fmt.Fprintln(w, "                                                              group-by sums over journal lines")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Dates you leave out default to the book's fiscal year (fiscal_year),")
	fmt.Fprintln(w, "up to today in the book's timezone, clamped to that year's first or last")
	fmt.Fprintln(w, "day. Balances use that date; flows start on the year's first day.")
	fmt.Fprintln(w, "Only --to: from that date's fiscal-year start. Only --from: through the")
	fmt.Fprintln(w, "default end date. The JSON states the dates.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "If book-path is omitted, walks up from cwd to find the book.")
	fmt.Fprintln(w, "Reports accept --mode approved|comparison. A comparison is read-only: it")
	fmt.Fprintln(w, "calculates inventory and depreciation without writing files. --include-drafts")
	fmt.Fprintln(w, "includes draft sources and selects comparison mode when --mode is omitted.")
	fmt.Fprintln(w, "Approved reports include posted journals. Prints text; --json prints JSON (amounts as decimal strings in the book currency).")
}

// reportCtx is the shared loaded state for any statement.
type reportCtx struct {
	bookPath         string
	currency         string
	scale            int
	fiscalStartMonth int
	chart            []book.Account // the chart's accounts as listed; nil without a chart
	journals         []book.Journal
	window           book.ReportWindow // dates a report covers when none are named
	mode             accounting.ReportMode
	views            []string
	viewConflicts    booktext.ViewConflictPolicy
	horizon          time.Time
	includeDrafts    bool
	inventoryMethods []reportInventoryMethod
	fiscalYear       int
	afterYear        []string // entries dated after the book's year, left out
	// json prints the statement as JSON (--json) instead of text.
	json bool
}

type reportInventoryMethod struct {
	Account string `json:"account"`
	Unit    string `json:"unit"`
	Method  string `json:"method"`
}

// defaultWindow is the book's fiscal year up to today (the whole year once
// it has ended) — the dates every lens (CLI, MCP, web, the remote
// connector) covers when the caller names none, so their default figures
// agree. A book without fiscal_year, which validate refuses, falls back
// to the year holding today.
func defaultWindow(fiscalYear, startMonth int, today time.Time) book.ReportWindow {
	if fiscalYear == 0 {
		fiscalYear = book.FiscalYearForDate(today, startMonth)
	}
	return book.DefaultReportWindow(fiscalYear, startMonth, today)
}

// loadReportContext resolves the book, parses config + chart + journals.
// The archive banner goes to stderr so it never corrupts --json stdout.
func loadReportContext(e *env, cmd, arg string, selection ...reportSelection) (*reportCtx, int) {
	options := reportSelection{Mode: string(accounting.Approved)}
	if len(selection) > 0 {
		options = selection[0]
	}
	return loadSelectedReportContext(e, cmd, arg, options)
}

// loadChart reads config/chart-of-accounts.yaml as the reports do. A book
// without one is chartless (nil): accounts in path order, classified by
// their path prefix. A chart that can't be read, or lists an account
// twice, is an error: going on without it would classify every account by
// its prefix, and an account the chart names under another root would
// land on the wrong statement.
func loadChart(bookPath string) (*book.ChartOfAccounts, error) {
	c, err := book.ParseChartFile(filepath.Join(bookPath, book.FileChart))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err := accounting.NewChart(c); err != nil {
		return nil, fmt.Errorf("%s: %w", book.FileChart, err)
	}
	return &c, nil
}

// loadChartAccounts is loadChart's accounts in the order the chart lists
// them, the order report rows follow; nil for a chartless book.
func loadChartAccounts(bookPath string) ([]book.Account, error) {
	c, err := loadChart(bookPath)
	return chartAccounts(c), err
}

// chartAccounts is a loaded chart's accounts; nil for a chartless book.
func chartAccounts(c *book.ChartOfAccounts) []book.Account {
	if c == nil {
		return nil
	}
	return c.Accounts
}

// parseDateFlag parses an optional YYYY-MM-DD flag. Empty value yields a
// zero time (unbounded). Returns a nonzero exit code on a bad date.
func parseDateFlag(e *env, cmd, name, val string) (time.Time, int) {
	if val == "" {
		return time.Time{}, 0
	}
	t, err := time.Parse("2006-01-02", val)
	if err != nil {
		return time.Time{}, failed(e, cmd, usagef("invalid %s %q (want YYYY-MM-DD)", name, val))
	}
	return t, 0
}

func cmdReportTB(e *env, args []string) int {
	const cmd = "iris report tb"
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	selection := addReportSelectionFlags(fs)
	asOf := fs.String("as-of", "", "Include journals dated on or before this date (YYYY-MM-DD). Default: today, or the book's fiscal-year boundary when today is outside it.")
	from := fs.String("from", "", "Period trial balance from this date (YYYY-MM-DD) to --as-of: each account's opening balance, the period's debits and credits, and its closing balance. The opening-balances entry counts as opening whatever its date.")
	asJSON := addJSONFlag(fs)
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: %s [--from YYYY-MM-DD] [--as-of YYYY-MM-DD] [--json] [book-path]\n", cmd)
		fmt.Fprintln(fs.Output(), "\nFlags:")
		fs.PrintDefaults()
	}
	if err := parseBookFlags(e, fs, args, 0); err != nil {
		return flagExitCode(err)
	}
	if fs.NArg() > 1 {
		fs.Usage()
		return 2
	}
	rc, code := loadReportContext(e, cmd, firstArg(fs), *selection)
	if code != 0 {
		return code
	}
	rc.json = *asJSON
	cutoff, c := parseDateFlag(e, cmd, "--as-of", *asOf)
	if c != 0 {
		return c
	}
	fromT, c := parseDateFlag(e, cmd, "--from", *from)
	if c != 0 {
		return c
	}
	if !fromT.IsZero() {
		to := rc.window.AsOf(cutoff)
		if fromT.After(to) {
			return failed(e, cmd, usagef("--from %s is after --as-of %s", fromT.Format("2006-01-02"), to.Format("2006-01-02")))
		}
		st := accounting.PeriodTrialBalance(rc.journals, rc.chart, fromT, to, rc.mode)
		if code := rc.emit(e, st); code != 0 {
			return code
		}
		if !st.Balanced {
			fmt.Fprintf(e.Err, "\nWARNING: trial balance does not tie. Debit-Credit=%s\n", book.FormatDecimalAmount(st.TotalDebit-st.TotalCredit, rc.scale))
			return 1
		}
		return 0
	}
	st := accounting.TrialBalanceReport(rc.journals, rc.chart, rc.window.AsOf(cutoff), rc.mode)
	if code := rc.emit(e, st); code != 0 {
		return code
	}
	if !st.Balanced {
		fmt.Fprintf(e.Err, "\nWARNING: trial balance not zero. Diff=%s\n", book.FormatDecimalAmount(st.TotalDebit-st.TotalCredit, rc.scale))
		return 1
	}
	return 0
}

func cmdReportPL(e *env, args []string) int {
	const cmd = "iris report pl"
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	selection := addReportSelectionFlags(fs)
	from := fs.String("from", "", "Start date (YYYY-MM-DD), inclusive. Default: the fiscal-year start of --to, else of the book's fiscal year.")
	to := fs.String("to", "", "End date (YYYY-MM-DD), inclusive. Default: today, or the book's fiscal-year boundary when today is outside it.")
	compare := fs.String("compare", "", "prior-year: add last year's figures for the same months (from config/prior-year.yaml, written by iris yearend).")
	asJSON := addJSONFlag(fs)
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: %s [--from D] [--to D] [--compare prior-year] [--json] [book-path]\n", cmd)
		fmt.Fprintln(fs.Output(), "\nFlags:")
		fs.PrintDefaults()
	}
	if err := parseBookFlags(e, fs, args, 0); err != nil {
		return flagExitCode(err)
	}
	if fs.NArg() > 1 {
		fs.Usage()
		return 2
	}
	rc, code := loadReportContext(e, cmd, firstArg(fs), *selection)
	if code != 0 {
		return code
	}
	rc.json = *asJSON
	fromT, c1 := parseDateFlag(e, cmd, "--from", *from)
	if c1 != 0 {
		return c1
	}
	toT, c2 := parseDateFlag(e, cmd, "--to", *to)
	if c2 != 0 {
		return c2
	}
	fromT, toT = rc.window.Range(fromT, toT)
	if fromT.After(toT) {
		return failed(e, cmd, usagef("--from %s is after --to %s", fromT.Format("2006-01-02"), toT.Format("2006-01-02")))
	}
	prior, missing, code := comparePriorYear(e, cmd, *compare, rc.bookPath, rc.scale)
	if code != 0 {
		return code
	}
	pl := accounting.ProfitAndLoss(rc.journals, rc.chart, fromT, toT, rc.mode)
	if missing {
		pl.Diagnostics = append(pl.Diagnostics, accounting.PriorYearMissing())
	}
	if prior != nil {
		pl.Prior = accounting.ComparePL(&pl.Income, &pl.Expenses, prior, rc.chart, fromT, toT)
		pl.Lines = accounting.PLLines(pl.Income, pl.Expenses, rc.chart, book.UniversalLayout())
		pl.ContraNets = accounting.ContraNets(rc.chart, pl.Income, pl.Expenses)
	}
	return rc.emit(e, pl)
}

// comparePriorYear resolves --compare: "" (no comparison) or prior-year,
// read from book.FilePriorYear. A book without the file gets no comparison;
// missing says so, for the statement's PRIOR_YEAR_MISSING diagnostic.
func comparePriorYear(e *env, cmd, compare, bookPath string, scale int) (prior *book.PriorYear, missing bool, code int) {
	switch compare {
	case "":
		return nil, false, 0
	case "prior-year":
	default:
		return nil, false, failed(e, cmd, usagef("--compare takes prior-year, not %q", compare))
	}
	p, err := book.ParsePriorYearFile(filepath.Join(bookPath, book.FilePriorYear), scale)
	if os.IsNotExist(err) {
		return nil, true, 0
	}
	if err != nil {
		return nil, false, failed(e, cmd, err)
	}
	return &p, false, 0
}

// cmdReportTrend implements `iris report trend`: the 月次推移表 over the
// whole months from --from's to --to's.
func cmdReportTrend(e *env, args []string) int {
	const cmd = "iris report trend"
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	selection := addReportSelectionFlags(fs)
	from := fs.String("from", "", "First month, given as any date in it (YYYY-MM-DD). Default: the fiscal-year start of --to, else of the book's fiscal year.")
	to := fs.String("to", "", "Last month, given as any date in it; postings after this date are left out (YYYY-MM-DD). Default: today, or the book's fiscal-year boundary when today is outside it.")
	asJSON := addJSONFlag(fs)
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: %s [--from D] [--to D] [--json] [book-path]\n", cmd)
		fmt.Fprintln(fs.Output(), "\nFlags:")
		fs.PrintDefaults()
	}
	if err := parseBookFlags(e, fs, args, 0); err != nil {
		return flagExitCode(err)
	}
	if fs.NArg() > 1 {
		fs.Usage()
		return 2
	}
	rc, code := loadReportContext(e, cmd, firstArg(fs), *selection)
	if code != 0 {
		return code
	}
	rc.json = *asJSON
	fromT, c1 := parseDateFlag(e, cmd, "--from", *from)
	if c1 != 0 {
		return c1
	}
	toT, c2 := parseDateFlag(e, cmd, "--to", *to)
	if c2 != 0 {
		return c2
	}
	fromT, toT = rc.window.Range(fromT, toT)
	if fromT.After(toT) {
		return failed(e, cmd, usagef("--from %s is after --to %s", fromT.Format("2006-01-02"), toT.Format("2006-01-02")))
	}
	if err := accounting.CheckTrendSpan(fromT, toT); err != nil {
		return failed(e, cmd, usageError{err})
	}
	return rc.emit(e, accounting.MonthlyTrend(rc.journals, rc.chart, fromT, toT, rc.mode))
}

// cmdReportCF is the cash flow statement over the period: the movements of
// the chart's cash accounts, by category (accounting.CashFlow).
func cmdReportCF(e *env, args []string) int {
	const cmd = "iris report cf"
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	selection := addReportSelectionFlags(fs)
	from := fs.String("from", "", "Period start (YYYY-MM-DD). Default: the fiscal-year start of --to, else of the book's fiscal year.")
	to := fs.String("to", "", "Period end (YYYY-MM-DD). Default: today, or the book's fiscal-year boundary when today is outside it.")
	asJSON := addJSONFlag(fs)
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: %s [--from D] [--to D] [--json] [book-path]\n", cmd)
		fmt.Fprintln(fs.Output(), "\nFlags:")
		fs.PrintDefaults()
	}
	if err := parseBookFlags(e, fs, args, 0); err != nil {
		return flagExitCode(err)
	}
	if fs.NArg() > 1 {
		fs.Usage()
		return 2
	}
	rc, code := loadReportContext(e, cmd, firstArg(fs), *selection)
	if code != 0 {
		return code
	}
	rc.json = *asJSON
	fromT, c1 := parseDateFlag(e, cmd, "--from", *from)
	if c1 != 0 {
		return c1
	}
	toT, c2 := parseDateFlag(e, cmd, "--to", *to)
	if c2 != 0 {
		return c2
	}
	fromT, toT = rc.window.Range(fromT, toT)
	if fromT.After(toT) {
		return failed(e, cmd, usagef("--from %s is after --to %s", fromT.Format("2006-01-02"), toT.Format("2006-01-02")))
	}
	// An empty statement explains itself (NO_CASH_ACCOUNTS in diagnostics).
	return rc.emit(e, accounting.CashFlow(rc.journals, rc.chart, fromT, toT, rc.mode))
}

func cmdReportBS(e *env, args []string) int {
	const cmd = "iris report bs"
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	selection := addReportSelectionFlags(fs)
	asOf := fs.String("as-of", "", "Balances dated on or before this date (YYYY-MM-DD). Default: today, or the book's fiscal-year boundary when today is outside it.")
	compare := fs.String("compare", "", "prior-year: add last year's balances at the end of the same month (from config/prior-year.yaml, written by iris yearend).")
	asJSON := addJSONFlag(fs)
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: %s [--as-of YYYY-MM-DD] [--compare prior-year] [--json] [book-path]\n", cmd)
		fmt.Fprintln(fs.Output(), "\nFlags:")
		fs.PrintDefaults()
	}
	if err := parseBookFlags(e, fs, args, 0); err != nil {
		return flagExitCode(err)
	}
	if fs.NArg() > 1 {
		fs.Usage()
		return 2
	}
	rc, code := loadReportContext(e, cmd, firstArg(fs), *selection)
	if code != 0 {
		return code
	}
	rc.json = *asJSON
	cutoff, c := parseDateFlag(e, cmd, "--as-of", *asOf)
	if c != 0 {
		return c
	}
	prior, missing, code := comparePriorYear(e, cmd, *compare, rc.bookPath, rc.scale)
	if code != 0 {
		return code
	}
	bs := accounting.BalanceSheet(rc.journals, rc.chart, rc.window.AsOf(cutoff), rc.mode)
	if missing {
		bs.Diagnostics = append(bs.Diagnostics, accounting.PriorYearMissing())
	}
	if prior != nil {
		bs.Prior = accounting.CompareBS(&bs.Assets, &bs.Liabilities, &bs.Equity, prior, rc.chart, rc.window.AsOf(cutoff))
		bs.Lines = accounting.BSLayout(bs.Assets, bs.Liabilities, rc.chart, book.UniversalLayout())
		bs.ContraNets = accounting.ContraNets(rc.chart, bs.Assets, bs.Liabilities, bs.Equity)
	}
	if code := rc.emit(e, bs); code != 0 {
		return code
	}
	if !bs.Balanced {
		diff := bs.TotalAssets - (bs.TotalLiabilities + bs.TotalEquity + bs.CurrentEarnings)
		fmt.Fprintf(e.Err, "\nWARNING: balance sheet does not balance. Assets - (Liab+Equity+Earnings)=%s\n", book.FormatDecimalAmount(diff, rc.scale))
		return 1
	}
	return 0
}

func cmdReportLedger(e *env, args []string) int {
	const cmd = "iris report ledger"
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	selection := addReportSelectionFlags(fs)
	account := fs.String("account", "", "Account path to report (required), e.g. Assets:Bank:Main. A parent path rolls up the accounts beneath it.")
	asOf := fs.String("as-of", "", "Postings dated on or before this date (YYYY-MM-DD). Default: today, or the book's fiscal-year boundary when today is outside it.")
	from := fs.String("from", "", "List postings from this date (YYYY-MM-DD); earlier ones are carried in as openingBalance. Default: from the start.")
	asJSON := addJSONFlag(fs)
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: %s --account PATH [--from YYYY-MM-DD] [--as-of YYYY-MM-DD] [--json] [book-path]\n", cmd)
		fmt.Fprintln(fs.Output(), "\nFlags:")
		fs.PrintDefaults()
	}
	if err := parseBookFlags(e, fs, args, 0); err != nil {
		return flagExitCode(err)
	}
	if fs.NArg() > 1 {
		fs.Usage()
		return 2
	}
	if *account == "" {
		return failed(e, cmd, usagef("--account is required"))
	}
	rc, code := loadReportContext(e, cmd, firstArg(fs), *selection)
	if code != 0 {
		return code
	}
	rc.json = *asJSON
	relativizeJournalPaths(rc.journals, rc.bookPath)
	cutoff, c := parseDateFlag(e, cmd, "--as-of", *asOf)
	if c != 0 {
		return c
	}
	fromT, c := parseDateFlag(e, cmd, "--from", *from)
	if c != 0 {
		return c
	}
	if to := rc.window.AsOf(cutoff); fromT.After(to) {
		return failed(e, cmd, usagef("--from %s is after --as-of %s", fromT.Format("2006-01-02"), to.Format("2006-01-02")))
	}
	return rc.emit(e, accounting.AccountLedger(rc.journals, *account, fromT, rc.window.AsOf(cutoff), rc.mode))
}

// cmdReportSum implements `iris report sum --by KEY[,KEY...]` — the
// generic group-by aggregation over posted journal lines. Keys are
// universal field names (account, unit, payee, month) or dotted paths
// into a line's concern fields (e.g. tax.category,tax.rate for the JP
// 消費税 sums). The engine does the summing; deriving form figures from
// the buckets is the caller's (typically the LLM's) job.
func cmdReportSum(e *env, args []string) int {
	const cmd = "iris report sum"
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	selection := addReportSelectionFlags(fs)
	by := fs.String("by", "", "Comma-separated group-by keys: account, unit, payee, month, or a dotted concern path like tax.category. Required.")
	from := fs.String("from", "", "Start date (YYYY-MM-DD), inclusive. Default: the fiscal-year start of --to, else of the book's fiscal year.")
	to := fs.String("to", "", "End date (YYYY-MM-DD), inclusive. Default: today, or the book's fiscal-year boundary when today is outside it.")
	asJSON := addJSONFlag(fs)
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: %s --by KEY[,KEY...] [--from D] [--to D] [--json] [book-path]\n", cmd)
		fmt.Fprintln(fs.Output(), "\nFlags:")
		fs.PrintDefaults()
	}
	if err := parseBookFlags(e, fs, args, 0); err != nil {
		return flagExitCode(err)
	}
	if fs.NArg() > 1 {
		fs.Usage()
		return 2
	}
	var keys []string
	for _, k := range strings.Split(*by, ",") {
		if k = strings.TrimSpace(k); k != "" {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return failed(e, cmd, usagef("--by is required (e.g. --by account or --by tax.category,tax.rate)"))
	}
	rc, code := loadReportContext(e, cmd, firstArg(fs), *selection)
	if code != 0 {
		return code
	}
	rc.json = *asJSON
	fromT, c1 := parseDateFlag(e, cmd, "--from", *from)
	if c1 != 0 {
		return c1
	}
	toT, c2 := parseDateFlag(e, cmd, "--to", *to)
	if c2 != 0 {
		return c2
	}
	fromT, toT = rc.window.Range(fromT, toT)
	if fromT.After(toT) {
		return failed(e, cmd, usagef("--from %s is after --to %s", fromT.Format("2006-01-02"), toT.Format("2006-01-02")))
	}
	return rc.emit(e, accounting.SumBy(rc.journals, keys, fromT, toT, rc.mode))
}

// firstArg returns the single optional trailing positional (book-path), or
// "" when none was given. Callers have already rejected NArg() > 1.
func firstArg(fs *flag.FlagSet) string {
	if fs.NArg() == 1 {
		return fs.Arg(0)
	}
	return ""
}
