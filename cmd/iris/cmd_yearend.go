package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/yearend"
	"github.com/irisbooks/iris/book"
)

// yearendHelp is `iris yearend --help` above the flags. The online edition
// sets its own, which adds a linked book's cloud copy and a sealed next year.
var yearendHelp = `Usage: iris yearend [--to PATH] [--carry notes,raw] [--dry-run] [--json] [book-path]

Creates next year's book as a standalone copy: config, guides and policy
notes, assets still held, and an opening-balances journal from this year's
closing balances. Entries already dated in the new year move to the new book.

The next book covers the fiscal year after this one. Re-run with the same --to
after correcting this year, and the new book's opening entry is refreshed.`

// `iris yearend [<fy>]` ends a fiscal year. A book covers one business
// for one fiscal year, so the close creates the next year's book as a
// standalone copy: a new folder carrying the config, the guides and
// policy notes, the assets still held, and an opening-balances journal
// (期首残高 / 開始仕訳) computed from <fy>'s closing position. Entries
// already dated in the new year are moved over. When this book is linked
// to the cloud, the new book's cloud copy is created in the same run
// (access copied, inbound address moved) and both books are synced.
//
// Nothing links the two books afterwards. Re-running with the same --to
// refreshes the new book — its opening entry, new-year entries that
// appeared here since, held assets it lacks — which is how late
// corrections to <fy> reach the next year. The frozen-close rule holds:
// once the next year is sealed its opening entry is never rewritten; a
// mismatch is reported with the standard remedies.
//
//	exit 0 — done / already up to date / nothing to carry
//	exit 1 — frozen mismatch, refused move, or compute/write/cloud failure
//	exit 2 — usage / setup error
func cmdYearend(e *env, args []string) int {
	fs := flag.NewFlagSet("iris yearend", flag.ContinueOnError)
	to := fs.String("to", "", "Folder of the next year's book (default: beside this one, named after it and the new year)")
	carry := fs.String("carry", "", "Also carry, comma-separated: notes (all of notes/), raw (all of raw/)")
	local := fs.Bool("local", false, "Don't create or sync the cloud book, even when this book is linked")
	yes := fs.Bool("yes", false, "Create the cloud book without asking")
	dryRunHelp := "Preview the next book and opening balances without changing files"
	if yearendCloudCopy != nil {
		dryRunHelp += " or cloud state"
	} else {
		// Without a cloud copy they change nothing; still accepted, so a
		// script runs on either edition.
		unlistFlags(fs, "local", "yes")
	}
	dryRun := fs.Bool("dry-run", false, dryRunHelp)
	asJSON := addJSONFlag(fs)
	bookRoot := fs.String("book-path", "", "Local source book folder; alternative to the positional book path")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), yearendHelp)
		fmt.Fprintln(fs.Output(), "")
		fs.PrintDefaults()
	}
	if err := parseFlags(e, fs, args); err != nil {
		return flagExitCode(err)
	}
	arg, hint, ok := lifecycleBookArg("iris yearend", fs.Args())
	if !ok {
		return lifecycleUsageError(fs, hint)
	}
	if *bookRoot != "" {
		if arg != "" {
			fmt.Fprintln(e.Err, "iris yearend: choose --book-path or a positional book path")
			return 2
		}
		arg = *bookRoot
	}
	carryNotes, carryRaw, err := parseCarry(*carry)
	if err != nil {
		fmt.Fprintf(e.Err, "iris yearend: %v\n", err)
		return 2
	}
	bookPath, rc := resolveBookPath("iris yearend", arg, e.Err)
	if rc != 0 {
		return rc
	}
	if !book.IsBook(bookPath) {
		fmt.Fprintf(e.Err, "iris yearend: %s is not an IrisBooks book (missing %s)\n", bookPath, book.FileBook)
		return 2
	}
	cfg, err := book.ParseConfigFile(filepath.Join(bookPath, book.FileBook))
	if err != nil {
		fmt.Fprintf(e.Err, "iris yearend: parse book.yaml: %v\n", err)
		return 2
	}
	if cfg.IsArchive() {
		fmt.Fprintf(e.Err, "iris yearend: %s is an archive (read-only); year-end runs on a live book.\n", bookPath)
		return 2
	}
	fy, err := bookFiscalYear(cfg)
	if err != nil {
		fmt.Fprintf(e.Err, "iris yearend: %v.\n", err)
		return 2
	}

	journals, chart, entry, ok, err := yearendClosing(bookPath, cfg, fy)
	if err != nil {
		fmt.Fprintf(e.Err, "iris yearend: %v\n", err)
		return 1
	}
	if !*dryRun {
		warnUnpostedDrafts(e, journals, book.FiscalYearLastDay(fy, fiscalStartMonth(cfg)))
	}
	opts := nextBookOptions{
		to:         *to,
		carryNotes: carryNotes,
		carryRaw:   carryRaw,
		local:      *local,
		yes:        *yes,
		dryRun:     *dryRun,
		json:       *asJSON,
	}
	return yearendNextBook(e, bookPath, cfg, journals, chart, fy, entry, ok, opts)
}

// yearendClosing reads what the year's close is worked out from: the book's
// journals, their paths relative to the book, its chart (nil for a
// chartless book), and the entry that opens the next year from this year's
// closing balances (false when nothing is posted). The chart is read once,
// here: one that can't be read stops the close, as it stops validate and
// the reports, instead of classifying every account by its path.
func yearendClosing(bookPath string, cfg book.Config, fy int) ([]book.Journal, *book.ChartOfAccounts, book.Journal, bool, error) {
	journals, err := loadAllJournals(bookPath)
	if err != nil {
		return nil, nil, book.Journal{}, false, err
	}
	relativizeJournalPaths(journals, bookPath)
	chart, err := loadChart(bookPath)
	if err != nil {
		return nil, nil, book.Journal{}, false, err
	}
	accounts := chartAccounts(chart)
	entry, ok, err := closingEntry(cfg, journals, accounting.ChartTypes(accounts), accounting.OwnerAccount(accounts), retainedEarningsAccount(accounts), fy)
	return journals, chart, entry, ok, err
}

// yearendRunResult is what a run prints with --json: the preview's plan,
// carried out, with status "done", plus the next year's cloud book when
// it has one.
type yearendRunResult struct {
	yearendPreview
	CloudBookID string `json:"cloudBookId,omitempty"`
}

func parseCarry(s string) (notes, raw bool, err error) {
	for _, part := range strings.Split(s, ",") {
		switch strings.TrimSpace(part) {
		case "":
		case "notes":
			notes = true
		case "raw":
			raw = true
		default:
			return false, false, fmt.Errorf("--carry takes notes and/or raw, got %q", part)
		}
	}
	return notes, raw, nil
}

// retainedEarningsAccount is the chart account flagged
// `retained_earnings: true`, or "" when none is (or there is no chart).
func retainedEarningsAccount(accounts []book.Account) string {
	for _, a := range accounts {
		if a.RetainedEarnings {
			return a.Path
		}
	}
	return ""
}

// closingEntry builds FY fy's carry-forward: the opening-balances journal
// dated the first day of FY fy+1. ok=false when there is nothing to carry.
// owner says which accounts hold the owner's own money
// (accounting.OwnerAccount); retained is the chart's flagged
// retained-earnings account, if any.
func closingEntry(cfg book.Config, journals []book.Journal, chart map[string]book.AccountType, owner func(string) bool, retained string, fy int) (book.Journal, bool, error) {
	startMonth := fiscalStartMonth(cfg)

	equity := make([]string, 0, 4)
	for path, t := range chart {
		if t == book.AccountEquity {
			equity = append(equity, path)
		}
	}
	retainedAccount, resolveErr := yearend.ResolveRetainedAccount(retained, equity)

	// Closing position of FY fy: trial balance as of the FY's last day.
	// The book holds only fy (its opening entry, when carried, is its
	// first entry and has no income/expense lines), so retained earnings
	// below is fy's net income — prior years' income is already folded
	// into the opening equity.
	asOf := book.FiscalYearLastDay(fy, startMonth)
	balances := accounting.TrialBalance(journals, asOf)

	var nets []yearend.AccountNet
	// fold is what lands on the retained account: net income, plus the
	// owner's accounts, which close into the owner's capital.
	var fold int64
	for _, b := range balances {
		switch {
		case accounting.Classify(b.Account, chart) == book.AccountIncome, accounting.Classify(b.Account, chart) == book.AccountExpense:
			// Reset to zero; their net folds into retained earnings.
			fold += b.Credits - b.Debits
		case b.Account != retainedAccount && owner(b.Account):
			// The owner's draws and contributions (事業主貸 / 事業主借)
			// start each year at zero: their net folds into the owner's
			// capital, as on paper.
			fold += b.Credits - b.Debits
		default:
			// Asset / liability / equity — and unknown accounts, which
			// carry as-is so the entry keeps the balance identity even
			// on chartless lenient-mode books.
			nets = append(nets, yearend.AccountNet{Account: b.Account, Net: b.Debits - b.Credits})
		}
	}
	if resolveErr != nil && fold != 0 {
		return book.Journal{}, false, resolveErr
	}

	var positions []yearend.UnitPosition
	for _, p := range unitPositions(journals, chart, asOf) {
		if p.Account == retainedAccount || !owner(p.Account) {
			positions = append(positions, p)
		}
	}

	if p, found := yearend.Uncarried(positions); found {
		return book.Journal{}, false, uncarriedError(cfg, p)
	}

	openStart, _ := book.FiscalYearRange(fy+1, startMonth)
	entry, ok := yearend.Build(yearend.Input{
		Balances:         nets,
		Positions:        positions,
		RetainedEarnings: fold,
		RetainedAccount:  retainedAccount,
		Date:             book.Date{Time: openStart},
		Payee:            openingPayee(cfg.Language, fy),
		Body:             fmt.Sprintf("Auto-generated by `iris yearend` in the FY%d book. Balance-sheet accounts carry forward at their closing balance; income, expense and the owner's accounts reset to zero and fold into %s. Re-run the command after amending FY%d while FY%d is still open.", fy, retainedAccount, fy, fy+1),
	})
	if ok {
		// The next book's validate reads this entry as it reads any other.
		if errs := accounting.ValidateJournal(entry, nil); len(errs) > 0 {
			problems := make([]string, len(errs))
			for i, err := range errs {
				problems[i] = err.Error()
			}
			return book.Journal{}, false, fmt.Errorf("the opening entry for FY%d would not pass iris validate: %s", fy+1, strings.Join(problems, "; "))
		}
	}
	return entry, ok, nil
}

// uncarriedError explains a position the opening entry can't carry
// (yearend.Uncarried).
func uncarriedError(cfg book.Config, p yearend.UnitPosition) error {
	side, quantity := "debit", p.Quantity
	if quantity < 0 {
		side, quantity = "credit", -quantity
	}
	amount := fmt.Sprint(quantity)
	if u, ok := cfg.UnitTable().Lookup(p.Unit); ok {
		amount = book.FormatDecimalAmount(quantity, u.Scale)
	}
	money := "no money"
	switch {
	case p.Net > 0:
		money = "a debit of " + book.FormatDecimalAmount(p.Net, cfg.Scale)
	case p.Net < 0:
		money = "a credit of " + book.FormatDecimalAmount(-p.Net, cfg.Scale)
	}
	return fmt.Errorf("%s holds %s %s on the %s side, but its lines with that unit carry %s, so the opening entry can't carry the units with their cost. Record the cost of the units that left on the line that removed them, with any difference as a gain or loss, then run iris yearend again", p.Account, amount, p.Unit, side, money)
}

// openingPayee names the opening-balances entry in the book's language,
// which drives display strings; English for any language without one.
func openingPayee(language string, fy int) string {
	if language == "ja" {
		return fmt.Sprintf("期首残高（FY%d から繰越）", fy)
	}
	return fmt.Sprintf("Opening balances (carried forward from FY%d)", fy)
}

// unitPositions sums each balance-sheet account's unit-tracked holdings
// as of asOf: quantity and money over every posted line of the unit
// dated on or before asOf — the same window as the account's balance
// (accounting.TrialBalance) the money is carved from.
func unitPositions(journals []book.Journal, chart map[string]book.AccountType, asOf time.Time) []yearend.UnitPosition {
	type key struct{ account, unit string }
	agg := map[key]*yearend.UnitPosition{}
	for i := range journals {
		j := &journals[i]
		if j.Status != book.StatusPosted || j.Date.After(asOf) {
			continue
		}
		for _, l := range j.Lines {
			if l.Unit == "" {
				continue
			}
			switch accounting.Classify(l.Account, chart) {
			case book.AccountIncome, book.AccountExpense:
				continue
			}
			k := key{l.Account, l.Unit}
			p := agg[k]
			if p == nil {
				p = &yearend.UnitPosition{Account: l.Account, Unit: l.Unit}
				agg[k] = p
			}
			if l.Side == book.SideCredit || (l.Side == "" && l.Credit > 0) {
				p.Quantity -= l.Quantity
			} else {
				p.Quantity += l.Quantity
			}
			p.Net += l.Debit - l.Credit
		}
	}
	out := make([]yearend.UnitPosition, 0, len(agg))
	for _, p := range agg {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Account != out[j].Account {
			return out[i].Account < out[j].Account
		}
		return out[i].Unit < out[j].Unit
	})
	return out
}

func fiscalStartMonth(cfg book.Config) int {
	if cfg.FiscalStartMonth < 1 || cfg.FiscalStartMonth > 12 {
		return 1
	}
	return cfg.FiscalStartMonth
}

// openingBalanceRel is the deterministic path of a fiscal year's
// opening-balances entry: the canonical folder of the year's first day.
// The "0000-" prefix sorts it first within the month.
func openingBalanceRel(openStart time.Time) string {
	return book.CanonicalJournalDir(openStart) + "/0000-opening-balances.md"
}

// writeOpeningEntry writes (or refreshes) the opening entry at rel in the
// book at bookPath, applying the frozen-close rule: a closed (locked-
// sealed) fy+1 keeps its entry exactly as filed, and a divergence is
// reported, never rewritten.
func writeOpeningEntry(e *env, bookPath, rel string, content []byte, fy, lines int) int {
	abs := filepath.Join(bookPath, filepath.FromSlash(rel))
	existing, readErr := os.ReadFile(abs)
	exists := readErr == nil
	if exists && bytes.Equal(existing, content) {
		fmt.Fprintf(e.Out, "FY %d opening balances already up to date: %s\n", fy+1, rel)
		return 0
	}
	if closedFYsForBook(bookPath)[fy+1] {
		fmt.Fprintln(e.Err, "iris yearend:", sealedOpeningRefusal(exists, rel, fy))
		return 1
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		fmt.Fprintf(e.Err, "iris yearend: mkdir: %v\n", err)
		return 1
	}
	if err := os.WriteFile(abs, content, 0o644); err != nil {
		fmt.Fprintf(e.Err, "iris yearend: write %s: %v\n", rel, err)
		return 1
	}
	verb := "Wrote"
	if exists {
		verb = "Updated"
	}
	fmt.Fprintf(e.Out, "%s FY %d opening balances: %s (%d lines)\n", verb, fy+1, rel, lines)
	return 0
}

// sealedOpeningRefusal says why a closed FY fy+1 keeps its opening entry as
// filed, and what to do about a difference.
func sealedOpeningRefusal(exists bool, rel string, fy int) string {
	if !exists {
		return fmt.Sprintf("FY %d is closed and has no opening-balances entry; run `iris reopen` in the FY %d book first if you really want to add one.", fy+1, fy+1)
	}
	return fmt.Sprintf("FY %d's closing balances no longer match FY %d's opening entry (%s).\n", fy, fy+1, rel) +
		fmt.Sprintf("FY %d is closed, so the entry stays as filed. Either:\n", fy+1) +
		"  - book the difference as a prior-period correction in the current period, or\n" +
		fmt.Sprintf("  - run `iris reopen` in the FY %d book, re-run `iris yearend` here, review, and re-seal.", fy+1)
}

// countUnpostedDrafts counts draft journals dated on or before
// the close date — they don't contribute to the carry-forward (reports
// are posted-only), which is easy to miss when closing a year.
func countUnpostedDrafts(journals []book.Journal, asOf time.Time) int {
	n := 0
	for i := range journals {
		j := &journals[i]
		if j.Status != book.StatusPosted && !j.Date.After(asOf) {
			n++
		}
	}
	return n
}

func warnUnpostedDrafts(e *env, journals []book.Journal, asOf time.Time) {
	n := countUnpostedDrafts(journals, asOf)
	if n > 0 {
		fmt.Fprintf(e.Err, "warning: %d draft journal(s) dated on or before the close — they are NOT carried. Post them (`status: posted`) first if they belong in the year.\n", n)
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
