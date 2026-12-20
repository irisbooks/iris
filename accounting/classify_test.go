package accounting

import (
	"testing"

	"github.com/irisbooks/iris/book"
)

func TestClassifyByPrefix(t *testing.T) {
	cases := []struct {
		account string
		want    book.AccountType
	}{
		{"Assets:Bank", book.AccountAsset},
		{"assets:bank", book.AccountAsset},     // case-insensitive
		{"ASSETS:Bank:SBI", book.AccountAsset}, // upper case
		{"資産:普通預金", book.AccountAsset},
		{"Liabilities:Loans", book.AccountLiability},
		{"負債:未払金", book.AccountLiability},
		{"Equity:Owner", book.AccountEquity},
		{"純資産:資本金", book.AccountEquity},
		{"資本:事業主借", book.AccountEquity},
		{"Income:Sales", book.AccountIncome},
		{"収益:売上", book.AccountIncome},
		{"Expenses:Office", book.AccountExpense},
		{"費用:消耗品費", book.AccountExpense},
		{"Misc:Whatever", ""}, // no recognized prefix
		{"", ""},
		{"NoColon", ""},
		{"資金:foo", ""}, // looks similar but not a registered prefix
	}
	for _, tc := range cases {
		t.Run(tc.account, func(t *testing.T) {
			if got := ClassifyByPrefix(tc.account); got != tc.want {
				t.Errorf("ClassifyByPrefix(%q) = %q, want %q", tc.account, got, tc.want)
			}
		})
	}
}

func TestClassify_ChartExact(t *testing.T) {
	chart := map[string]book.AccountType{
		"Misc:Custom": book.AccountAsset, // would never match prefix heuristic
	}
	if got := Classify("Misc:Custom", chart); got != book.AccountAsset {
		t.Errorf("exact chart hit should win, got %q", got)
	}
}

func TestClassify_ChartLongestPrefix(t *testing.T) {
	chart := map[string]book.AccountType{
		"資産":    book.AccountAsset,     // shorter parent
		"資産:銀行": book.AccountLiability, // longer parent — wins
	}
	got := Classify("資産:銀行:SBI", chart)
	if got != book.AccountLiability {
		t.Errorf("longest-prefix should win: got %q, want liability", got)
	}
}

func TestClassify_ChartMissFallsBackToHeuristic(t *testing.T) {
	chart := map[string]book.AccountType{
		"資産:現金": book.AccountAsset,
	}
	// "資産:売掛金" is not in chart, no chart entry is a parent path —
	// the heuristic should classify it as asset via the 資産: prefix.
	if got := Classify("資産:売掛金", chart); got != book.AccountAsset {
		t.Errorf("heuristic fallback failed: got %q", got)
	}
}

func TestClassify_NilChart(t *testing.T) {
	if got := Classify("Income:Sales", nil); got != book.AccountIncome {
		t.Errorf("nil chart should still apply heuristic, got %q", got)
	}
}

func TestClassify_NoMatchAnywhere(t *testing.T) {
	if got := Classify("Misc:Custom", nil); got != "" {
		t.Errorf("expected empty type, got %q", got)
	}
}

func TestKnownPrefixes_ReturnsCopy(t *testing.T) {
	a := KnownPrefixes()
	a["mutated:"] = book.AccountAsset
	b := KnownPrefixes()
	if _, ok := b["mutated:"]; ok {
		t.Error("KnownPrefixes returned a shared map; expected an independent copy")
	}
}

func TestKnownPrefixes_AllLowercase(t *testing.T) {
	for k := range KnownPrefixes() {
		// Latin entries must be lowercased so the case-insensitive
		// HasPrefix comparison in ClassifyByPrefix works correctly.
		// Japanese entries are unaffected by ToLower; we accept them
		// as-is.
		for _, r := range k {
			if r >= 'A' && r <= 'Z' {
				t.Errorf("prefix %q has uppercase Latin char — must be lowercased", k)
				break
			}
		}
	}
}
