package accounting

import (
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
)

// A lenient book's unlisted accounts join the chart's rows, in chart order,
// typed and placed as the statements do; names with no recognized prefix,
// such as an account code, don't.
func TestChartRowsWithUnlisted(t *testing.T) {
	chart := []book.Account{
		{Path: "資産:普通預金", Type: book.AccountAsset, Section: book.SectionCurrent, Code: "1110"},
		{Path: "資産:事業主貸", Type: book.AccountAsset, Owner: true},
		{Path: "費用:通信費", Type: book.AccountExpense, Section: book.SectionOperating},
	}
	rows, sectioned := ChartRowsWithUnlisted(chart, []string{"費用:通信費", "資産:普通預金:サブ", "1110", "bank", "雑:不明", "資産:事業主貸:私用", "費用:通信費:回線"})
	if !sectioned {
		t.Fatal("sectioned")
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.Path)
	}
	want := []string{"資産:普通預金", "資産:普通預金:サブ", "資産:事業主貸", "資産:事業主貸:私用", "費用:通信費", "費用:通信費:回線"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("rows = %v, want %v", got, want)
	}
	if r := rows[1]; !r.Unlisted || r.Type != "asset" || r.StatementSection != string(book.SectionCurrent) || r.Section != "" {
		t.Errorf("unlisted sub-account: %+v", r)
	}
	if r := rows[3]; !r.Unlisted || !r.Owner {
		t.Errorf("unlisted owner sub-account: %+v", r)
	}
	if rows[0].Unlisted {
		t.Errorf("listed account marked unlisted: %+v", rows[0])
	}
	if plain, _ := ChartRowsWithUnlisted(chart, nil); len(plain) != len(chart) {
		t.Errorf("no used accounts: %+v", plain)
	}
}
