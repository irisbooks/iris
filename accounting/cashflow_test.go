package accounting

import (
	"testing"

	"github.com/irisbooks/iris/book"
)

func TestCashFlow(t *testing.T) {
	chart := []book.Account{
		{Path: "資産:現金", Type: book.AccountAsset, Section: book.SectionCurrent, Cash: true},
		{Path: "資産:普通預金", Type: book.AccountAsset, Section: book.SectionCurrent, Cash: true},
		{Path: "資産:仮払消費税", Type: book.AccountAsset, Section: book.SectionCurrent},
		{Path: "資産:工具器具備品", Type: book.AccountAsset, Section: book.SectionNonCurrent},
		{Path: "資産:減価償却累計額", Type: book.AccountAsset, Contra: "資産:工具器具備品"},
		{Path: "資産:事業主貸", Type: book.AccountAsset, Owner: true},
		{Path: "負債:短期借入金", Type: book.AccountLiability, Section: book.SectionCurrent, CashFlow: book.CashFlowFinancing},
		{Path: "資本:元入金", Type: book.AccountEquity},
		{Path: "収益:売上", Type: book.AccountIncome, Section: book.SectionSales},
		{Path: "費用:支払手数料", Type: book.AccountExpense, Section: book.SectionOperating},
		{Path: "費用:減価償却費", Type: book.AccountExpense, Section: book.SectionOperating},
		{Path: "費用:雑費", Type: book.AccountExpense},
	}
	line := func(account string, debit, credit int64) book.JournalLine {
		return book.JournalLine{Account: account, Debit: debit, Credit: credit}
	}
	j := func(day int, path string, lines ...book.JournalLine) book.Journal {
		return book.Journal{SchemaVersion: 1, Date: book.NewDate(2026, 1, day), Status: book.StatusPosted, FilePath: path, Lines: lines}
	}
	opening := j(1, "a-opening", line("資産:普通預金", 10000, 0), line("資本:元入金", 0, 10000))
	opening.Tags = []string{book.TagOpeningBalance}
	journals := []book.Journal{
		opening,
		j(2, "b-sale", line("資産:普通預金", 900, 0), line("費用:支払手数料", 100, 0), line("収益:売上", 0, 1000)),
		j(3, "c-equipment", line("資産:工具器具備品", 1000, 0), line("資産:仮払消費税", 100, 0), line("資産:普通預金", 0, 1100)),
		j(4, "d-loan", line("資産:普通預金", 500, 0), line("負債:短期借入金", 0, 500)),
		j(5, "e-transfer", line("資産:現金", 200, 0), line("資産:普通預金", 0, 200)),
		j(6, "f-draw", line("資産:事業主貸", 300, 0), line("資産:普通預金", 0, 300)),
		j(7, "g-compound", line("費用:減価償却費", 50, 0), line("資産:普通預金", 100, 0), line("資産:減価償却累計額", 0, 50), line("収益:売上", 0, 100)),
		j(8, "h-misc", line("費用:雑費", 30, 0), line("資産:現金", 0, 30)),
	}
	st := CashFlow(journals, chart, book.NewDate(2026, 1, 1).Time, book.NewDate(2026, 1, 31).Time)
	rows := func(s CashFlowSection) map[string]int64 {
		out := map[string]int64{}
		for _, r := range s.Rows {
			out[r.Account] = r.Net
		}
		return out
	}
	if st.OpeningCash != 10000 {
		t.Errorf("opening cash = %d, want 10000 (the opening entry is carried in)", st.OpeningCash)
	}
	if got := rows(st.Operating); st.Operating.Total != 800 || got["収益:売上"] != 1000 || got["費用:支払手数料"] != -100 || got["資産:仮払消費税"] != -100 {
		t.Errorf("operating = %+v", st.Operating)
	}
	if got := rows(st.Investing); st.Investing.Total != -1000 || got["資産:工具器具備品"] != -1000 {
		t.Errorf("investing = %+v (the purchase splits exactly: cash stands alone on its side)", st.Investing)
	}
	if got := rows(st.Financing); st.Financing.Total != 200 || got["負債:短期借入金"] != 500 || got["資産:事業主貸"] != -300 {
		t.Errorf("financing = %+v (cash_flow overrides; the owner's draw is financing)", st.Financing)
	}
	if len(st.Unclassified) != 2 || st.Unclassified[0].FilePath != "g-compound" || st.Unclassified[0].Account != "" || st.Unclassified[0].Amount != 100 ||
		st.Unclassified[1].Account != "費用:雑費" || st.Unclassified[1].Amount != -30 || st.UnclassifiedTotal != 70 {
		t.Errorf("unclassified = %+v total %d", st.Unclassified, st.UnclassifiedTotal)
	}
	if st.NetChange != 70 || st.ClosingCash != 10070 || !isTrue(st.Balanced) {
		t.Errorf("net %d closing %d balanced %v", st.NetChange, st.ClosingCash, st.Balanced != nil && *st.Balanced)
	}
	if st.Flows != nil {
		t.Errorf("flows = %+v, want none for a chart with sections", st.Flows)
	}
	if st.Operating.Rows[0].Account != "資産:仮払消費税" || st.Operating.Rows[0].Outflow != 100 || st.Operating.Rows[1].Inflow != 1000 {
		t.Errorf("operating rows follow the chart with receipts and payments: %+v", st.Operating.Rows)
	}

	// From mid-month, earlier flows are carried into opening cash.
	later := CashFlow(journals, chart, book.NewDate(2026, 1, 4).Time, book.NewDate(2026, 1, 31).Time)
	if later.OpeningCash != 9800 || later.ClosingCash != 10070 || !isTrue(later.Balanced) || later.Investing.Total != 0 {
		t.Errorf("from the 4th: opening %d closing %d balanced %v investing %d", later.OpeningCash, later.ClosingCash, later.Balanced, later.Investing.Total)
	}

	// A chart that marks no cash account has nothing to follow.
	plain := []book.Account{{Path: "資産:普通預金", Type: book.AccountAsset}}
	if none := CashFlow(journals, plain, book.Date{}.Time, book.NewDate(2026, 12, 31).Time); len(none.CashAccounts) != 0 || none.NetChange != 0 || none.Balanced != nil {
		t.Errorf("no cash accounts: %+v", none)
	}
}

// A sub-account the chart lists only to describe it inherits its parent's
// cash mark and cash_flow, like a section; its own cash_flow still wins,
// and only asset accounts are cash.
func TestCashFlow_SubAccountsInherit(t *testing.T) {
	chart := []book.Account{
		{Path: "資産:普通預金", Type: book.AccountAsset, Section: book.SectionCurrent, Cash: true},
		{Path: "資産:普通預金:SBI", Type: book.AccountAsset, Description: "SBI account"},
		{Path: "資産:普通預金:当座借越", Type: book.AccountLiability},
		{Path: "負債:借入金", Type: book.AccountLiability, Section: book.SectionCurrent, CashFlow: book.CashFlowFinancing},
		{Path: "負債:借入金:SBI", Type: book.AccountLiability, Description: "SBI loan"},
		{Path: "負債:借入金:取引先", Type: book.AccountLiability, CashFlow: book.CashFlowOperating},
		{Path: "収益:売上", Type: book.AccountIncome, Section: book.SectionSales},
		{Path: "費用:雑費", Type: book.AccountExpense, Section: book.SectionOperating},
	}
	line := func(account string, debit, credit int64) book.JournalLine {
		return book.JournalLine{Account: account, Debit: debit, Credit: credit}
	}
	j := func(day int, path string, lines ...book.JournalLine) book.Journal {
		return book.Journal{SchemaVersion: 1, Date: book.NewDate(2026, 1, day), Status: book.StatusPosted, FilePath: path, Lines: lines}
	}
	journals := []book.Journal{
		j(2, "a-sale", line("資産:普通預金:SBI", 1000, 0), line("収益:売上", 0, 1000)),
		j(3, "b-transfer", line("資産:普通預金:SBI", 300, 0), line("資産:普通預金", 0, 300)),
		j(4, "c-loan", line("資産:普通預金:SBI", 500, 0), line("負債:借入金:SBI", 0, 500)),
		j(5, "d-advance", line("資産:普通預金", 200, 0), line("負債:借入金:取引先", 0, 200)),
		j(6, "e-misc", line("費用:雑費", 30, 0), line("資産:普通預金:SBI", 0, 30)),
	}
	st := CashFlow(journals, chart, book.NewDate(2026, 1, 1).Time, book.NewDate(2026, 1, 31).Time)
	if len(st.CashAccounts) != 2 || st.CashAccounts[0] != "資産:普通預金" || st.CashAccounts[1] != "資産:普通預金:SBI" {
		t.Errorf("cash accounts = %v, want the parent and its listed asset sub-account", st.CashAccounts)
	}
	if st.Operating.Total != 1170 || st.Financing.Total != 500 || len(st.Unclassified) != 0 {
		t.Errorf("operating %+v financing %+v unclassified %+v", st.Operating, st.Financing, st.Unclassified)
	}
	if st.ClosingCash != 1670 || !isTrue(st.Balanced) {
		t.Errorf("closing %d balanced %v (the transfer to SBI is not a flow)", st.ClosingCash, st.Balanced != nil && *st.Balanced)
	}
	got := CashAccountsAmong([]string{"資産:普通預金:SBI", "資産:普通預金:当座借越", "資産:普通預金:SBI:sub", "収益:売上"}, chart)
	if len(got) != 2 || got[0] != "資産:普通預金:SBI" || got[1] != "資産:普通預金:SBI:sub" {
		t.Errorf("CashAccountsAmong = %v", got)
	}
}

// A chart without sections (a household's) keeps the plain statement:
// every account cash moved against in one list, nothing unclassified, and
// each line of a compound entry exactly.
func TestCashFlow_ChartWithoutSections(t *testing.T) {
	chart := []book.Account{
		{Path: "資産:現金", Type: book.AccountAsset, Cash: true},
		{Path: "資産:預金", Type: book.AccountAsset, Cash: true},
		{Path: "負債:クレジットカード", Type: book.AccountLiability},
		{Path: "純資産:期首残高", Type: book.AccountEquity, Owner: true},
		{Path: "収入:給与", Type: book.AccountIncome},
		{Path: "支出:食費", Type: book.AccountExpense},
		{Path: "支出:その他", Type: book.AccountExpense},
	}
	line := func(account string, debit, credit int64) book.JournalLine {
		return book.JournalLine{Account: account, Debit: debit, Credit: credit}
	}
	j := func(day int, path string, lines ...book.JournalLine) book.Journal {
		return book.Journal{SchemaVersion: 1, Date: book.NewDate(2026, 1, day), Status: book.StatusPosted, FilePath: path, Lines: lines}
	}
	opening := j(1, "a-opening", line("資産:預金", 100000, 0), line("純資産:期首残高", 0, 100000))
	opening.Tags = []string{book.TagOpeningBalance}
	journals := []book.Journal{
		opening,
		j(2, "b-salary", line("資産:預金", 300000, 0), line("収入:給与", 0, 300000)),
		j(3, "c-food", line("支出:食費", 5000, 0), line("資産:現金", 0, 5000)),
		j(4, "d-withdrawal", line("資産:現金", 20000, 0), line("資産:預金", 0, 20000)),
		j(5, "e-card", line("負債:クレジットカード", 40000, 0), line("資産:預金", 0, 40000)),
		j(6, "f-salary-less-fee", line("資産:預金", 250000, 0), line("支出:その他", 10000, 0), line("収入:給与", 0, 260000)),
	}
	st := CashFlow(journals, chart, book.NewDate(2026, 1, 1).Time, book.NewDate(2026, 1, 31).Time)
	if st.Flows == nil {
		t.Fatalf("flows = nil, want the plain list")
	}
	want := []CashFlowRow{
		{Account: "負債:クレジットカード", Outflow: 40000, Net: -40000},
		{Account: "収入:給与", Inflow: 560000, Net: 560000},
		{Account: "支出:食費", Outflow: 5000, Net: -5000},
		{Account: "支出:その他", Outflow: 10000, Net: -10000},
	}
	if len(st.Flows.Rows) != len(want) || st.Flows.Total != 505000 {
		t.Fatalf("flows = %+v, want %+v total 505000", st.Flows, want)
	}
	for i, r := range want {
		if st.Flows.Rows[i] != r {
			t.Errorf("flows row %d = %+v, want %+v (chart order, the compound entry split exactly)", i, st.Flows.Rows[i], r)
		}
	}
	if len(st.Unclassified) != 0 || len(st.Operating.Rows)+len(st.Investing.Rows)+len(st.Financing.Rows) != 0 {
		t.Errorf("unclassified %+v operating %+v investing %+v financing %+v, want all empty", st.Unclassified, st.Operating, st.Investing, st.Financing)
	}
	if st.OpeningCash != 100000 || st.NetChange != 505000 || st.ClosingCash != 605000 || !isTrue(st.Balanced) {
		t.Errorf("opening %d net %d closing %d balanced %v", st.OpeningCash, st.NetChange, st.ClosingCash, st.Balanced != nil && *st.Balanced)
	}
}

func isTrue(b *bool) bool { return b != nil && *b }
