package analytics

import (
	"slices"
	"testing"

	"github.com/irisbooks/iris/accounting"
)

// Net Worth flags positions on the unusual side, but never a contra account
// (accumulated depreciation stands on the credit side by design).
func TestSignDiagnosticsSkipContraAccounts(t *testing.T) {
	type k struct{ book, account string }
	got := signDiagnostics(map[k]State{
		{"b1", "Assets:Bank"}:      {BookID: "b1", Account: "Assets:Bank", Kind: "asset", CarryingValue: 500},
		{"b1", "Assets:FX"}:        {BookID: "b1", Account: "Assets:FX", Kind: "asset", CarryingValue: -100},
		{"b1", "Assets:AccumDepr"}: {BookID: "b1", Account: "Assets:AccumDepr", Kind: "asset", CarryingValue: -300, Contra: true},
		{"b1", "Liabilities:Card"}: {BookID: "b1", Account: "Liabilities:Card", Kind: "liability", CarryingValue: 40},
		{"b2", "Liabilities:Card"}: {BookID: "b2", Account: "Liabilities:Card", Kind: "liability", CarryingValue: 10},
		{"b1", "Liabilities:Loan"}: {BookID: "b1", Account: "Liabilities:Loan", Kind: "liability", CarryingValue: -900},
	}, map[openingKey]bool{{"b1", "Assets:FX"}: true, {"b1", "Liabilities:Card"}: true})
	if len(got) != 2 || got[0].Code != accounting.DiagUnusualSign || got[1].Code != accounting.DiagNoOpeningEntry {
		t.Fatalf("diagnostics = %+v", got)
	}
	if want := []string{"Assets:FX", "Liabilities:Card"}; !slices.Equal(got[0].Accounts, want) {
		t.Fatalf("accounts = %v, want %v", got[0].Accounts, want)
	}
	// The card opens in b1 but not in b2, where it is flagged too.
	if want := []string{"Liabilities:Card"}; !slices.Equal(got[1].Accounts, want) {
		t.Fatalf("unopened = %v, want %v", got[1].Accounts, want)
	}
}

// A holding whose acquisition cost is unknown is named, so a blank
// acquisition cost on the page has a stated cause.
func TestCostDiagnosticsNameUnknownBasis(t *testing.T) {
	cost := int64(1000)
	type k struct{ book, account, unit string }
	got := costDiagnostics(map[k]State{
		{"b1", "Assets:Fund", "F"}:  {Account: "Assets:Fund", Unit: "F", Kind: "asset", Quantity: 5},
		{"b1", "Assets:Known", "F"}: {Account: "Assets:Known", Unit: "F", Kind: "asset", Quantity: 5, AcquisitionCost: &cost},
		{"b1", "Assets:Sold", "F"}:  {Account: "Assets:Sold", Unit: "F", Kind: "asset"},
		{"b1", "Assets:Bank", ""}:   {Account: "Assets:Bank", Kind: "asset", CarryingValue: 9},
		{"b2", "Assets:Fund", "F"}:  {Account: "Assets:Fund", Unit: "F", Kind: "asset", Quantity: 1},
	})
	if len(got) != 1 || got[0].Code != accounting.DiagAcquisitionCostUnknown || !slices.Equal(got[0].Accounts, []string{"Assets:Fund"}) {
		t.Fatalf("diagnostics = %+v", got)
	}
}
