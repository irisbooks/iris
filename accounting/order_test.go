package accounting

import (
	"slices"
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
)

func chartOf(paths ...string) []book.Account {
	out := make([]book.Account, len(paths))
	for i, p := range paths {
		out[i] = book.Account{Path: p, Type: ClassifyByPrefix(p)}
	}
	return out
}

func sortedBy(chart []book.Account, paths ...string) []string {
	out := slices.Clone(paths)
	NewChartOrder(chart).Sort(out)
	return out
}

// The shipped JP-ja starter chart lists 現金, 普通預金, 売掛金; a balance
// sheet must read in that order, not 売掛金, 普通預金, 現金 (character code).
func TestChartOrder_StarterChartBalanceSheet(t *testing.T) {
	raw, err := book.TemplatesFS.ReadFile("templates/charts/JP-ja.yaml")
	if err != nil {
		t.Fatal(err)
	}
	chart, err := book.ParseChartBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	day := book.Date{Time: time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)}
	journals := []book.Journal{{
		Status: book.StatusPosted, Date: day, FilePath: "journals/2026-01/a.md",
		Lines: []book.JournalLine{
			{Account: "資産:売掛金", Debit: 300},
			{Account: "資産:普通預金", Debit: 200},
			{Account: "資産:現金", Debit: 100},
			{Account: "資本:元入金", Credit: 600},
		},
	}}
	bs := BalanceSheet(journals, chart.Accounts, day.Time)
	var got []string
	for _, b := range bs.Assets {
		got = append(got, b.Account)
	}
	want := []string{"資産:現金", "資産:普通預金", "資産:売掛金"}
	if !slices.Equal(got, want) {
		t.Fatalf("assets = %v, want %v", got, want)
	}
}

func TestChartOrder_ListedAccountsKeepChartOrder(t *testing.T) {
	chart := chartOf("Assets:Cash", "Assets:Bank", "Assets:Receivables", "Assets:Equipment")
	got := sortedBy(chart, "Assets:Equipment", "Assets:Bank", "Assets:Receivables", "Assets:Cash")
	want := []string{"Assets:Cash", "Assets:Bank", "Assets:Receivables", "Assets:Equipment"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// An unlisted sub-account follows its listed parent and that parent's
// listed sub-accounts, before the next account the chart lists.
func TestChartOrder_UnlistedChildFollowsListedParent(t *testing.T) {
	chart := chartOf("Assets:Cash", "Assets:Commodities", "Assets:Commodities:Gold", "Assets:Bank")
	got := sortedBy(chart, "Assets:Bank", "Assets:Commodities:SP500", "Assets:Cash", "Assets:Commodities", "Assets:Commodities:Gold")
	want := []string{"Assets:Cash", "Assets:Commodities", "Assets:Commodities:Gold", "Assets:Commodities:SP500", "Assets:Bank"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// An unlisted sibling of listed sub-accounts joins them, after the last.
func TestChartOrder_UnlistedSiblingJoinsListedSiblings(t *testing.T) {
	chart := chartOf("資産:現金", "資産:普通預金:銀行A", "資産:普通預金:銀行B", "資産:売掛金")
	got := sortedBy(chart, "資産:売掛金", "資産:普通預金:銀行C", "資産:現金", "資産:普通預金:銀行A", "資産:普通預金:銀行B")
	want := []string{"資産:現金", "資産:普通預金:銀行A", "資産:普通預金:銀行B", "資産:普通預金:銀行C", "資産:売掛金"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// An unlisted parent of listed accounts heads them.
func TestChartOrder_UnlistedParentHeadsListedChildren(t *testing.T) {
	chart := chartOf("資産:現金", "資産:普通預金:銀行A", "資産:普通預金:銀行B")
	got := sortedBy(chart, "資産:普通預金:銀行B", "資産:普通預金", "資産:普通預金:銀行A", "資産:現金")
	want := []string{"資産:現金", "資産:普通預金", "資産:普通預金:銀行A", "資産:普通預金:銀行B"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// Sharing only the root segment places an account at the end of that
// root's accounts; sharing nothing places it after every listed account.
func TestChartOrder_SharedRootAndNoShare(t *testing.T) {
	chart := chartOf("資産:現金", "資産:売掛金", "負債:未払金", "収益:売上")
	got := sortedBy(chart, "雑:その他", "収益:売上", "資産:暗号資産", "負債:未払金", "資産:現金", "資産:売掛金")
	want := []string{"資産:現金", "資産:売掛金", "資産:暗号資産", "負債:未払金", "収益:売上", "雑:その他"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// Without a chart, accounts sort segment by segment, so a parent sits
// directly above its own sub-accounts (character order would put
// `A:X0` between `A:X` and `A:X:a`).
func TestChartOrder_NoChartSortsBySegment(t *testing.T) {
	got := sortedBy(nil, "A:X0", "A:X:a", "A:X", "A:W")
	want := []string{"A:W", "A:X", "A:X:a", "A:X0"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestOrderBalances_FillsCodesAndKeepsFirstOfDuplicate(t *testing.T) {
	chart := []book.Account{
		{Path: "Assets:Bank", Code: "1020", Type: book.AccountAsset},
		{Path: "Assets:Cash", Code: "1010", Type: book.AccountAsset},
		{Path: "Assets:Bank", Code: "9999", Type: book.AccountAsset},
	}
	rows := []Balance{{Account: "Assets:Other"}, {Account: "Assets:Cash"}, {Account: "Assets:Bank"}}
	OrderBalances(rows, chart)
	got := []string{rows[0].Account + "/" + rows[0].Code, rows[1].Account + "/" + rows[1].Code, rows[2].Account + "/" + rows[2].Code}
	want := []string{"Assets:Bank/1020", "Assets:Cash/1010", "Assets:Other/"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestTrialBalanceReport_FollowsChart(t *testing.T) {
	day := book.Date{Time: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}
	journals := []book.Journal{{
		Status: book.StatusPosted, Date: day, FilePath: "journals/2026-03/a.md",
		Lines: []book.JournalLine{{Account: "Income:Sales", Credit: 100}, {Account: "Assets:Cash", Debit: 100}},
	}}
	chart := []book.Account{
		{Path: "Assets:Cash", Code: "1010", Type: book.AccountAsset},
		{Path: "Income:Sales", Code: "4000", Type: book.AccountIncome},
	}
	st := TrialBalanceReport(journals, chart, day.Time)
	if len(st.Rows) != 2 || st.Rows[0].Account != "Assets:Cash" || st.Rows[0].Code != "1010" || st.Rows[1].Code != "4000" || st.Rows[1].Net != 100 {
		t.Fatalf("rows = %+v", st.Rows)
	}
}

// A contra account follows what it is deducted from, wherever the chart
// lists it: after the account it names (個別控除), or at the end of the
// group it names (一括控除). Rows carry the contra target.
func TestChartOrder_ContraFollowsItsTarget(t *testing.T) {
	chart := []book.Account{
		{Path: "資産:現金", Type: book.AccountAsset},
		{Path: "資産:有形固定資産:建物", Type: book.AccountAsset},
		{Path: "資産:有形固定資産:車両運搬具", Type: book.AccountAsset},
		{Path: "資産:売掛金", Type: book.AccountAsset},
		{Path: "資産:貸倒引当金", Type: book.AccountAsset, Contra: "資産:売掛金"},
		{Path: "資産:建物減価償却累計額", Type: book.AccountAsset, Contra: "資産:有形固定資産:建物"},
		{Path: "資産:減価償却累計額", Type: book.AccountAsset, Contra: "資産:有形固定資産"},
	}
	rows := []Balance{
		{Account: "資産:減価償却累計額"}, {Account: "資産:貸倒引当金"}, {Account: "資産:建物減価償却累計額"},
		{Account: "資産:売掛金"}, {Account: "資産:有形固定資産:車両運搬具"}, {Account: "資産:有形固定資産:建物"}, {Account: "資産:現金"},
	}
	OrderBalances(rows, chart)
	var got []string
	for _, r := range rows {
		got = append(got, r.Account+"→"+r.Contra)
	}
	want := []string{
		"資産:現金→",
		"資産:有形固定資産:建物→",
		"資産:建物減価償却累計額→資産:有形固定資産:建物",
		"資産:有形固定資産:車両運搬具→",
		"資産:減価償却累計額→資産:有形固定資産",
		"資産:売掛金→",
		"資産:貸倒引当金→資産:売掛金",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}
