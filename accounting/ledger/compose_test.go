package ledger

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
)

func TestComposedInvestmentAndDepreciationLedger(t *testing.T) {
	for _, tc := range []struct {
		names                      []string
		policy                     booktext.ViewConflictPolicy
		cost, depreciation, profit int64
	}{
		{[]string{"assets-management", "inventory-average"}, "", 75000, 360000, -315000},
		{[]string{"inventory-average", "assets-management"}, "", 75000, 360000, -315000},
		{[]string{"assets-tax", "inventory-fifo"}, "", 50000, 216000, -146000},
		{[]string{"assets-management", "assets-tax", "inventory-average"}, booktext.ViewConflictsFirstWins, 75000, 360000, -315000},
		{[]string{"assets-tax", "assets-management", "inventory-average"}, booktext.ViewConflictsFirstWins, 75000, 216000, -171000},
		{[]string{"inventory-fifo", "inventory-average", "assets-tax"}, booktext.ViewConflictsFirstWins, 50000, 216000, -146000},
	} {
		t.Run(strings.Join(tc.names, "+"), func(t *testing.T) {
			in := fixture(t)
			r, err := Build(in, Selection{Views: tc.names, ViewConflicts: tc.policy, Mode: accounting.Comparison})
			if err != nil {
				t.Fatal(err)
			}
			pl := accounting.ProfitAndLoss(r.Journals, nil, r.Horizon.AddDate(-1, 0, 1), r.Horizon, r.Mode)
			bs := accounting.BalanceSheet(r.Journals, nil, r.Horizon, r.Mode)
			bank := accounting.AccountLedger(r.Journals, "Assets:Bank", time.Time{}, r.Horizon, r.Mode)
			if pl.Net != tc.profit || !bs.Balanced || bs.TotalAssets != 2000000+tc.profit || bank.ClosingBalance != 740000 || r.Inventory["Assets:Investments"]["FUND-A"].Disposals[0].Cost != tc.cost || r.Depreciation["assets/2026/laptop.md"] != tc.depreciation {
				t.Fatalf("pl=%+v bs=%+v bank=%+v result=%+v", pl, bs, bank, r)
			}
			if !reflect.DeepEqual(r.Views, tc.names) || r.Config.SchemaVersion != 1 {
				t.Fatal(r)
			}
			var quantity int64
			for _, j := range r.Journals {
				if j.SchemaVersion != 1 {
					t.Fatal("schema version changed", j)
				}
				for _, l := range j.Lines {
					if l.Unit == "FUND-A" {
						if l.Side == book.SideDebit {
							quantity += l.Quantity
						} else {
							quantity -= l.Quantity
						}
					}
				}
			}
			if quantity != 15 {
				t.Fatal("shared movement duplicated", quantity)
			}
		})
	}
}

func TestComposedLedgerRejectsConflicts(t *testing.T) {
	for _, tc := range []struct {
		names       []string
		field, path string
	}{
		{[]string{"inventory-fifo", "inventory-average"}, "inventory.params.method", book.FileBook},
		{[]string{"assets-management", "assets-tax"}, "useful_life_months", "assets/2026/laptop.md"},
	} {
		_, err := Build(fixture(t), Selection{Views: tc.names, Mode: accounting.Comparison})
		if err == nil || !strings.Contains(err.Error(), "conflicting views") || !strings.Contains(err.Error(), tc.field) || !strings.Contains(err.Error(), tc.path) {
			t.Fatalf("%v: %v", tc.names, err)
		}
	}
}

func TestFirstWinsCannotMaskInvalidDeclaredView(t *testing.T) {
	in := fixture(t)
	asset := in.Assets[0]
	invalid, err := asset.Edit("assets-tax", []byte("useful_life_months: null"), asset.Hash())
	if err != nil {
		t.Fatal(err)
	}
	in.Assets[0] = invalid
	if _, err := Build(in, Selection{Views: []string{"assets-management", "assets-tax"}, ViewConflicts: booktext.ViewConflictsFirstWins, Mode: accounting.Comparison}); err == nil {
		t.Fatal("first-wins hid an invalid declared view")
	}
}

func TestComposedLedgerChecksCrossRecordInvariants(t *testing.T) {
	in := fixture(t)
	for i, journal := range in.Journals {
		if !strings.HasSuffix(journal.Path, "laptop-purchase.md") {
			continue
		}
		// Alone, this matches the root asset; combined with the expensed
		// asset interpretation below it must fail basis reconciliation.
		updated, err := journal.Edit("inventory-average", []byte("lines: [{account: Assets:Equipment, debit: 1080000}, {account: Assets:Bank, credit: 1080000}]"), journal.Hash())
		if err != nil {
			t.Fatal(err)
		}
		in.Journals[i] = updated
	}
	asset := in.Assets[0]
	updated, err := asset.Edit("assets-tax", []byte("method: expensed\nuseful_life_months: null\nasset_account: Expenses:Equipment"), asset.Hash())
	if err != nil {
		t.Fatal(err)
	}
	in.Assets[0] = updated
	// Give the asset's own view a matching journal so both views are valid
	// individually. Priority chooses the other journal, exposing the mismatch.
	for i, journal := range in.Journals {
		if !strings.HasSuffix(journal.Path, "laptop-purchase.md") {
			continue
		}
		updated, err := journal.Edit("assets-tax", []byte("lines: [{account: Expenses:Equipment, debit: 1080000}, {account: Assets:Bank, credit: 1080000}]"), journal.Hash())
		if err != nil {
			t.Fatal(err)
		}
		in.Journals[i] = updated
	}
	if _, err := Build(in, Selection{Views: []string{"inventory-average", "assets-tax"}, ViewConflicts: booktext.ViewConflictsFirstWins, Mode: accounting.Comparison}); err == nil || !strings.Contains(err.Error(), "neither capitalization nor full acquisition expense reconciles") || !strings.HasPrefix(err.Error(), "views ") {
		t.Fatalf("combined ledger must fail accounting validation: %v", err)
	}
}
