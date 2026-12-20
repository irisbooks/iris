package accounting

import (
	"slices"
	"testing"

	"github.com/irisbooks/iris/book"
)

// NO_OPENING_ENTRY names only the flagged accounts the opening-balances
// entry leaves out; a contra account is never flagged.
func TestBalanceDiagnosticsNameUnopenedAccounts(t *testing.T) {
	rows := []Balance{
		{Account: "Assets:USD", Type: book.AccountAsset, Net: -100},
		{Account: "Assets:Bank", Type: book.AccountAsset, Net: 50},
		{Account: "Assets:AccumDepr", Type: book.AccountAsset, Net: -30, Contra: "Assets:Building"},
		{Account: "Liabilities:Card", Type: book.AccountLiability, Net: -20},
	}
	got := BalanceDiagnostics(rows, map[string]bool{"Liabilities:Card": true})
	if len(got) != 2 || got[0].Code != DiagUnusualSign || got[1].Code != DiagNoOpeningEntry {
		t.Fatalf("diagnostics = %+v", got)
	}
	if !slices.Equal(got[0].Accounts, []string{"Assets:USD", "Liabilities:Card"}) || !slices.Equal(got[1].Accounts, []string{"Assets:USD"}) {
		t.Fatalf("accounts = %v / %v", got[0].Accounts, got[1].Accounts)
	}
	if got := BalanceDiagnostics(rows, map[string]bool{"Assets:USD": true, "Liabilities:Card": true}); len(got) != 1 {
		t.Fatalf("every flagged account opened: %+v", got)
	}
}

func TestOpeningAccounts(t *testing.T) {
	journals := []book.Journal{
		{Tags: []string{book.TagOpeningBalance}, Lines: []book.JournalLine{{Account: "Assets:Bank"}, {Account: "Equity:Capital"}}},
		{Lines: []book.JournalLine{{Account: "Assets:USD"}}},
	}
	got := OpeningAccounts(journals)
	if !got["Assets:Bank"] || !got["Equity:Capital"] || got["Assets:USD"] || len(OpeningAccounts(journals[1:])) != 0 {
		t.Fatalf("OpeningAccounts = %v", got)
	}
}
