package accounting

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/money"
)

// hugeBook is two balanced entries, each within an int64, whose sums wrap.
func hugeBook() []book.Journal {
	const huge = math.MaxInt64/2 + 1
	entry := func(path string, day int) book.Journal {
		return book.Journal{SchemaVersion: 1, FilePath: path, Date: book.NewDate(2026, time.April, day), Status: book.StatusPosted, Lines: []book.JournalLine{
			{Account: "Assets:Bank", Debit: huge},
			{Account: "Income:Sales", Credit: huge},
		}}
	}
	return []book.Journal{entry("one.md", 1), entry("two.md", 2)}
}

func TestCheckTotals(t *testing.T) {
	if err := CheckTotals(reportBook()); err != nil {
		t.Errorf("an ordinary book: %v", err)
	}
	err := CheckTotals(hugeBook())
	var tooLarge *TotalsError
	if !errors.As(err, &tooLarge) || !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("CheckTotals = %v; want a TotalsError", err)
	}

	// The limit is the sum of the sizes, whatever the signs.
	line := func(debit, credit int64) book.Journal {
		return book.Journal{Lines: []book.JournalLine{{Debit: debit, Credit: credit}}}
	}
	for name, c := range map[string]struct {
		journals []book.Journal
		ok       bool
	}{
		"exactly the limit":  {[]book.Journal{line(math.MaxInt64-1, 0), line(0, 1)}, true},
		"one past the limit": {[]book.Journal{line(math.MaxInt64, 0), line(0, 1)}, false},
		"negative amounts":   {[]book.Journal{line(math.MaxInt64, 0), line(-1, 0)}, false},
		"the smallest int64": {[]book.Journal{line(math.MinInt64, 0)}, false},
	} {
		if err := CheckTotals(c.journals); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A statement built without asking CheckTotals says its figures are wrong,
// and one that has a balance check never passes it.
func TestStatementsSayWhenTheyOverflow(t *testing.T) {
	from, to := mustTime(t, "2026-04-01"), mustTime(t, "2026-12-31")
	overflow := func(name string, diagnostics []Diagnostic) {
		t.Helper()
		for _, d := range diagnostics {
			if d.Code == DiagAmountOverflow && strings.Contains(d.Message, "one.md") {
				return
			}
		}
		t.Errorf("%s: no %s naming the entry in %+v", name, DiagAmountOverflow, diagnostics)
	}
	tb := TrialBalanceReport(hugeBook(), nil, to)
	overflow("tb", tb.Diagnostics)
	bs := BalanceSheet(hugeBook(), nil, to)
	overflow("bs", bs.Diagnostics)
	if tb.Balanced || bs.Balanced {
		t.Errorf("balanced: tb %v, bs %v", tb.Balanced, bs.Balanced)
	}
	overflow("pl", ProfitAndLoss(hugeBook(), nil, from, to).Diagnostics)

	period := PeriodTrialBalance(hugeBook(), nil, from, to)
	overflow("period tb", period.Diagnostics)
	trend := MonthlyTrend(hugeBook(), nil, from, to)
	overflow("trend", trend.Diagnostics)
	if period.Balanced || trend.Balanced {
		t.Errorf("balanced: period tb %v, trend %v", period.Balanced, trend.Balanced)
	}

	chart := []book.Account{{Path: "Assets:Bank", Type: book.AccountAsset, Cash: true}, {Path: "Income:Sales", Type: book.AccountIncome}}
	flow := CashFlow(hugeBook(), chart, from, to)
	overflow("cash flow", flow.Diagnostics)
	if flow.Balanced == nil || *flow.Balanced {
		t.Errorf("cash flow balanced: %v", flow.Balanced)
	}

	// The amounts a server groups itself are checked too.
	const huge = math.MaxInt64/2 + 1
	grouped := PeriodTrialBalanceFromAmounts([]PeriodAmounts{{Account: "Assets:Bank", Debit: huge}, {Account: "Income:Sales", Credit: huge}}, nil, from, to)
	nets := TrendFromNets([]MonthlyNet{{"Assets:Bank", "2026-04", huge}, {"Income:Sales", "2026-04", -huge}}, nil, from, to)
	if grouped.Balanced || len(grouped.Diagnostics) != 1 || nets.Balanced || len(nets.Diagnostics) != 1 {
		t.Errorf("grouped amounts: period tb %v %+v, trend %v %+v", grouped.Balanced, grouped.Diagnostics, nets.Balanced, nets.Diagnostics)
	}

	sum := SumBy(hugeBook(), []string{"account"}, from, to)
	overflow("sum", sum.Diagnostics)
	if sum.TotalDebit < 0 || sum.TotalCredit < 0 {
		t.Errorf("sum wrapped: %+v", sum)
	}
	if ok := SumBy(reportBook(), []string{"account"}, from, to); ok.Diagnostics != nil {
		t.Errorf("an ordinary sum has %+v", ok.Diagnostics)
	}
}
