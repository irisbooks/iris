package accounting

import (
	"fmt"
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
)

// The 月次推移表: P/L rows show each month's movement and their total;
// balance-sheet rows show each month-end balance, the opening entry
// included; net income per month ties to the P/L rows.
func TestMonthlyTrend(t *testing.T) {
	d := func(m, day int) book.Date {
		return book.Date{Time: time.Date(2026, time.Month(m), day, 0, 0, 0, 0, time.UTC)}
	}
	journals := []book.Journal{
		{Date: d(1, 1), FilePath: "j/open.md", Status: book.StatusPosted, Tags: []string{book.TagOpeningBalance},
			Lines: []book.JournalLine{{Account: "資産:現金", Debit: 500}, {Account: "資本:元入金", Credit: 500}}},
		{Date: d(1, 10), FilePath: "j/a.md", Status: book.StatusPosted,
			Lines: []book.JournalLine{{Account: "資産:現金", Debit: 1000}, {Account: "収益:売上", Credit: 1000}}},
		{Date: d(3, 5), FilePath: "j/b.md", Status: book.StatusPosted,
			Lines: []book.JournalLine{{Account: "費用:地代家賃", Debit: 300}, {Account: "資産:現金", Credit: 300}}},
		{Date: d(4, 2), FilePath: "j/c.md", Status: book.StatusPosted,
			Lines: []book.JournalLine{{Account: "費用:地代家賃", Debit: 300}, {Account: "資産:現金", Credit: 300}}},
	}
	chart := chartOf("資産:現金", "資本:元入金", "収益:売上", "費用:地代家賃")
	st := MonthlyTrend(journals, chart, d(2, 1).Time, d(3, 31).Time)
	got := fmt.Sprintf("%v income=%v expenses=%v %v net=%v assets=%v %v equity=%v %v earnings=%v balanced=%v",
		st.Months, st.Income, st.Expenses, st.TotalExpenses, st.NetIncome, st.Assets, st.TotalAssets, st.Equity, st.TotalEquity, st.CurrentEarnings, st.Balanced)
	want := "[2026-02 2026-03] income=[] expenses=[{費用:地代家賃   expense [0 300] 300}] {[0 300] 300} net={[0 -300] -300} " +
		"assets=[{資産:現金   asset [1500 1200] 1200}] {[1500 1200] 1200} equity=[{資本:元入金   equity [500 500] 500}] {[500 500] 500} " +
		"earnings={[1000 700] 700} balanced=true"
	if got != want {
		t.Fatalf("\n got %s\nwant %s", got, want)
	}
	// Each month-end column is that day's balance sheet.
	for i, month := range st.Months {
		end := time.Date(2026, time.Month(i+3), 0, 0, 0, 0, 0, time.UTC)
		bs := BalanceSheet(journals, chart, end)
		if end.Format("2006-01") != month || st.TotalAssets.Values[i] != bs.TotalAssets || st.TotalEquity.Values[i] != bs.TotalEquity || st.CurrentEarnings.Values[i] != bs.CurrentEarnings {
			t.Errorf("%s: trend %d/%d/%d, balance sheet %+v", month, st.TotalAssets.Values[i], st.TotalEquity.Values[i], st.CurrentEarnings.Values[i], bs)
		}
	}
}

// A span ending in December 9999 stops there (formatted months once compared
// as strings ran on to year 99990), and a span past MaxTrendMonths is cut
// to its first MaxTrendMonths months; CheckTrendSpan refuses both up front.
func TestTrendFromNetsSpanCap(t *testing.T) {
	from := time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
	st := TrendFromNets([]MonthlyNet{{Account: "資産:現金", Month: "9999-03", Net: 5}}, chartOf("資産:現金"), from, to)
	if len(st.Months) != 12 || st.Months[11] != "9999-12" || st.TotalAssets.Values[11] != 5 {
		t.Fatalf("months %d (%v), assets %v", len(st.Months), st.Months[len(st.Months)-1], st.TotalAssets.Values)
	}
	if err := CheckTrendSpan(from, to); err != nil {
		t.Fatalf("one year refused: %v", err)
	}

	from = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	to = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
	st = TrendFromNets(nil, nil, from, to)
	if len(st.Months) != MaxTrendMonths || st.Months[MaxTrendMonths-1] != "2009-12" || st.To != "2009-12-31" {
		t.Fatalf("months %d, last %s, to %s", len(st.Months), st.Months[len(st.Months)-1], st.To)
	}
	if err := CheckTrendSpan(from, to); err == nil {
		t.Fatal("8000-year span accepted")
	}
	if err := CheckTrendSpan(from, time.Date(2009, 12, 31, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("%d months refused: %v", MaxTrendMonths, err)
	}
	if err := CheckTrendSpan(from, time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatalf("%d months accepted", MaxTrendMonths+1)
	}
}
