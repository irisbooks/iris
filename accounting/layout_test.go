package accounting

import (
	"testing"

	"github.com/irisbooks/iris/book"
)

func layoutJournal(date book.Date, lines ...book.JournalLine) book.Journal {
	return book.Journal{SchemaVersion: 1, Date: date, Status: book.StatusPosted, Lines: lines}
}

// The universal layout's lines: sections hold their accounts, subtotals
// are the profit above them, an account without a section waits in an
// unclassified line before the last subtotal, and sections inherit from a
// contra target or a listed parent.
func TestStatementLines(t *testing.T) {
	chart := []book.Account{
		{Path: "資産:普通預金", Type: book.AccountAsset, Section: book.SectionCurrent, Cash: true},
		{Path: "資産:建物", Type: book.AccountAsset, Section: book.SectionNonCurrent},
		{Path: "資産:建物減価償却累計額", Type: book.AccountAsset, Contra: "資産:建物"},
		{Path: "負債:借入金", Type: book.AccountLiability, Section: book.SectionNonCurrent},
		{Path: "資本:元入金", Type: book.AccountEquity},
		{Path: "収益:売上", Type: book.AccountIncome, Section: book.SectionSales},
		{Path: "費用:仕入高", Type: book.AccountExpense, Section: book.SectionCostOfSales},
		{Path: "費用:地代家賃", Type: book.AccountExpense, Section: book.SectionOperating},
		{Path: "費用:利子割引料", Type: book.AccountExpense, Section: book.SectionNonOperating},
		{Path: "費用:雑費", Type: book.AccountExpense},
	}
	d := book.NewDate(2026, 3, 1)
	journals := []book.Journal{
		layoutJournal(d, book.JournalLine{Account: "資産:普通預金:銀行A", Debit: 1000}, book.JournalLine{Account: "負債:借入金", Credit: 1000}),
		layoutJournal(d, book.JournalLine{Account: "資産:建物", Debit: 800}, book.JournalLine{Account: "資産:普通預金:銀行A", Credit: 800}),
		layoutJournal(d, book.JournalLine{Account: "資産:普通預金:銀行A", Debit: 500}, book.JournalLine{Account: "収益:売上", Credit: 500}),
		layoutJournal(d, book.JournalLine{Account: "費用:仕入高", Debit: 200}, book.JournalLine{Account: "資産:普通預金:銀行A", Credit: 200}),
		layoutJournal(d, book.JournalLine{Account: "費用:地代家賃", Debit: 100}, book.JournalLine{Account: "資産:普通預金:銀行A", Credit: 100}),
		layoutJournal(d, book.JournalLine{Account: "費用:利子割引料", Debit: 10}, book.JournalLine{Account: "資産:普通預金:銀行A", Credit: 10}),
		layoutJournal(d, book.JournalLine{Account: "費用:雑費", Debit: 5}, book.JournalLine{Account: "資産:普通預金:銀行A", Credit: 5}),
		layoutJournal(d, book.JournalLine{Account: "費用:地代家賃", Debit: 50}, book.JournalLine{Account: "資産:建物減価償却累計額", Credit: 50}),
	}
	pl := ProfitAndLoss(journals, chart, book.NewDate(2026, 1, 1).Time, book.NewDate(2026, 12, 31).Time)
	type want struct {
		kind   LineKind
		id     string
		amount int64
	}
	wantPL := []want{
		{LineSection, "sales", 500},
		{LineSection, "cost_of_sales", 200},
		{LineSubtotal, "gross_profit", 300},
		{LineSection, "operating", 150},
		{LineSubtotal, "operating_profit", 150},
		{LineSection, "non_operating+extraordinary", 10},
		{LineSubtotal, "profit_before_tax", 140},
		{LineUnclassified, "unclassified", 5},
		{LineSubtotal, "net_income", 135},
	}
	if len(pl.Lines) != len(wantPL) {
		t.Fatalf("P/L lines = %+v", pl.Lines)
	}
	for i, w := range wantPL {
		if l := pl.Lines[i]; l.Kind != w.kind || l.ID != w.id || l.Amount != w.amount {
			t.Errorf("P/L line %d = %s %s %d, want %s %s %d", i, l.Kind, l.ID, l.Amount, w.kind, w.id, w.amount)
		}
	}
	if last := pl.Lines[len(pl.Lines)-1]; last.Amount != pl.Net {
		t.Errorf("net income line %d, statement net %d", last.Amount, pl.Net)
	}
	if pl.Lines[0].Label.In("ja") != "売上高" {
		t.Errorf("sales label = %q", pl.Lines[0].Label.In("ja"))
	}

	bs := BalanceSheet(journals, chart, book.NewDate(2026, 12, 31).Time)
	if bs.Lines == nil || len(bs.Lines.Assets) != 2 || len(bs.Lines.Liabilities) != 1 {
		t.Fatalf("B/S lines = %+v", bs.Lines)
	}
	if a := bs.Lines.Assets[0]; a.ID != "current" || a.Amount != 385 || a.Accounts[0] != "資産:普通預金:銀行A" {
		t.Errorf("current assets = %+v (an unlisted sub-account inherits its parent's section)", a)
	}
	if a := bs.Lines.Assets[1]; a.ID != "non_current" || a.Amount != 750 || len(a.Accounts) != 2 {
		t.Errorf("non-current assets = %+v (the contra account sits with what it reduces)", a)
	}
	for _, r := range bs.Assets {
		if r.Account == "資産:建物減価償却累計額" && r.Section != book.SectionNonCurrent {
			t.Errorf("contra row section = %q", r.Section)
		}
	}

	// The 推移表 lays out each month the same way: March is the statement.
	trend := MonthlyTrend(journals, chart, book.NewDate(2026, 2, 1).Time, book.NewDate(2026, 3, 31).Time)
	if trend.Lines == nil {
		t.Fatal("trend has no lines")
	}
	for i, w := range wantPL {
		l := trend.Lines.ProfitAndLoss[i]
		if l.ID != w.id || len(l.Values) != 2 || l.Values[0] != 0 || l.Values[1] != w.amount || l.Total != w.amount {
			t.Errorf("trend P/L line %d = %s %v total %d, want %s [0 %d]", i, l.ID, l.Values, l.Total, w.id, w.amount)
		}
	}
	if a := trend.Lines.Assets; len(a) != 2 || a[0].ID != "current" || a[0].Values[1] != 385 || a[0].Total != 385 || a[1].Total != 750 {
		t.Errorf("trend assets = %+v", a)
	}

	// Owner accounts without a section go on an owner line at the end of
	// their side, after any account the statement couldn't place; one that
	// sets a section goes in it.
	owners := append(append([]book.Account{}, chart...),
		book.Account{Path: "資産:事業主貸", Type: book.AccountAsset, Owner: true},
		book.Account{Path: "資産:未決算", Type: book.AccountAsset},
		book.Account{Path: "負債:事業主借", Type: book.AccountLiability, Owner: true},
		book.Account{Path: "負債:預り金", Type: book.AccountLiability, Owner: true, Section: book.SectionCurrent},
	)
	withOwners := append(append([]book.Journal{}, journals...),
		layoutJournal(d, book.JournalLine{Account: "資産:事業主貸:生活費", Debit: 30}, book.JournalLine{Account: "資産:普通預金", Credit: 30}),
		layoutJournal(d, book.JournalLine{Account: "資産:未決算", Debit: 7}, book.JournalLine{Account: "資産:普通預金", Credit: 7}),
		layoutJournal(d, book.JournalLine{Account: "資産:普通預金", Debit: 20}, book.JournalLine{Account: "負債:事業主借", Credit: 20}),
		layoutJournal(d, book.JournalLine{Account: "資産:普通預金", Debit: 4}, book.JournalLine{Account: "負債:預り金", Credit: 4}),
	)
	ob := BalanceSheet(withOwners, owners, book.NewDate(2026, 12, 31).Time)
	kinds := func(lines []StatementLine) (out []string) {
		for _, l := range lines {
			out = append(out, string(l.Kind)+":"+l.ID)
		}
		return out
	}
	if got := kinds(ob.Lines.Assets); len(got) != 4 || got[2] != "unclassified:unclassified" || got[3] != "owner:owner" {
		t.Errorf("asset lines = %v", got)
	} else if o := ob.Lines.Assets[3]; o.Amount != 30 || len(o.Accounts) != 1 || o.Accounts[0] != "資産:事業主貸:生活費" {
		t.Errorf("owner asset line = %+v (a sub-account inherits owner)", o)
	}
	if got := kinds(ob.Lines.Liabilities); len(got) != 3 || got[0] != "section:current" || got[2] != "owner:owner" {
		t.Errorf("liability lines = %v", got)
	} else if c := ob.Lines.Liabilities[0]; c.Amount != 4 || c.Accounts[0] != "負債:預り金" {
		t.Errorf("current liabilities = %+v (an owner account with a section keeps it)", c)
	}
	if got := UnsectionedAccounts(UsedAccounts(withOwners), owners); len(got) != 2 || got[0] != "費用:雑費" || got[1] != "資産:未決算" {
		t.Errorf("unsectioned = %v, want 費用:雑費 and 資産:未決算 in chart order (owner accounts are placed)", got)
	}

	// A chart without sections keeps the unsectioned statement.
	plain := make([]book.Account, len(chart))
	for i, a := range chart {
		a.Section = ""
		plain[i] = a
	}
	if got := ProfitAndLoss(journals, plain, book.Date{}.Time, book.NewDate(2026, 12, 31).Time); got.Lines != nil {
		t.Errorf("unsectioned chart has lines: %+v", got.Lines)
	}
	if got := BalanceSheet(journals, plain, book.NewDate(2026, 12, 31).Time); got.Lines != nil {
		t.Errorf("unsectioned chart has B/S lines: %+v", got.Lines)
	}
}

// Accounts the statements can't place are named once, in chart order;
// owner accounts and charts without sections are left out.
func TestUnsectionedAccounts(t *testing.T) {
	chart := []book.Account{
		{Path: "資産:普通預金", Type: book.AccountAsset, Section: book.SectionCurrent},
		{Path: "資産:事業主貸", Type: book.AccountAsset, Owner: true},
		{Path: "費用:地代家賃", Type: book.AccountExpense, Section: book.SectionOperating},
		{Path: "費用:未分類", Type: book.AccountExpense},
	}
	d := book.NewDate(2026, 3, 1)
	journals := []book.Journal{
		layoutJournal(d, book.JournalLine{Account: "費用:未分類", Debit: 5}, book.JournalLine{Account: "資産:普通預金", Credit: 5}),
		layoutJournal(d, book.JournalLine{Account: "資産:事業主貸", Debit: 9}, book.JournalLine{Account: "資産:普通預金", Credit: 9}),
		layoutJournal(d, book.JournalLine{Account: "費用:未分類", Debit: 1}, book.JournalLine{Account: "資産:普通預金", Credit: 1}),
	}
	if got := UnsectionedAccounts(UsedAccounts(journals), chart); len(got) != 1 || got[0] != "費用:未分類" {
		t.Fatalf("UnsectionedAccounts = %v, want [費用:未分類]", got)
	}
	chart[0].Section, chart[2].Section = "", ""
	if got := UnsectionedAccounts(UsedAccounts(journals), chart); got != nil {
		t.Fatalf("a chart without sections: %v", got)
	}
}
