package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/display"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/reconciliation"
)

func cmdReconcile(e *env, args []string) int {
	flags := flag.NewFlagSet("iris reconcile", flag.ContinueOnError)
	asJSON := addJSONFlag(flags)
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: iris reconcile [--json] [book-path]")
		fmt.Fprintln(flags.Output(), "Check config/balance-assertions.yaml against local files and evidence hashes.")
		fmt.Fprintln(flags.Output(), "Without that file there is nothing to check. Prints text; --json prints JSON with exact decimal strings.")
		fmt.Fprintln(flags.Output(), "Read-only; exit 1 for mismatches, unavailable evidence or invalid inputs.")
		flags.PrintDefaults()
	}
	if err := parseBookFlags(e, flags, args, 0); err != nil {
		return flagExitCode(err)
	}
	if flags.NArg() > 1 {
		flags.Usage()
		return 2
	}
	root, code := resolveBookPath("iris reconcile", flags.Arg(0), e.Err)
	if code != 0 {
		return code
	}
	result, err := reconciliation.ReadBook(root)
	if err != nil {
		fmt.Fprintf(e.Err, "iris reconcile: %v\n", err)
		return 1
	}
	if code := emitOutput(e, result, nil, *asJSON, textOptions{}); code != 0 {
		return code
	}
	if !result.OK {
		return 1
	}
	return 0
}

// balanceAssertionChecks turns each balance assertion's result into the
// findings `iris validate` reports, and keeps every outcome for checked.reproduced.
func balanceAssertionChecks(root string) ([]book.Issue, []validateReplay) {
	report, err := reconciliation.ReadBook(root)
	if err != nil {
		return []book.Issue{book.NewIssue("error", book.FileBalanceAssertions, bookmsg.BalanceAssertionInvalid, map[string]any{"err": err.Error()})}, nil
	}
	var issues []book.Issue
	replays := make([]validateReplay, 0, len(report.Results))
	for _, result := range report.Results {
		replays = append(replays, validateReplay{
			Kind: "assertion", File: book.FileBalanceAssertions, OK: result.DifferenceMinor == "0" && result.EvidenceStatus == "matched",
			ID: result.ID, Account: result.Account, Date: result.Date, Expected: result.Expected, Unit: result.Unit, Evidence: result.Evidence.Path,
		})
		if result.DifferenceMinor != "0" {
			issues = append(issues, book.NewIssue("error", book.FileBalanceAssertions, bookmsg.BalanceAssertionMismatch, map[string]any{"id": result.ID, "account": result.Account, "date": result.Date, "scope": result.Scope, "unit": result.Unit, "actual": result.Actual, "expected": result.Expected, "difference": result.Difference}))
		}
		if result.EvidenceStatus != "matched" {
			issues = append(issues, book.NewIssue("error", book.FileBalanceAssertions, bookmsg.BalanceAssertionEvidence, map[string]any{"id": result.ID, "path": result.Evidence.Path, "status": result.EvidenceStatus}))
		}
	}
	return issues, replays
}

// accountHints are the hints, on the chart file, about the accounts used,
// the accounts the book's journals use: one per account, however many lines
// use it. An account the statements
// can't place (accounting.UnsectionedAccounts) is one; when the chart doesn't
// list it, the hint says to add it or a parent. In a lenient book every other
// unlisted account with a recognised prefix is one too, saying where its type
// and section come from. An unlisted account with no prefix is an error on
// each journal that uses it instead (accounting.UnlistedAccounts).
func accountHints(chart []book.Account, used []string, strict bool) []book.Issue {
	listed := accounting.ChartTypes(chart)
	hinted := map[string]bool{}
	var out []book.Issue
	for _, account := range accounting.UnsectionedAccounts(used, chart) {
		hinted[account] = true
		code := bookmsg.AccountNoSection
		if _, ok := listed[account]; !ok {
			code = bookmsg.AccountNoSectionUnlisted
		}
		out = append(out, book.NewIssue("hint", book.FileChart, code, map[string]any{"account": account}))
	}
	if strict {
		return out
	}
	var unlisted []string
	for _, account := range used {
		if _, ok := listed[account]; !ok && !hinted[account] && accounting.ClassifyByPrefix(account) != "" {
			hinted[account] = true
			unlisted = append(unlisted, account)
		}
	}
	accounting.NewChartOrder(chart).Sort(unlisted)
	for _, account := range unlisted {
		out = append(out, book.NewIssue("hint", book.FileChart, bookmsg.AccountUnlisted, map[string]any{"account": account}))
	}
	return out
}

// priorYearIssues ties config/prior-year.yaml, when the book has one, to
// its opening-balances entry (accounting.PriorYearOpeningDifferences): a
// difference means one of them is stale or was edited, and the comparison
// with last year would not match this year's opening balances.
func priorYearIssues(root string, cfg book.Config, loadJournals func() ([]book.Journal, error)) []book.Issue {
	p, err := book.ParsePriorYearFile(filepath.Join(root, book.FilePriorYear), cfg.Scale)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return []book.Issue{book.NewIssue("error", book.FilePriorYear, bookmsg.PriorYearInvalid, map[string]any{"err": err.Error()})}
	}
	journals, err := loadJournals()
	if err != nil {
		return []book.Issue{book.NewIssue("error", book.FilePriorYear, bookmsg.PriorYearInvalid, map[string]any{"err": err.Error()})}
	}
	// A chart that can't be read is reported on its own file by validate;
	// the comparison would classify every account by its path prefix.
	accounts, err := loadChartAccounts(root)
	if err != nil {
		return nil
	}
	money := func(minor int64) string { return display.FormatAmount(minor, cfg.Currency, cfg.Scale) }
	var issues []book.Issue
	for _, d := range accounting.PriorYearOpeningDifferences(p, journals, accounts) {
		args := map[string]any{"account": d.Account, "expected": money(d.Expected), "actual": money(d.Actual)}
		code := bookmsg.PriorYearOpening
		if d.Account == "" {
			code = bookmsg.PriorYearOpeningEquity
		}
		issues = append(issues, book.NewIssue("warning", book.FilePriorYear, code, args))
	}
	return issues
}
