package main

import (
	"testing"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
)

func windowJournal(y int, m time.Month, d int, status book.JournalStatus, lines ...book.JournalLine) book.Journal {
	return book.Journal{SchemaVersion: 1, Date: book.NewDate(y, m, d), Status: status, Lines: lines}
}

func day(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func ymd(t time.Time) string { return t.Format("2006-01-02") }

// A book is one fiscal year: the default window is that year up to
// today, or the whole year once it has ended — whatever its entries are
// dated.
func TestDefaultWindow_IsTheBooksYear(t *testing.T) {
	cases := []struct {
		name             string
		fiscalYear       int
		startMonth       int
		today            string
		wantFrom, wantTo string
	}{
		{"last year's book, filed in February", 2026, 1, "2027-02-15", "2026-01-01", "2026-12-31"},
		{"this year's book", 2027, 1, "2027-02-15", "2027-01-01", "2027-02-15"},
		{"april start, mid-year", 2026, 4, "2026-09-26", "2026-04-01", "2026-09-26"},
		{"no fiscal_year: the year holding today", 0, 1, "2027-02-15", "2027-01-01", "2027-02-15"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := defaultWindow(tc.fiscalYear, tc.startMonth, day(tc.today))
			if ymd(w.From) != tc.wantFrom || ymd(w.To) != tc.wantTo {
				t.Errorf("window = %s..%s, want %s..%s", ymd(w.From), ymd(w.To), tc.wantFrom, tc.wantTo)
			}
		})
	}
}

// The status-page defect: at their defaults the trial balance stopped at
// today while sum ran unbounded, so a depreciation posted ahead of its
// date showed in one and not the other. Both now read the same window.
func TestDefaultWindow_StockAndFlowAgree(t *testing.T) {
	journals := []book.Journal{
		windowJournal(2026, 5, 10, book.StatusPosted,
			book.JournalLine{Account: "資産:普通預金", Debit: 30000},
			book.JournalLine{Account: "収益:売上高", Credit: 30000}),
		// Annual depreciation, posted in September but dated the year end.
		windowJournal(2026, 12, 31, book.StatusPosted,
			book.JournalLine{Account: "費用:減価償却費", Debit: 12000},
			book.JournalLine{Account: "資産:減価償却累計額", Credit: 12000}),
	}
	w := defaultWindow(2026, 1, day("2026-09-26"))

	from, to := w.Range(time.Time{}, time.Time{})
	pl := accounting.ProfitAndLoss(journals, nil, from, to)
	sum := accounting.SumBy(journals, []string{"account"}, from, to)
	tb := accounting.TrialBalanceReport(journals, nil, w.AsOf(time.Time{}))

	if pl.TotalExpense != 0 || pl.Net != 30000 {
		t.Errorf("P&L at defaults: expense %d net %d, want 0 and 30000 (depreciation dated ahead)", pl.TotalExpense, pl.Net)
	}
	for _, r := range tb.Rows {
		if r.Account == "費用:減価償却費" {
			t.Errorf("trial balance at defaults includes the depreciation dated ahead")
		}
	}
	for _, b := range sum.Rows {
		if len(b.Keys) > 0 && b.Keys[0] == "費用:減価償却費" {
			t.Errorf("sum at defaults includes the depreciation dated ahead")
		}
	}
	if pl.To != tb.AsOf || pl.To != "2026-09-26" {
		t.Errorf("P&L ends %s, trial balance as of %s; want both 2026-09-26", pl.To, tb.AsOf)
	}
}
