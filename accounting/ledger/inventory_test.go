package ledger

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
)

func inventoryInput(t *testing.T, method, otherAccount string, journals ...string) Inputs {
	t.Helper()
	config := fmt.Sprintf(`schema_version: 1
name: Inventory comparisons
region: JP
currency: JPY
fiscal_year: 2026
fiscal_start_month: 1
units: [{symbol: FUND-A, scale: 0}, {symbol: FUND-B, scale: 0}]
inventory:
  params:
    method: %s
    accounts: {exact: [Assets:Investments, %s]}
    gain_account: Income:Gain
`, method, otherAccount)
	d, err := booktext.ParseDocument(book.FileBook, []byte(config))
	if err != nil {
		t.Fatal(err)
	}
	in := Inputs{Config: d}
	for i, text := range journals {
		d, err := booktext.ParseDocument(fmt.Sprintf("journals/%02d.md", i), []byte(text))
		if err != nil {
			t.Fatal(err)
		}
		in.Journals = append(in.Journals, d)
	}
	return in
}

func TestMultipleCommodityTradesUseRecordedCostDifferences(t *testing.T) {
	for _, otherAccount := range []string{"Assets:Investments", "Assets:Other"} {
		t.Run(otherAccount, func(t *testing.T) {
			in := inventoryInput(t, "moving-average", otherAccount,
				fmt.Sprintf(`---
schema_version: 1
date: 2026-01-01
status: posted
lines:
  - {account: Assets:Investments, debit: 100000, quantity: 10, unit: FUND-A}
  - {account: %s, debit: 120000, quantity: 4, unit: FUND-B}
  - {account: Assets:Bank, credit: 220000}
---
`, otherAccount), fmt.Sprintf(`---
schema_version: 1
date: 2026-06-01
status: posted
lines:
  - {account: Assets:Investments, debit: 200000, quantity: 10, unit: FUND-A}
  - {account: %s, debit: 140000, quantity: 4, unit: FUND-B}
  - {account: Assets:Bank, credit: 340000}
---
`, otherAccount), fmt.Sprintf(`---
schema_version: 1
date: 2026-12-01
status: posted
lines:
  - {account: Assets:Bank, debit: 199000, memo: net settlement}
  - {account: Expenses:Fees, debit: 1000}
  - {account: Assets:Investments, credit: 50000, quantity: 5, unit: FUND-A, lot: recorded-a, memo: first sale}
  - {account: %s, credit: 60000, quantity: 2, unit: FUND-B, lot: recorded-b}
  - {account: Income:Gain, credit: 90000, memo: recorded aggregate gain}
---
`, otherAccount))
			before := make([]*yaml.Node, len(in.Journals))
			for i, d := range in.Journals {
				before[i] = d.Root()
			}
			r, err := Build(in, Selection{Mode: accounting.Comparison})
			if err != nil {
				t.Fatal(err)
			}
			if r.Inventory["Assets:Investments"]["FUND-A"].Disposals[0].Cost != 75000 || r.Inventory[otherAccount]["FUND-B"].Disposals[0].Cost != 65000 {
				t.Fatal(r.Inventory)
			}
			sale := r.Journals[2]
			gain := accounting.AccountLedger([]book.Journal{sale}, "Income:Gain", time.Time{}, r.Horizon, r.Mode)
			if gain.ClosingBalance != 60000 || gain.ClosingBalanceSide != book.SideCredit || accounting.ProfitAndLoss([]book.Journal{sale}, nil, time.Time{}, r.Horizon, r.Mode).Net != 59000 {
				t.Fatalf("incorrect aggregate gain: %+v", sale)
			}
			if sale.Status != book.StatusDraft || sale.Lines[0].Debit != 199000 || sale.Lines[0].Memo != "net settlement" || sale.Lines[1].Debit != 1000 {
				t.Fatalf("source cash/fees or approval changed: %+v", sale)
			}
			if !accounting.TrialBalanceReport(r.Journals, nil, r.Horizon, r.Mode).Balanced {
				t.Fatal("selected ledger does not balance")
			}
			for i, d := range in.Journals {
				if !reflect.DeepEqual(before[i], d.Root()) {
					t.Fatal("source changed")
				}
			}
			// Input enumeration order does not change replay or its results.
			in.Journals[0], in.Journals[2] = in.Journals[2], in.Journals[0]
			again, err := Build(in, Selection{Mode: accounting.Comparison})
			if err != nil || !reflect.DeepEqual(r.Inventory, again.Inventory) {
				t.Fatalf("enumeration order changed cost: %v", err)
			}
		})
	}
}

func TestOmittedMethodCalculatesFIFOCostAndGain(t *testing.T) {
	in := inventoryInput(t, "", "Assets:Other", `---
schema_version: 1
date: 2026-01-01
status: posted
lines:
  - {account: Assets:Investments, debit: 100000, quantity: 10, unit: FUND-A}
  - {account: Assets:Bank, credit: 100000}
---
`, `---
schema_version: 1
date: 2026-02-01
status: posted
lines:
  - {account: Assets:Investments, debit: 200000, quantity: 10, unit: FUND-A}
  - {account: Assets:Bank, credit: 200000}
---
`, `---
schema_version: 1
date: 2026-03-01
status: posted
lines:
  - {account: Assets:Investments, credit: 120000, quantity: 5, unit: FUND-A}
  - {account: Assets:Bank, debit: 120000}
---
`)
	var err error
	in.Config, err = in.Config.Edit("", []byte("inventory: {params: {accounts: null}}"), in.Config.Hash())
	if err != nil {
		t.Fatal(err)
	}
	r, err := Build(in, Selection{Mode: accounting.Comparison})
	if err != nil {
		t.Fatal(err)
	}
	state := r.Inventory["Assets:Investments"]["FUND-A"]
	if state.Method != "fifo" || state.Disposals[0].Cost != 50000 {
		t.Fatalf("wrong default: %+v", state)
	}
	if got := accounting.ProfitAndLoss(r.Journals, nil, time.Time{}, r.Horizon, r.Mode).Net; got != 70000 {
		t.Fatalf("gain=%d", got)
	}
	if !accounting.TrialBalanceReport(r.Journals, nil, r.Horizon, r.Mode).Balanced || r.Journals[2].Status != book.StatusDraft {
		t.Fatal("calculated sale must balance and remain unapproved")
	}
	// Without a gain destination, replay must not invent an account.
	in.Config, err = in.Config.Edit("", []byte("inventory: null"), in.Config.Hash())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Build(in, Selection{Mode: accounting.Comparison}); err == nil || !strings.Contains(err.Error(), "gain_account") {
		t.Fatalf("missing gain destination: %v", err)
	}
	// A sale already recorded at FIFO cost needs no policy or gain correction.
	sale := in.Journals[2]
	in.Journals[2], err = sale.Edit("", []byte("lines: [{account: Assets:Investments, credit: 50000, quantity: 5, unit: FUND-A}, {account: Assets:Bank, debit: 120000}, {account: Income:Gain, credit: 70000}]"), sale.Hash())
	if err != nil {
		t.Fatal(err)
	}
	r, err = Build(in, Selection{Mode: accounting.Comparison})
	if err != nil || r.Inventory["Assets:Investments"]["FUND-A"].Disposals[0].Cost != 50000 {
		t.Fatalf("default replay without policy: %v", err)
	}
	in.Config, err = in.Config.Edit("", []byte("inventory: {params: {gain_account: Assets:Investments}}"), in.Config.Hash())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Build(in, Selection{Mode: accounting.Comparison}); err == nil || !strings.Contains(err.Error(), "differ") {
		t.Fatalf("gain destination overlaps inferred inventory: %v", err)
	}
}

func TestMultipleSameDayTradesRetainSourceLineOrder(t *testing.T) {
	in := inventoryInput(t, "moving-average", "Assets:Other", `---
schema_version: 1
date: 2026-01-01
status: posted
lines:
  - {account: Assets:Investments, debit: 100000, quantity: 10, unit: FUND-A}
  - {account: Assets:Investments, credit: 20000, quantity: 2, unit: FUND-A}
  - {account: Assets:Investments, debit: 200000, quantity: 10, unit: FUND-A}
  - {account: Assets:Investments, credit: 30000, quantity: 3, unit: FUND-A}
  - {account: Assets:Bank, credit: 220000}
  - {account: Income:Gain, credit: 30000}
---
`)
	r, err := Build(in, Selection{Mode: accounting.Comparison})
	if err != nil {
		t.Fatal(err)
	}
	state := r.Inventory["Assets:Investments"]["FUND-A"]
	if len(state.Disposals) != 2 || state.Disposals[0].Cost != 20000 || state.Disposals[1].Cost != 46666 || state.State.Pool.Quantity != 15 || state.State.Pool.Cost != 233334 {
		t.Fatalf("incorrect execution order or remaining state: %+v", state)
	}
	if accounting.ProfitAndLoss(r.Journals, nil, time.Time{}, r.Horizon, r.Mode).Net != 13334 {
		t.Fatal("gain does not reconcile to cost correction")
	}
}

func TestComparisonCannotChangeSourceMovements(t *testing.T) {
	for _, lines := range []string{
		"[{account: Assets:Bank, debit: 120001}, {account: Assets:Investments, credit: 50000, quantity: 5, unit: FUND-A}, {account: Income:Gain, credit: 70001}]",
		"[{account: Assets:Bank, debit: 120000}, {account: Assets:Investments, credit: 50000, quantity: 6, unit: FUND-A}, {account: Income:Gain, credit: 70000}]",
	} {
		in := fixture(t)
		for i, d := range in.Journals {
			if strings.HasSuffix(d.Path, "sale.md") {
				var err error
				in.Journals[i], err = d.Edit("tax", []byte("lines: "+lines), d.Hash())
				if err != nil {
					t.Fatal(err)
				}
			}
		}
		if _, err := Build(in, Selection{Views: []string{"tax"}, Mode: accounting.Comparison}); err == nil {
			t.Fatal("a view changed observed cash or units")
		}
	}
}

func TestSelectedSaleAllocationsAreNotAppliedTwice(t *testing.T) {
	in := fixture(t)
	for i, d := range in.Journals {
		if strings.HasSuffix(d.Path, "sale.md") {
			var err error
			in.Journals[i], err = d.Edit("tax", []byte(`lines:
  - {account: Assets:Bank, debit: 120000}
  - {account: Assets:Investments, credit: 30000, quantity: 2, unit: FUND-A, lot: B}
  - {account: Assets:Investments, credit: 45000, quantity: 3, unit: FUND-A, lot: B}
  - {account: Income:Gain, credit: 45000}
`), d.Hash())
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	r, err := Build(in, Selection{Views: []string{"tax"}, Mode: accounting.Comparison})
	if err != nil {
		t.Fatal(err)
	}
	gain := accounting.AccountLedger(r.Journals, "Income:Gain", time.Time{}, r.Horizon, r.Mode)
	if gain.ClosingBalance != 45000 || gain.ClosingBalanceSide != book.SideCredit || r.Inventory["Assets:Investments"]["FUND-A"].Disposals[0].Cost != 75000 {
		t.Fatalf("resolved costs or recorded lots influenced the source replay: %+v", gain)
	}
}

func TestGainCorrectionsPreserveSignAndAmbiguousBreakdowns(t *testing.T) {
	for _, tc := range []struct {
		name       string
		lines      []book.JournalLine
		correction int64
		want       int64
		count      int
	}{
		{"gain to loss", []book.JournalLine{{Account: "Gain", Credit: 10}}, -25, -15, 1},
		{"loss to gain", []book.JournalLine{{Account: "Gain", Debit: 10}}, 25, 15, 1},
		{"zero", []book.JournalLine{{Account: "Gain", Credit: 10}}, -10, 0, 0},
		{"no gain line", nil, 10, 10, 1},
		{"aggregate correction", []book.JournalLine{{Account: "Gain", Credit: 10, Memo: "A"}, {Account: "Gain", Credit: 20, Memo: "B"}}, -5, 25, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines, err := correctGain(tc.lines, "Gain", tc.correction)
			if err != nil {
				t.Fatal(err)
			}
			var net int64
			for _, l := range lines {
				net += l.Credit - l.Debit
			}
			if net != tc.want || len(lines) != tc.count {
				t.Fatal(lines)
			}
			if tc.count == 3 && (lines[0].Memo != "A" || lines[1].Memo != "B") {
				t.Fatal("invented a correction allocation between executions")
			}
		})
	}
	if _, err := correctGain([]book.JournalLine{{Account: "Gain", Credit: math.MaxInt64}}, "Gain", 1); err == nil {
		t.Fatal("gain overflow accepted")
	}
}

// B2's repro: a moving average buys 10 for 1000 and 10 for 3000 and sells 10
// on one day. A day's movements are calculated in file-name order, so a
// number after the date puts the sale between the purchases (cost 1000) or
// after both (2000); the payee part of the names takes no part.
func TestSameDayCostFollowsNumberedNames(t *testing.T) {
	entry := func(lines string) string {
		return "---\nschema_version: 1\ndate: 2026-03-02\nstatus: posted\nlines:\n" + lines + "---\n"
	}
	buy := func(amount int) string {
		return fmt.Sprintf("  - {account: Assets:Investments, debit: %d, quantity: 10, unit: FUND-A}\n  - {account: Assets:Bank, credit: %d}\n", amount, amount)
	}
	sell := "  - {account: Assets:Investments, credit: 1500, quantity: 10, unit: FUND-A}\n  - {account: Assets:Bank, debit: 2500}\n  - {account: Income:Gain, credit: 1000}\n"
	cost := func(sale string) int64 {
		t.Helper()
		in := inventoryInput(t, "moving-average", "Assets:Other")
		for path, text := range map[string]string{
			"journals/2026-03/2026-03-02-01-zeta-01.md":  entry(buy(1000)),
			"journals/2026-03/2026-03-02-03-alpha-01.md": entry(buy(3000)),
			sale: entry(sell),
		} {
			d, err := booktext.ParseDocument(path, []byte(text))
			if err != nil {
				t.Fatal(err)
			}
			in.Journals = append(in.Journals, d)
		}
		r, err := Build(in, Selection{Mode: accounting.Comparison})
		if err != nil {
			t.Fatal(err)
		}
		return r.Inventory["Assets:Investments"]["FUND-A"].Disposals[0].Cost
	}
	for sale, want := range map[string]int64{
		"journals/2026-03/2026-03-02-02-broker-01.md": 1000,
		"journals/2026-03/2026-03-02-02-aaa-01.md":    1000,
		"journals/2026-03/2026-03-02-02-zzz-01.md":    1000,
		"journals/2026-03/2026-03-02-04-aaa-01.md":    2000,
	} {
		if got := cost(sale); got != want {
			t.Errorf("%s: cost %d, want %d", sale, got, want)
		}
	}
}
