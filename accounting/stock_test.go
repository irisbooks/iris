package accounting

import (
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
)

// oneYearBook is the shape `iris yearend` produces: a book covering
// FY2026 whose first entry carries the prior year's closing position.
//
//	2026-01-01: opening entry (tagged): bank 1500 / equity 1500
//	2026-02-01: rent 300 from bank
//	2026-03-01: sale 800 into bank
//
// Closing position: bank 2000, equity 1500, current earnings 500.
func oneYearBook() []book.Journal {
	j := func(y int, m time.Month, d int, tags []string, lines ...book.JournalLine) book.Journal {
		return book.Journal{SchemaVersion: 1, Date: book.NewDate(y, m, d), Status: book.StatusPosted, Tags: tags, Lines: lines}
	}
	return []book.Journal{
		j(2026, 1, 1, []string{book.TagOpeningBalance},
			book.JournalLine{Account: "Assets:Bank", Debit: 1500},
			book.JournalLine{Account: "Equity:Capital", Credit: 1500}),
		j(2026, 2, 1, nil,
			book.JournalLine{Account: "Expenses:Rent", Debit: 300},
			book.JournalLine{Account: "Assets:Bank", Credit: 300}),
		j(2026, 3, 1, nil,
			book.JournalLine{Account: "Assets:Bank", Debit: 800},
			book.JournalLine{Account: "Income:Sales", Credit: 800}),
	}
}

// withFutureEntry appends a posted entry dated far past any real "now".
func withFutureEntry(js []book.Journal) []book.Journal {
	return append(js, book.Journal{
		SchemaVersion: 1, Date: book.NewDate(3000, 1, 1), Status: book.StatusPosted,
		Lines: []book.JournalLine{
			{Account: "Assets:Bank", Debit: 999},
			{Account: "Income:Sales", Credit: 999},
		},
	})
}

func balanceFor(t *testing.T, rows []Balance, account string) Balance {
	t.Helper()
	for _, b := range rows {
		if b.Account == account {
			return b
		}
	}
	t.Fatalf("no balance row for %q in %+v", account, rows)
	return Balance{}
}

func TestTrialBalance_OpeningPlusMovements(t *testing.T) {
	tb := TrialBalance(oneYearBook(), mustTime(t, "2026-12-31"))
	want := map[string]int64{
		"Assets:Bank":    2000, // 1500 opening − 300 rent + 800 sale
		"Equity:Capital": -1500,
		"Expenses:Rent":  300,
		"Income:Sales":   -800,
	}
	if len(tb) != len(want) {
		t.Fatalf("rows = %+v; want %d accounts", tb, len(want))
	}
	for acct, w := range want {
		if got := balanceFor(t, tb, acct).Signed(); got != w {
			t.Errorf("%s = %d; want %d", acct, got, w)
		}
	}

	// A mid-year cutoff leaves later movements out.
	feb := TrialBalance(oneYearBook(), mustTime(t, "2026-02-28"))
	if got := balanceFor(t, feb, "Assets:Bank").Signed(); got != 1200 {
		t.Errorf("bank as of 2026-02-28 = %d; want 1200", got)
	}
}

func TestBalanceSheet_CurrentEarningsIsTheYear(t *testing.T) {
	bs := BalanceSheet(oneYearBook(), nil, mustTime(t, "2026-12-31"))
	if bs.TotalAssets != 2000 {
		t.Errorf("assets = %d; want 2000", bs.TotalAssets)
	}
	if bs.TotalEquity != 1500 {
		t.Errorf("equity = %d; want 1500 (opening, incl. prior earnings)", bs.TotalEquity)
	}
	if bs.CurrentEarnings != 500 {
		t.Errorf("current earnings = %d; want 500 (sale 800 − rent 300)", bs.CurrentEarnings)
	}
	if !bs.Balanced {
		t.Errorf("balance sheet not balanced: %+v", bs)
	}
}

func TestAccountLedger_OpeningEntryIsFirstRow(t *testing.T) {
	led := AccountLedger(oneYearBook(), "Assets:Bank", time.Time{}, mustTime(t, "2026-12-31"))
	if len(led.Entries) != 3 {
		t.Fatalf("entries = %d; want 3 (opening row, rent, sale)", len(led.Entries))
	}
	if led.Entries[0].Debit != 1500 || led.Entries[0].Balance != 1500 {
		t.Errorf("first row = %+v; want the opening entry (debit 1500)", led.Entries[0])
	}
	if led.ClosingBalance != 2000 {
		t.Errorf("closing balance = %d; want 2000", led.ClosingBalance)
	}
}

func TestAccountBalance_ZeroFromIsAsOfBalance(t *testing.T) {
	b := AccountBalance(oneYearBook(), "Assets:Bank", time.Time{}, mustTime(t, "2026-12-31"))
	if b.Signed() != 2000 {
		t.Errorf("bank as-of balance = %d; want 2000", b.Signed())
	}
	// An explicit from is respected — callers windowing flows stay exact.
	feb := AccountBalance(oneYearBook(), "Assets:Bank", mustTime(t, "2026-02-01"), mustTime(t, "2026-02-28"))
	if feb.Signed() != -300 {
		t.Errorf("feb movement = %d; want -300", feb.Signed())
	}
}

// A statement ends on the day it is asked for: an entry dated after it stays
// out. Without a day no builder answers, for today or for all time.
func TestStatementsNeedTheirLastDay(t *testing.T) {
	js := withFutureEntry(oneYearBook())
	end := mustTime(t, "2026-12-31")

	if got := balanceFor(t, TrialBalance(js, end), "Assets:Bank").Signed(); got != 2000 {
		t.Errorf("trial balance bank = %d; want 2000 (future entry excluded)", got)
	}
	bs := BalanceSheet(js, nil, end)
	if bs.TotalAssets != 2000 || bs.CurrentEarnings != 500 {
		t.Errorf("balance sheet assets=%d earnings=%d; want 2000/500", bs.TotalAssets, bs.CurrentEarnings)
	}
	if led := AccountLedger(js, "Assets:Bank", time.Time{}, end); len(led.Entries) != 3 || led.ClosingBalance != 2000 {
		t.Errorf("bank ledger = %d entries, balance %d; want 3, 2000", len(led.Entries), led.ClosingBalance)
	}
	if b := AccountBalance(js, "Assets:Bank", time.Time{}, end); b.Signed() != 2000 {
		t.Errorf("account balance = %d; want 2000", b.Signed())
	}

	var none time.Time
	for name, build := range map[string]func(){
		"TrialBalance":       func() { TrialBalance(js, none) },
		"TrialBalanceReport": func() { TrialBalanceReport(js, nil, none) },
		"BalanceSheet":       func() { BalanceSheet(js, nil, none) },
		"AccountBalance":     func() { AccountBalance(js, "Assets:Bank", none, none) },
		"AccountLedger":      func() { AccountLedger(js, "Assets:Bank", none, none) },
		"ProfitAndLoss":      func() { ProfitAndLoss(js, nil, none, none) },
		"PeriodTrialBalance": func() { PeriodTrialBalance(js, nil, none, none) },
		"CashFlow":           func() { CashFlow(js, nil, none, none) },
		"MonthlyTrend":       func() { MonthlyTrend(js, nil, none, none) },
		"SumBy":              func() { SumBy(js, []string{"account"}, none, none) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s answered without its last day", name)
				}
			}()
			build()
		}()
	}
}
