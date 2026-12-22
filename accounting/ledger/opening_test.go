package ledger

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/inventory"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
)

const fifoOpening = `opening_inventory:
  - account: Assets:Investments
    unit: FUND-A
    method: fifo
    quantity: 15
    carrying_value_minor: 170000
    acquisition_cost_minor: 170000
    lots:
      - {id: lot-a, date: 2025-02-01, quantity: 5, cost_minor: 50000}
      - {id: lot-b, date: 2025-06-01, quantity: 10, cost_minor: 120000}
`

// rolledOverInput is the book `iris yearend` writes from a year that held
// units: an opening-balance journal plus the lots in opening_inventory.
func rolledOverInput(t *testing.T, policy, opening string) Inputs {
	t.Helper()
	config := `schema_version: 1
book_id: lb_rollover
name: Rolled over
region: JP
currency: JPY
fiscal_year: 2026
fiscal_start_month: 1
units: [{symbol: FUND-A, scale: 0}]
` + policy + opening
	d, err := booktext.ParseDocument(book.FileBook, []byte(config))
	if err != nil {
		t.Fatal(err)
	}
	in := Inputs{Config: d}
	for path, text := range map[string]string{
		"journals/2026-01/0000-opening-balances.md": `---
schema_version: 1
date: 2026-01-01
status: posted
tags: [opening-balance]
lines:
  - {account: Assets:Bank, debit: 1000000}
  - {account: Assets:Investments, debit: 170000, quantity: 15, unit: FUND-A}
  - {account: Equity:Owner, credit: 1170000}
---
`,
		"journals/2026-03/buy.md": `---
schema_version: 1
date: 2026-03-01
status: posted
lines:
  - {account: Assets:Investments, debit: 130000, quantity: 10, unit: FUND-A}
  - {account: Assets:Bank, credit: 130000}
---
`,
		"journals/2026-05/sale.md": `---
schema_version: 1
date: 2026-05-01
status: posted
lines:
  - {account: Assets:Bank, debit: 120000}
  - {account: Assets:Investments, credit: 90000, quantity: 8, unit: FUND-A}
  - {account: Income:Gain, credit: 30000}
---
`,
	} {
		d, err := booktext.ParseDocument(path, []byte(text))
		if err != nil {
			t.Fatal(err)
		}
		in.Journals = append(in.Journals, d)
	}
	return in
}

const gainPolicy = "inventory: {params: {gain_account: Income:Gain}}\n"

func TestRolledOverHoldingsReplayFromOpeningLots(t *testing.T) {
	r, err := Build(rolledOverInput(t, gainPolicy, fifoOpening), Selection{Mode: accounting.Comparison})
	if err != nil {
		t.Fatal(err)
	}
	state := r.Inventory["Assets:Investments"]["FUND-A"]
	// FIFO consumes the carried lots before this year's purchase.
	want := []inventory.Allocation{{Lot: "lot-a", Quantity: 5, Cost: 50000}, {Lot: "lot-b", Quantity: 3, Cost: 36000}}
	if state.Method != inventory.FIFO || len(state.Disposals) != 1 || state.Disposals[0].Cost != 86000 || !reflect.DeepEqual(state.Disposals[0].Allocations, want) {
		t.Fatalf("disposal: %+v", state)
	}
	if len(state.State.Lots) != 2 || state.State.Lots[0].ID != "lot-b" || state.State.Lots[0].Quantity != 7 || state.State.Lots[0].Cost != 84000 || state.State.Lots[1].Cost != 130000 {
		t.Fatalf("remaining lots: %+v", state.State.Lots)
	}
	if got := accounting.ProfitAndLoss(r.Journals, nil, time.Time{}, r.Horizon, r.Mode).Net; got != 34000 {
		t.Fatalf("gain=%d", got)
	}
	if !accounting.TrialBalanceReport(r.Journals, nil, r.Horizon, r.Mode).Balanced {
		t.Fatal("selected ledger does not balance")
	}
	if got := accounting.AccountLedger(r.Journals, "Assets:Investments", time.Time{}, r.Horizon, r.Mode).ClosingBalance; got != 214000 {
		t.Fatalf("remaining carrying amount=%d, want the remaining lots' 214000", got)
	}
	// The opening journal is carried as recorded, not replaced or re-approved.
	for _, j := range r.Journals {
		if strings.HasSuffix(j.FilePath, "opening-balances.md") && j.Status != book.StatusPosted {
			t.Fatal("opening journal lost its posted status")
		}
	}
}

func TestOmittedMethodKeepsTheOpeningMethod(t *testing.T) {
	pool := `opening_inventory:
  - {account: Assets:Investments, unit: FUND-A, method: moving-average, quantity: 15, carrying_value_minor: 170000, acquisition_cost_minor: 170000}
`
	r, err := Build(rolledOverInput(t, gainPolicy, pool), Selection{Mode: accounting.Comparison})
	if err != nil {
		t.Fatal(err)
	}
	state := r.Inventory["Assets:Investments"]["FUND-A"]
	// (170000 + 130000) * 8 / 25 units.
	if state.Method != inventory.MovingAverage || state.Disposals[0].Cost != 96000 || state.State.Pool.Quantity != 17 || state.State.Pool.Cost != 204000 {
		t.Fatalf("pool replay: %+v", state)
	}
	if got := accounting.ProfitAndLoss(r.Journals, nil, time.Time{}, r.Horizon, r.Mode).Net; got != 24000 {
		t.Fatalf("gain=%d", got)
	}
	// A FIFO opening without lots is one lot at the opening's cost.
	single := strings.ReplaceAll(pool, "moving-average", "fifo")
	r, err = Build(rolledOverInput(t, gainPolicy, single), Selection{Mode: accounting.Comparison})
	if err != nil {
		t.Fatal(err)
	}
	if d := r.Inventory["Assets:Investments"]["FUND-A"].Disposals[0]; d.Cost != 90666 || d.Allocations[0].Lot != "opening" {
		t.Fatalf("single opening lot: %+v", d)
	}
}

func TestOpeningStateRefusesWhatItCannotReplay(t *testing.T) {
	for _, tc := range []struct{ name, policy, opening, want string }{
		{"no entry", gainPolicy, "", "has no acquisition cost"},
		{"quantity", gainPolicy, strings.Replace(fifoOpening, "quantity: 15", "quantity: 16", 1), "quantity differs"},
		{"unknown cost", gainPolicy, `opening_inventory:
  - {account: Assets:Investments, unit: FUND-A, method: fifo, quantity: 15, carrying_value_minor: 170000, acquisition_cost_minor: null}
`, "has no acquisition cost"},
		{"lots", gainPolicy, strings.Replace(fifoOpening, "cost_minor: 120000", "cost_minor: 110000", 1), "do not add up"},
		{"lot date", gainPolicy, strings.Replace(fifoOpening, "2025-06-01", "2026-02-01", 1), "on or before the opening"},
		{"specific", gainPolicy, `opening_inventory:
  - {account: Assets:Investments, unit: FUND-A, method: specific, quantity: 15, acquisition_cost_minor: 170000}
`, "needs lots"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Build(rolledOverInput(t, tc.policy, tc.opening), Selection{Mode: accounting.Comparison})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

// An opening the selected method can't take as it is still calculates, from
// its acquisition cost: a revalued amount is not what the units cost, and
// another method's opening is one pool or lot at its total cost.
func TestOpeningEstimatesFromAcquisitionCost(t *testing.T) {
	revalued := strings.NewReplacer("170000", "150000", "cost_minor: 50000", "cost_minor: 30000").Replace(fifoOpening)
	revalued = strings.Replace(revalued, "carrying_value_minor: 150000", "carrying_value_minor: 170000", 1)
	pool := `opening_inventory:
  - {account: Assets:Investments, unit: FUND-A, method: moving-average, quantity: 15, acquisition_cost_minor: 170000}
`
	for _, tc := range []struct {
		name, method, opening string
		cost                  int64
	}{
		{"revalued", "", revalued, 30000 + 36000},
		{"lots under moving average", "method: moving-average, ", fifoOpening, 96000},
		{"pool under fifo", "method: fifo, ", pool, 90666},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := Build(rolledOverInput(t, "inventory: {params: {"+tc.method+"gain_account: Income:Gain}}\n", tc.opening), Selection{Mode: accounting.Comparison})
			if err != nil {
				t.Fatal(err)
			}
			if got := r.Inventory["Assets:Investments"]["FUND-A"].Disposals[0].Cost; got != tc.cost {
				t.Fatalf("cost %d, want %d", got, tc.cost)
			}
			if !accounting.TrialBalanceReport(r.Journals, nil, r.Horizon, r.Mode).Balanced {
				t.Fatal("the comparison does not balance")
			}
		})
	}
}

// Two opening journals may carry one holding when opening_inventory accounts
// for both.
func TestOpeningJournalsAddUp(t *testing.T) {
	in := rolledOverInput(t, gainPolicy, fifoOpening)
	d, err := booktext.ParseDocument("journals/2026-01/0001-more.md", []byte(fmt.Sprintf(`---
schema_version: 1
date: 2026-01-01
status: posted
tags: [%s]
lines:
  - {account: Assets:Investments, debit: 1000, quantity: 1, unit: FUND-A}
  - {account: Equity:Owner, credit: 1000}
---
`, book.TagOpeningBalance)))
	if err != nil {
		t.Fatal(err)
	}
	in.Journals = append(in.Journals, d)
	if _, err := Build(in, Selection{Mode: accounting.Comparison}); err == nil || !strings.Contains(err.Error(), "quantity differs") {
		t.Fatalf("a second opening journal opening_inventory leaves out: %v", err)
	}
	both := strings.NewReplacer("quantity: 15", "quantity: 16", "170000", "171000", "quantity: 10, cost_minor: 120000", "quantity: 11, cost_minor: 121000").Replace(fifoOpening)
	in.Config = rolledOverInput(t, gainPolicy, both).Config
	r, err := Build(in, Selection{Mode: accounting.Comparison})
	if err != nil || r.Inventory["Assets:Investments"]["FUND-A"].State.Lots[0].Quantity != 8 {
		t.Fatalf("both openings: %+v %v", r.Inventory, err)
	}
}
