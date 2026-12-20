package accounting

import (
	"testing"

	"github.com/irisbooks/iris/book"
)

func TestContraNets(t *testing.T) {
	chart := []book.Account{
		{Path: "資産:普通預金", Type: book.AccountAsset},
		{Path: "資産:工具器具備品", Type: book.AccountAsset},
		{Path: "資産:工具器具備品減価償却累計額", Type: book.AccountAsset, Contra: "資産:工具器具備品"},
		{Path: "資産:有形固定資産:建物", Type: book.AccountAsset},
		{Path: "資産:有形固定資産:車両運搬具", Type: book.AccountAsset},
		{Path: "資産:有形固定資産:当座借越", Type: book.AccountLiability},
		{Path: "資産:減価償却累計額", Type: book.AccountAsset, Contra: "資産:有形固定資産"},
		{Path: "資本:元入金", Type: book.AccountEquity},
		{Path: "収益:売上", Type: book.AccountIncome},
		{Path: "収益:売上値引", Type: book.AccountIncome, Contra: "収益:売上"},
		{Path: "費用:減価償却費", Type: book.AccountExpense},
	}
	line := func(account string, debit, credit int64) book.JournalLine {
		return book.JournalLine{Account: account, Debit: debit, Credit: credit}
	}
	j := func(day int, lines ...book.JournalLine) book.Journal {
		return book.Journal{SchemaVersion: 1, Date: book.NewDate(2026, 1, day), Status: book.StatusPosted, Lines: lines}
	}
	journals := []book.Journal{
		j(1, line("資産:普通預金", 3000000, 0), line("資本:元入金", 0, 3000000)),
		j(2, line("資産:工具器具備品", 480000, 0), line("資産:有形固定資産:建物", 1000000, 0), line("資産:有形固定資産:車両運搬具", 500000, 0), line("資産:普通預金", 0, 1980000)),
		j(3, line("資産:普通預金", 900000, 0), line("収益:売上値引", 20000, 0), line("収益:売上", 0, 920000)),
		j(4, line("費用:減価償却費", 468000, 0), line("資産:工具器具備品減価償却累計額", 0, 168000), line("資産:減価償却累計額", 0, 300000)),
		// A liability filed under the group's path is not part of its gross.
		j(5, line("資産:普通預金", 70000, 0), line("資産:有形固定資産:当座借越", 0, 70000)),
	}

	bs := BalanceSheet(journals, chart, book.NewDate(2026, 1, 31).Time)
	want := []ContraNet{
		// 個別控除: an account less its own accumulated depreciation.
		{Account: "資産:工具器具備品", Gross: 480000, Deduction: 168000, Net: 312000},
		// 一括控除: the group's accounts less the deduction named on the group.
		{Account: "資産:有形固定資産", Gross: 1500000, Deduction: 300000, Net: 1200000},
	}
	if len(bs.ContraNets) != len(want) {
		t.Fatalf("balance sheet contraNets = %+v, want %+v", bs.ContraNets, want)
	}
	for i := range want {
		if got := bs.ContraNets[i]; got.Account != want[i].Account || got.Gross != want[i].Gross || got.Deduction != want[i].Deduction || got.Net != want[i].Net || got.Prior != nil {
			t.Errorf("balance sheet contraNets[%d] = %+v, want %+v", i, got, want[i])
		}
	}

	pl := ProfitAndLoss(journals, chart, book.NewDate(2026, 1, 1).Time, book.NewDate(2026, 1, 31).Time)
	if len(pl.ContraNets) != 1 || pl.ContraNets[0] != (ContraNet{Account: "収益:売上", Gross: 920000, Deduction: 20000, Net: 900000}) {
		t.Errorf("P/L contraNets = %+v, want net sales 900000", pl.ContraNets)
	}

	// Compared with last year, the rows carry Prior and so does the net.
	equipment, depreciation, zero := int64(480000), int64(-72000), int64(0)
	rows := []Balance{
		{Account: "資産:工具器具備品", Type: book.AccountAsset, Net: 480000, Prior: &equipment},
		{Account: "資産:工具器具備品減価償却累計額", Type: book.AccountAsset, Contra: "資産:工具器具備品", Net: -168000, Prior: &depreciation},
		{Account: "資産:普通預金", Type: book.AccountAsset, Net: 100, Prior: &zero},
	}
	got := ContraNets(chart, rows)
	if len(got) != 1 || got[0].Net != 312000 || got[0].Prior == nil || *got[0].Prior != 408000 {
		t.Errorf("compared contraNets = %+v, want net 312000 prior 408000", got)
	}

	if none := ContraNets(chart, []Balance{{Account: "資産:普通預金", Type: book.AccountAsset, Net: 100}}); none != nil {
		t.Errorf("no contra rows: %+v, want nil", none)
	}
}
