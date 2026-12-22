package accounting

import (
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
)

func TestAccountLedger_RunningBalanceAndTotals(t *testing.T) {
	led := AccountLedger(reportBook(), "Assets:Bank", time.Time{}, mustTime(t, "2026-12-31"))
	if len(led.Entries) != 4 {
		t.Fatalf("entries = %d; want 4 (draft entry excluded)", len(led.Entries))
	}
	// Running balance: 100000 → 150000 → 180000 → 160000.
	wantBal := []int64{100000, 150000, 180000, 160000}
	for i, e := range led.Entries {
		if e.Balance != wantBal[i] {
			t.Errorf("entry %d balance = %d; want %d", i, e.Balance, wantBal[i])
		}
	}
	if led.TotalDebit != 180000 || led.TotalCredit != 20000 || led.ClosingBalance != 160000 {
		t.Errorf("totals: debits=%d credits=%d balance=%d; want 180000/20000/160000", led.TotalDebit, led.TotalCredit, led.ClosingBalance)
	}
}

func TestAccountLedger_AsOfCutoffAndEmpty(t *testing.T) {
	// Cutoff before the May sale: only the two April postings count.
	led := AccountLedger(reportBook(), "Assets:Bank", time.Time{}, mustTime(t, "2026-04-30"))
	if len(led.Entries) != 2 || led.ClosingBalance != 150000 {
		t.Errorf("as-of 2026-04-30: entries=%d balance=%d; want 2/150000", len(led.Entries), led.ClosingBalance)
	}
	// Unknown account → empty (non-nil) entries, zero balance.
	empty := AccountLedger(reportBook(), "Assets:Nope", time.Time{}, mustTime(t, "2026-12-31"))
	if empty.Entries == nil || len(empty.Entries) != 0 || empty.ClosingBalance != 0 {
		t.Errorf("unknown account should be empty non-nil, got %+v", empty)
	}
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	tm, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatal(err)
	}
	return tm
}

// reportBook returns a small posted book plus one excluded draft entry,
// with English-prefixed accounts so classification works with or without
// an explicit chart.
func reportBook() []book.Journal {
	j := func(y int, m time.Month, d int, status book.JournalStatus, lines ...book.JournalLine) book.Journal {
		return book.Journal{SchemaVersion: 1, Date: book.NewDate(y, m, d), Status: status, Lines: lines}
	}
	return []book.Journal{
		// Capital injection: bank +100000, equity +100000
		j(2026, 4, 1, book.StatusPosted,
			book.JournalLine{Account: "Assets:Bank", Debit: 100000},
			book.JournalLine{Account: "Equity:Capital", Credit: 100000}),
		// Loan drawdown: bank +50000, liability +50000
		j(2026, 4, 10, book.StatusPosted,
			book.JournalLine{Account: "Assets:Bank", Debit: 50000},
			book.JournalLine{Account: "Liabilities:Loan", Credit: 50000}),
		// Sale: bank +30000, income +30000
		j(2026, 5, 15, book.StatusPosted,
			book.JournalLine{Account: "Assets:Bank", Debit: 30000},
			book.JournalLine{Account: "Income:Sales", Credit: 30000}),
		// Rent: expense 20000, bank -20000
		j(2026, 6, 20, book.StatusPosted,
			book.JournalLine{Account: "Expenses:Rent", Debit: 20000},
			book.JournalLine{Account: "Assets:Bank", Credit: 20000}),
		// Working entry — must be excluded from every report.
		j(2026, 6, 25, book.StatusDraft,
			book.JournalLine{Account: "Expenses:Rent", Debit: 99999},
			book.JournalLine{Account: "Assets:Bank", Credit: 99999}),
	}
}

func TestNativeSign(t *testing.T) {
	cases := []struct {
		t    book.AccountType
		want int64
	}{
		{book.AccountAsset, 1},
		{book.AccountExpense, 1},
		{book.AccountLiability, -1},
		{book.AccountEquity, -1},
		{book.AccountIncome, -1},
		{book.AccountType(""), 1}, // unknown → debit-normal
	}
	for _, c := range cases {
		if got := NativeSign(c.t); got != c.want {
			t.Errorf("NativeSign(%q) = %d; want %d", c.t, got, c.want)
		}
	}
}

func TestProfitAndLoss_AllDates(t *testing.T) {
	pl := ProfitAndLoss(reportBook(), nil, time.Time{}, mustTime(t, "2026-12-31"))
	if pl.TotalIncome != 30000 {
		t.Errorf("TotalIncome = %d; want 30000", pl.TotalIncome)
	}
	if pl.TotalExpense != 20000 {
		t.Errorf("TotalExpense = %d; want 20000 (draft entry must be excluded)", pl.TotalExpense)
	}
	if pl.Net != 10000 {
		t.Errorf("Net = %d; want 10000", pl.Net)
	}
	if len(pl.Income) != 1 || pl.Income[0].Net != 30000 {
		t.Errorf("Income rows = %+v; want one row net 30000", pl.Income)
	}
}

func TestProfitAndLoss_DateBounded(t *testing.T) {
	// May only: just the sale; no expense in range.
	from := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC)
	pl := ProfitAndLoss(reportBook(), nil, from, to)
	if pl.TotalIncome != 30000 || pl.TotalExpense != 0 || pl.Net != 30000 {
		t.Errorf("bounded PL = income %d expense %d net %d; want 30000/0/30000",
			pl.TotalIncome, pl.TotalExpense, pl.Net)
	}
	if pl.From != "2026-05-01" || pl.To != "2026-05-31" {
		t.Errorf("period = %s..%s; want 2026-05-01..2026-05-31", pl.From, pl.To)
	}
}

func TestBalanceSheet_BalancesWithCurrentEarnings(t *testing.T) {
	asOf := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	bs := BalanceSheet(reportBook(), nil, asOf)
	// Bank: +100000 +50000 +30000 -20000 = 160000
	if bs.TotalAssets != 160000 {
		t.Errorf("TotalAssets = %d; want 160000", bs.TotalAssets)
	}
	if bs.TotalLiabilities != 50000 {
		t.Errorf("TotalLiabilities = %d; want 50000", bs.TotalLiabilities)
	}
	if bs.TotalEquity != 100000 {
		t.Errorf("TotalEquity = %d; want 100000", bs.TotalEquity)
	}
	// Income 30000 - expense 20000 = 10000.
	if bs.CurrentEarnings != 10000 {
		t.Errorf("CurrentEarnings = %d; want 10000", bs.CurrentEarnings)
	}
	if !bs.Balanced {
		t.Errorf("balance sheet should balance: assets %d vs liab+eq+earn %d",
			bs.TotalAssets, bs.TotalLiabilities+bs.TotalEquity+bs.CurrentEarnings)
	}
}

func TestBalanceSheet_AsOfCutoff(t *testing.T) {
	// As of Apr 30: capital + loan only (no income/expense yet).
	asOf := time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC)
	bs := BalanceSheet(reportBook(), nil, asOf)
	if bs.TotalAssets != 150000 {
		t.Errorf("TotalAssets@Apr30 = %d; want 150000", bs.TotalAssets)
	}
	if bs.CurrentEarnings != 0 {
		t.Errorf("CurrentEarnings@Apr30 = %d; want 0", bs.CurrentEarnings)
	}
	if !bs.Balanced {
		t.Errorf("as-of balance sheet should balance")
	}
}

func TestTrialBalanceReport_ClassifiedAndBalanced(t *testing.T) {
	asOf := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	st := TrialBalanceReport(reportBook(), nil, asOf)
	if !st.Balanced {
		t.Errorf("trial balance should be balanced: D=%d C=%d", st.TotalDebit, st.TotalCredit)
	}
	// Spot-check classification + native sign on a credit-normal account.
	for _, r := range st.Rows {
		if r.Account == "Income:Sales" {
			if r.Type != book.AccountIncome {
				t.Errorf("Income:Sales typed %q; want income", r.Type)
			}
			if r.Net != 30000 { // native (credit-normal) → positive
				t.Errorf("Income:Sales net = %d; want 30000", r.Net)
			}
		}
	}
}

// Chart-based classification must agree with prefix-based for these
// English-prefixed accounts (the chartless path is the fallback).
func TestReports_ChartMatchesPrefix(t *testing.T) {
	chart := []book.Account{
		{Path: "Assets:Bank", Type: book.AccountAsset},
		{Path: "Equity:Capital", Type: book.AccountEquity},
		{Path: "Liabilities:Loan", Type: book.AccountLiability},
		{Path: "Income:Sales", Type: book.AccountIncome},
		{Path: "Expenses:Rent", Type: book.AccountExpense},
	}
	asOf := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	withChart := BalanceSheet(reportBook(), chart, asOf)
	noChart := BalanceSheet(reportBook(), nil, asOf)
	if withChart.TotalAssets != noChart.TotalAssets || withChart.CurrentEarnings != noChart.CurrentEarnings {
		t.Errorf("chart vs prefix disagree: %+v vs %+v", withChart, noChart)
	}
}
