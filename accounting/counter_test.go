package accounting

import (
	"fmt"
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
)

func describe(cp Counterpart) string {
	label := string(cp.Counter.Kind)
	if cp.Counter.Account != "" {
		label = cp.Counter.Account
	}
	return fmt.Sprintf("%s opp=%v same=%v", label, cp.Opposite, cp.SameSide)
}

// One opposite account names it, two or more are 諸口, lines of one account
// merge, the opening-balances entry is 前期繰越. The lines behind the label
// come only when they say more than it: not the one line the label names.
func TestCounterparts_PaperRule(t *testing.T) {
	sale := []book.JournalLine{
		{Account: "資産:現金", Debit: 1100},
		{Account: "収益:売上", Credit: 1000},
		{Account: "負債:仮受消費税", Credit: 100},
	}
	supplies := []book.JournalLine{
		{Account: "費用:消耗品費", Debit: 1000, Memo: "10%"},
		{Account: "費用:消耗品費", Debit: 500, Memo: "8%"},
		{Account: "資産:現金", Credit: 1500},
	}
	opening := []book.JournalLine{
		{Account: "資産:現金", Debit: 500},
		{Account: "資産:普通預金", Debit: 1500},
		{Account: "資本:元入金", Credit: 2000},
	}
	cases := []struct {
		name    string
		lines   []book.JournalLine
		i       int
		opening bool
		want    string
	}{
		{"cash row of a taxed sale is 諸口", sale, 0, false, "various opp=[{収益:売上 1000 } {負債:仮受消費税 100 }] same=[]"},
		{"sales row names cash, with the tax beside it", sale, 1, false, "資産:現金 opp=[] same=[{負債:仮受消費税 100 }]"},
		{"tax row names cash, with the sale beside it", sale, 2, false, "資産:現金 opp=[] same=[{収益:売上 1000 }]"},
		{"two lines of one account merge into it", supplies, 2, false, "費用:消耗品費 opp=[{費用:消耗品費 1000 10%} {費用:消耗品費 500 8%}] same=[]"},
		{"opening-balances entry is 前期繰越", opening, 0, true, "opening opp=[{資本:元入金 2000 }] same=[{資産:普通預金 1500 }]"},
		{"no other side", []book.JournalLine{{Account: "資産:現金", Debit: 1}}, 0, false, "none opp=[] same=[]"},
		{"a two-line entry names its other line and nothing more", sale[:2], 1, false, "資産:現金 opp=[] same=[]"},
	}
	for _, c := range cases {
		if got := describe(Counterparts(c.lines, c.i, c.opening)); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

func TestSided_PaperBalance(t *testing.T) {
	for _, c := range []struct {
		net  int64
		bal  int64
		side book.Side
	}{{1200, 1200, book.SideDebit}, {-300, 300, book.SideCredit}, {0, 0, ""}} {
		if bal, side := Sided(c.net); bal != c.bal || side != c.side {
			t.Errorf("Sided(%d) = %d %q, want %d %q", c.net, bal, side, c.bal, c.side)
		}
	}
}

// A 売上 ledger used to run negative; 残高式 shows it positive on the
// credit side. 月計 / 累計 leave the opening-balances entry out.
func TestAccountLedger_PaperBalanceAndMonths(t *testing.T) {
	d := func(m, day int) book.Date {
		return book.Date{Time: time.Date(2026, time.Month(m), day, 0, 0, 0, 0, time.UTC)}
	}
	journals := []book.Journal{
		{Date: d(1, 1), FilePath: "journals/2026-01/open.md", Status: book.StatusPosted, Tags: []string{book.TagOpeningBalance},
			Lines: []book.JournalLine{{Account: "資産:現金", Debit: 500}, {Account: "資本:元入金", Credit: 500}}},
		{Date: d(1, 10), FilePath: "journals/2026-01/a.md", Status: book.StatusPosted,
			Lines: []book.JournalLine{{Account: "資産:現金", Debit: 1000}, {Account: "収益:売上", Credit: 1000}}},
		{Date: d(3, 5), FilePath: "journals/2026-03/b.md", Status: book.StatusPosted,
			Lines: []book.JournalLine{{Account: "資産:現金", Debit: 400}, {Account: "収益:売上", Credit: 400}}},
	}
	sales := AccountLedger(journals, "収益:売上", time.Time{}, d(12, 31).Time)
	if last := sales.Entries[1]; last.Balance != 1400 || last.BalanceSide != book.SideCredit || last.Counter.Account != "資産:現金" {
		t.Fatalf("sales row = %+v", last)
	}
	if sales.ClosingBalance != 1400 || sales.ClosingBalanceSide != book.SideCredit {
		t.Fatalf("closing = %d %q", sales.ClosingBalance, sales.ClosingBalanceSide)
	}
	cash := AccountLedger(journals, "資産:現金", time.Time{}, d(12, 31).Time)
	if cash.Entries[0].Counter.Kind != CounterOpening {
		t.Fatalf("opening row counter = %+v", cash.Entries[0].Counter)
	}
	got := fmt.Sprint(cash.Months)
	want := "[{2026-01 1000 0 1000 0 1500 debit} {2026-03 400 0 1400 0 1900 debit}]"
	if got != want {
		t.Fatalf("months = %s, want %s", got, want)
	}
	// A ledger from a later date carries the balance in, and its 累計 still
	// runs from the year's start: January's 1,000 but not the opening 500.
	period := AccountLedger(journals, "資産:現金", d(2, 1).Time, d(12, 31).Time)
	if period.OpeningBalance != 1500 || len(period.Entries) != 1 || period.Entries[0].Balance != 1900 || period.ClosingBalance != 1900 {
		t.Fatalf("period = %+v", period)
	}
	if got, want := fmt.Sprint(period.Months), "[{2026-03 400 0 1400 0 1900 debit}]"; got != want {
		t.Fatalf("period months = %s, want %s", got, want)
	}
}

// A parent's ledger rolls up the accounts beneath it, says which one each
// row hit, and a transfer between two of them shows both rows, each with
// the other as its 相手勘定.
func TestAccountLedger_ParentRollsUpSubAccounts(t *testing.T) {
	d := func(m, day int) book.Date {
		return book.Date{Time: time.Date(2026, time.Month(m), day, 0, 0, 0, 0, time.UTC)}
	}
	journals := []book.Journal{
		{Date: d(1, 5), FilePath: "journals/2026-01/a.md", Status: book.StatusPosted,
			Lines: []book.JournalLine{{Account: "資産:普通預金:銀行A", Debit: 1000}, {Account: "収益:売上", Credit: 1000}}},
		{Date: d(2, 1), FilePath: "journals/2026-02/b.md", Status: book.StatusPosted,
			Lines: []book.JournalLine{{Account: "資産:普通預金:銀行B", Debit: 300}, {Account: "資産:普通預金:銀行A", Credit: 300}}},
		{Date: d(2, 9), FilePath: "journals/2026-02/c.md", Status: book.StatusPosted,
			Lines: []book.JournalLine{{Account: "資産:普通預金2", Debit: 7}, {Account: "収益:売上", Credit: 7}}},
	}
	l := AccountLedger(journals, "資産:普通預金", time.Time{}, d(12, 31).Time)
	var got []string
	for _, e := range l.Entries {
		got = append(got, fmt.Sprintf("%s %s→%s %d", e.Date, e.Account, e.Counter.Account, e.Balance))
	}
	want := []string{
		"2026-01-05 資産:普通預金:銀行A→収益:売上 1000",
		"2026-02-01 資産:普通預金:銀行B→資産:普通預金:銀行A 1300",
		"2026-02-01 資産:普通預金:銀行A→資産:普通預金:銀行B 1000",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("parent ledger:\n got %q\nwant %q", got, want)
	}
	// From a date: earlier postings are carried in, not listed.
	from := AccountLedger(journals, "資産:普通預金", d(2, 1).Time, d(12, 31).Time)
	if from.From != "2026-02-01" || from.OpeningBalance != 1000 || from.OpeningBalanceSide != book.SideDebit || len(from.Entries) != 2 || from.ClosingBalance != 1000 {
		t.Fatalf("ledger from 2026-02-01 = %+v", from)
	}
}

// A period trial balance (月次試算表): the opening-balances entry is
// carried in whatever its date, the period's movement is separate, and
// every pair of totals ties.
func TestPeriodTrialBalance_CarriesInTheOpeningEntry(t *testing.T) {
	d := func(m, day int) book.Date {
		return book.Date{Time: time.Date(2026, time.Month(m), day, 0, 0, 0, 0, time.UTC)}
	}
	journals := []book.Journal{
		{Date: d(3, 1), FilePath: "journals/2026-03/open.md", Status: book.StatusPosted, Tags: []string{book.TagOpeningBalance},
			Lines: []book.JournalLine{{Account: "資産:現金", Debit: 500}, {Account: "資本:元入金", Credit: 500}}},
		{Date: d(3, 10), FilePath: "journals/2026-03/sale.md", Status: book.StatusPosted,
			Lines: []book.JournalLine{{Account: "資産:現金", Debit: 1000}, {Account: "収益:売上", Credit: 1000}}},
		{Date: d(4, 2), FilePath: "journals/2026-04/rent.md", Status: book.StatusPosted,
			Lines: []book.JournalLine{{Account: "費用:地代家賃", Debit: 300}, {Account: "資産:現金", Credit: 300}}},
		{Date: d(5, 1), FilePath: "journals/2026-05/later.md", Status: book.StatusPosted,
			Lines: []book.JournalLine{{Account: "費用:地代家賃", Debit: 300}, {Account: "資産:現金", Credit: 300}}},
	}
	chart := chartOf("資産:現金", "資本:元入金", "収益:売上", "費用:地代家賃")
	// March: the opening entry (dated in March) is carried in, not movement.
	march := PeriodTrialBalance(journals, chart, d(3, 1).Time, d(3, 31).Time)
	got := fmt.Sprint(march.Rows)
	want := "[{資産:現金   asset 500 1000 0 1500} {資本:元入金   equity 500 0 0 500} {収益:売上   income 0 0 1000 1000}]"
	if got != want {
		t.Fatalf("march rows = %s\nwant %s", got, want)
	}
	if !march.Balanced || march.TotalOpeningDebit != 500 || march.TotalDebit != 1000 || march.TotalClosingDebit != 1500 {
		t.Fatalf("march totals = %+v", march)
	}
	// April: March carried in; May left out.
	april := PeriodTrialBalance(journals, chart, d(4, 1).Time, d(4, 30).Time)
	got = fmt.Sprint(april.Rows)
	want = "[{資産:現金   asset 1500 0 300 1200} {資本:元入金   equity 500 0 0 500} {収益:売上   income 1000 0 0 1000} {費用:地代家賃   expense 0 300 0 300}]"
	if got != want || !april.Balanced {
		t.Fatalf("april rows = %s\nwant %s", got, want)
	}
}
