package accounting_test

// Property-based tests: the statement invariants of TESTING.md, checked on
// books internal/testgen builds. Plain `go test` checks each property on
// testgen.Seeds(seedBooks); `go test -fuzz=FuzzX ./accounting` searches for
// a counterexample, and a failing input saved under testdata/fuzz/ becomes a
// regression case.

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/testgen"
	"github.com/irisbooks/iris/jsonx"
)

// seedBooks is how many generated books each property checks per plain run.
const seedBooks = 200

func addSeeds(f *testing.F) {
	for _, seed := range testgen.Seeds(seedBooks) {
		f.Add(seed)
	}
}

// statements is every report over one set of journals, for the fiscal year.
type statements struct {
	TB      accounting.TBStatement
	PL      accounting.PLStatement
	BS      accounting.BSStatement
	Trend   accounting.TrendStatement
	CF      accounting.CashFlowStatement
	Ledgers map[string]accounting.Ledger
}

func report(journals []book.Journal, chart []book.Account) statements {
	s := statements{
		TB:      accounting.TrialBalanceReport(journals, chart, testgen.To),
		PL:      accounting.ProfitAndLoss(journals, chart, testgen.From, testgen.To),
		BS:      accounting.BalanceSheet(journals, chart, testgen.To),
		Trend:   accounting.MonthlyTrend(journals, chart, testgen.From, testgen.To),
		CF:      accounting.CashFlow(journals, chart, testgen.From, testgen.To),
		Ledgers: map[string]accounting.Ledger{},
	}
	for _, row := range s.TB.Rows {
		s.Ledgers[row.Account] = accounting.AccountLedger(journals, row.Account, testgen.From, testgen.To)
	}
	return s
}

// signed is a ledger balance as debit minus credit.
func signed(amount int64, side book.Side) int64 {
	if side == book.SideCredit {
		return -amount
	}
	return amount
}

// FuzzStatementsReconcile checks that one book's statements agree.
// I1: the trial balance balances and totals every posted line.
// I2: assets = liabilities + equity + current earnings, which is the P&L's net.
// I3: monthly P&L sums to the year's; month-end balances end at the balance
// sheet; each account's ledger totals its trial-balance row.
// I13: the cash flow statement's sections sum to the change in cash.
func FuzzStatementsReconcile(f *testing.F) {
	addSeeds(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		b := testgen.NewBook(data)
		s := report(b.Journals, b.Accounts())

		// I1
		var debits, credits int64
		for _, j := range b.Posted() {
			for _, l := range j.Lines {
				debits += l.Debit
				credits += l.Credit
			}
		}
		if !s.TB.Balanced || s.TB.TotalDebit != s.TB.TotalCredit || s.TB.TotalDebit != debits || s.TB.TotalCredit != credits {
			t.Fatalf("I1: trial balance %d/%d balanced=%v; posted lines %d/%d", s.TB.TotalDebit, s.TB.TotalCredit, s.TB.Balanced, debits, credits)
		}
		var rowDebits, rowCredits int64
		for _, row := range s.TB.Rows {
			rowDebits += row.Debits
			rowCredits += row.Credits
		}
		if rowDebits != s.TB.TotalDebit || rowCredits != s.TB.TotalCredit {
			t.Fatalf("I1: rows sum to %d/%d, totals say %d/%d", rowDebits, rowCredits, s.TB.TotalDebit, s.TB.TotalCredit)
		}

		// I2
		if s.PL.Net != s.PL.TotalIncome-s.PL.TotalExpense {
			t.Fatalf("I2: P&L net %d, income %d − expense %d", s.PL.Net, s.PL.TotalIncome, s.PL.TotalExpense)
		}
		if !s.BS.Balanced || s.BS.TotalAssets != s.BS.TotalLiabilities+s.BS.TotalEquity+s.BS.CurrentEarnings {
			t.Fatalf("I2: assets %d ≠ liabilities %d + equity %d + earnings %d (balanced=%v)",
				s.BS.TotalAssets, s.BS.TotalLiabilities, s.BS.TotalEquity, s.BS.CurrentEarnings, s.BS.Balanced)
		}
		if s.BS.CurrentEarnings != s.PL.Net {
			t.Fatalf("I2: current earnings %d, P&L net %d", s.BS.CurrentEarnings, s.PL.Net)
		}

		// I3: the trend against the P&L and the balance sheet.
		if !s.Trend.Balanced {
			t.Fatalf("I3: monthly trend doesn't balance at every month-end")
		}
		plNets := map[string]int64{}
		for _, row := range append(slices.Clone(s.PL.Income), s.PL.Expenses...) {
			plNets[row.Account] = row.Net
		}
		for _, row := range append(slices.Clone(s.Trend.Income), s.Trend.Expenses...) {
			var sum int64
			for _, v := range row.Values {
				sum += v
			}
			if sum != row.Total || row.Total != plNets[row.Account] {
				t.Fatalf("I3: %s months sum to %d, total %d, P&L %d", row.Account, sum, row.Total, plNets[row.Account])
			}
		}
		if s.Trend.NetIncome.Total != s.PL.Net {
			t.Fatalf("I3: trend net income %d, P&L net %d", s.Trend.NetIncome.Total, s.PL.Net)
		}
		bsNets := map[string]int64{}
		for _, row := range append(append(slices.Clone(s.BS.Assets), s.BS.Liabilities...), s.BS.Equity...) {
			bsNets[row.Account] = row.Net
		}
		for _, row := range append(append(slices.Clone(s.Trend.Assets), s.Trend.Liabilities...), s.Trend.Equity...) {
			if len(row.Values) == 0 || row.Values[len(row.Values)-1] != bsNets[row.Account] {
				t.Fatalf("I3: %s ends the trend at %v, balance sheet %d", row.Account, row.Values, bsNets[row.Account])
			}
		}
		// I3: each ledger against its trial-balance row.
		for _, row := range s.TB.Rows {
			led := s.Ledgers[row.Account]
			if led.TotalDebit != row.Debits || led.TotalCredit != row.Credits ||
				signed(led.ClosingBalance, led.ClosingBalanceSide) != row.Debits-row.Credits {
				t.Fatalf("I3: %s ledger %d/%d closing %d %s; trial balance %d/%d",
					row.Account, led.TotalDebit, led.TotalCredit, led.ClosingBalance, led.ClosingBalanceSide, row.Debits, row.Credits)
			}
		}

		// I13
		cf := s.CF
		sections := cf.Operating.Total + cf.Investing.Total + cf.Financing.Total + cf.UnclassifiedTotal
		if cf.Flows != nil {
			sections += cf.Flows.Total
		}
		if cf.ClosingCash-cf.OpeningCash != cf.NetChange || sections != cf.NetChange {
			t.Fatalf("I13: opening %d, closing %d, net change %d, sections %d", cf.OpeningCash, cf.ClosingCash, cf.NetChange, sections)
		}
		var cash int64
		for _, row := range s.TB.Rows {
			if slices.Contains(cf.CashAccounts, row.Account) {
				cash += row.Debits - row.Credits
			}
		}
		if cash != cf.ClosingCash {
			t.Fatalf("I13: cash accounts hold %d, closing cash %d", cash, cf.ClosingCash)
		}
	})
}

// FuzzReadOrder checks I4: the order journals are read in changes no
// report, and renaming their files changes no figure. inventoryReadOrder
// checks the same of the inventory calculations on a trading book, whose
// renames keep each day's order.
func FuzzReadOrder(f *testing.F) {
	addSeeds(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		b := testgen.NewBook(data)
		want := report(b.Journals, b.Accounts())

		src := testgen.NewSource(append([]byte{}, data...))
		shuffled := slices.Clone(b.Journals)
		for i := len(shuffled) - 1; i > 0; i-- {
			k := src.Intn(i + 1)
			shuffled[i], shuffled[k] = shuffled[k], shuffled[i]
		}
		sameReports(t, "I4 shuffled", want, report(shuffled, b.Accounts()))

		renamed := slices.Clone(b.Journals)
		for i := range renamed {
			renamed[i].FilePath = fmt.Sprintf("journals/%d-%02d/renamed-%03d.md", testgen.FiscalYear, renamed[i].Date.Month(), len(renamed)-i)
		}
		sameFigures(t, "I4 renamed", want, report(renamed, b.Accounts()))

		inventoryReadOrder(t, data)
	})
}

// FuzzSplitAndReverse checks I5: splitting a journal into two balanced ones,
// or adding a journal and its reversal, changes no balance.
func FuzzSplitAndReverse(f *testing.F) {
	addSeeds(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		b := testgen.NewBook(data)
		want := report(b.Journals, b.Accounts())
		src := testgen.NewSource(append([]byte{}, data...))

		// Split: move x of one debit line and one credit line into a new
		// journal, which balances, and leave the rest, which still does.
		if i, d, c, ok := splittable(b.Journals); ok {
			j := b.Journals[i]
			x := 1 + src.Int64n(min(j.Lines[d].Debit, j.Lines[c].Credit)-1)
			part := j
			part.FilePath = j.FilePath + ".split.md"
			part.Lines = []book.JournalLine{
				{Account: j.Lines[d].Account, Side: book.SideDebit, Debit: x},
				{Account: j.Lines[c].Account, Side: book.SideCredit, Credit: x},
			}
			rest := j
			rest.Lines = slices.Clone(j.Lines)
			rest.Lines[d].Debit -= x
			rest.Lines[c].Credit -= x
			split := slices.Clone(b.Journals)
			split[i] = rest
			split = append(split, part)
			sameFigures(t, "I5 split", want, report(split, b.Accounts()))
		}

		// Reverse: add one more journal and the same journal with its sides
		// swapped. Gross debits and credits grow; balances don't.
		extra := testgen.NewJournal(src, b.Chart, 900)
		extra.Status = book.StatusPosted
		reversal := extra
		reversal.FilePath = extra.FilePath + ".reversal.md"
		reversal.Lines = slices.Clone(extra.Lines)
		for k, l := range reversal.Lines {
			reversal.Lines[k].Debit, reversal.Lines[k].Credit = l.Credit, l.Debit
			reversal.Lines[k].Side = map[book.Side]book.Side{book.SideDebit: book.SideCredit, book.SideCredit: book.SideDebit}[l.Side]
		}
		got := report(append(slices.Clone(b.Journals), extra, reversal), b.Accounts())
		sameBalances(t, "I5 reversed", want, got)
	})
}

// FuzzDraftsIgnored checks I6: drafts, however malformed, never change a
// posted-only report.
func FuzzDraftsIgnored(f *testing.F) {
	addSeeds(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		b := testgen.NewBook(data)
		want := report(b.Posted(), b.Accounts())
		withDrafts := slices.Clone(b.Journals)
		// Drafts a person is still writing: one line, an amount left to fill.
		src := testgen.NewSource(append([]byte{}, data...))
		half := testgen.NewJournal(src, b.Chart, 901)
		half.Status, half.Lines = book.StatusDraft, half.Lines[:1]
		blank := testgen.NewJournal(src, b.Chart, 902)
		blank.Status = book.StatusDraft
		blank.Lines[0].Debit, blank.Lines[0].Credit = 0, 0
		withDrafts = append(withDrafts, half, blank)
		sameReports(t, "I6", want, report(withDrafts, b.Accounts()))
	})
}

// splittable finds a posted journal with a debit line and a credit line of at
// least 2 minor units each, so both halves of a split keep a non-zero amount.
func splittable(journals []book.Journal) (index, debit, credit int, ok bool) {
	for i, j := range journals {
		if j.Status != book.StatusPosted {
			continue
		}
		debit, credit = -1, -1
		for k, l := range j.Lines {
			if l.Debit >= 2 && debit < 0 {
				debit = k
			}
			if l.Credit >= 2 && credit < 0 {
				credit = k
			}
		}
		if debit >= 0 && credit >= 0 {
			return i, debit, credit, true
		}
	}
	return 0, 0, 0, false
}

// sameReports requires every report to be identical, ledgers included.
func sameReports(t *testing.T, what string, want, got statements) {
	t.Helper()
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("%s: reports differ\n%s", what, firstDifference(want, got))
	}
}

// sameFigures requires every statement to be identical, and each ledger's
// totals and balances; a ledger's rows may list other journals.
func sameFigures(t *testing.T, what string, want, got statements) {
	t.Helper()
	w, g := want, got
	w.Ledgers, g.Ledgers = nil, nil
	// The cash flow statement attributes a journal's cash to its other
	// accounts, so a split may move cash between sections; the change in
	// cash stays.
	w.CF, g.CF = accounting.CashFlowStatement{}, accounting.CashFlowStatement{}
	if !reflect.DeepEqual(w, g) {
		t.Fatalf("%s: statements differ\n%s", what, firstDifference(w, g))
	}
	sameCash(t, what, want.CF, got.CF)
	sameLedgerTotals(t, what, want, got, true)
}

// sameBalances requires every account's balance and every statement total
// to be unchanged; gross debit and credit totals may differ.
func sameBalances(t *testing.T, what string, want, got statements) {
	t.Helper()
	nets := func(s statements) map[string]int64 {
		out := map[string]int64{}
		for _, row := range s.TB.Rows {
			if row.Debits-row.Credits != 0 {
				out[row.Account] = row.Debits - row.Credits
			}
		}
		return out
	}
	if w, g := nets(want), nets(got); !reflect.DeepEqual(w, g) {
		t.Fatalf("%s: account balances differ: %v → %v", what, w, g)
	}
	if want.PL.Net != got.PL.Net || want.PL.TotalIncome != got.PL.TotalIncome || want.PL.TotalExpense != got.PL.TotalExpense {
		t.Fatalf("%s: P&L %d/%d/%d → %d/%d/%d", what, want.PL.TotalIncome, want.PL.TotalExpense, want.PL.Net,
			got.PL.TotalIncome, got.PL.TotalExpense, got.PL.Net)
	}
	if want.BS.TotalAssets != got.BS.TotalAssets || want.BS.TotalLiabilities != got.BS.TotalLiabilities ||
		want.BS.TotalEquity != got.BS.TotalEquity || want.BS.CurrentEarnings != got.BS.CurrentEarnings {
		t.Fatalf("%s: balance sheet totals differ", what)
	}
	sameCash(t, what, want.CF, got.CF)
	sameLedgerTotals(t, what, want, got, false)
}

func sameCash(t *testing.T, what string, want, got accounting.CashFlowStatement) {
	t.Helper()
	if want.OpeningCash != got.OpeningCash || want.ClosingCash != got.ClosingCash || want.NetChange != got.NetChange {
		t.Fatalf("%s: cash %d→%d (%d) became %d→%d (%d)", what, want.OpeningCash, want.ClosingCash, want.NetChange,
			got.OpeningCash, got.ClosingCash, got.NetChange)
	}
}

// sameLedgerTotals compares each account's ledger balance, and its gross
// totals when gross is set.
func sameLedgerTotals(t *testing.T, what string, want, got statements, gross bool) {
	t.Helper()
	for account, w := range want.Ledgers {
		g, ok := got.Ledgers[account]
		if !ok {
			if w.ClosingBalance != 0 {
				t.Fatalf("%s: ledger %s is gone", what, account)
			}
			continue
		}
		if w.ClosingBalance != g.ClosingBalance || w.ClosingBalanceSide != g.ClosingBalanceSide ||
			(gross && (w.TotalDebit != g.TotalDebit || w.TotalCredit != g.TotalCredit)) {
			t.Fatalf("%s: ledger %s %d/%d closing %d %s → %d/%d closing %d %s", what, account,
				w.TotalDebit, w.TotalCredit, w.ClosingBalance, w.ClosingBalanceSide,
				g.TotalDebit, g.TotalCredit, g.ClosingBalance, g.ClosingBalanceSide)
		}
	}
}

// firstDifference shows where two values' JSON first differs.
func firstDifference(want, got any) string {
	w, _ := jsonx.Marshal(want)
	g, _ := jsonx.Marshal(got)
	i := 0
	for i < len(w) && i < len(g) && w[i] == g[i] {
		i++
	}
	from := max(0, i-120)
	return fmt.Sprintf("want …%s\ngot  …%s", clip(w, from, i+120), clip(g, from, i+120))
}

func clip(b []byte, from, to int) string { return string(b[min(from, len(b)):min(to, len(b))]) }
