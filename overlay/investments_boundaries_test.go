package overlay

import (
	"errors"
	"math/big"
	"strings"
	"testing"

	"github.com/irisbooks/iris/accounting/autocomplete"
	"github.com/irisbooks/iris/book"
)

func TestRSUOverlayValuationAgainstRationalOracle(t *testing.T) {
	o, _ := investmentPackages(t)
	cfg, _ := investmentBook(t)
	pow := func(scale int) int64 {
		value := int64(1)
		for range scale {
			value *= 10
		}
		return value
	}
	for ps := 0; ps <= 8; ps++ {
		for fs := 0; fs <= 8; fs++ {
			// Scales exercise fractional price and FX terms without losing the
			// fractional USD amount before final whole-JPY rounding.
			price, fx := int64(100)*pow(ps)+pow(ps)/3, int64(150)*pow(fs)+pow(fs)/7
			for _, rounding := range []string{"truncate", "half-up"} {
				p := map[string]any{"scope_confirmed": true, "quantity": int64(12345), "price_coefficient": price, "price_scale": int64(ps), "fx_coefficient": fx, "fx_scale": int64(fs), "rounding": rounding}
				num := new(big.Int).Mul(big.NewInt(12345), big.NewInt(price))
				num.Mul(num, big.NewInt(fx))
				den := new(big.Int).Mul(big.NewInt(pow(ps)), big.NewInt(pow(fs)))
				want, rem := new(big.Int), new(big.Int)
				want.QuoRem(num, den, rem)
				if rounding == "half-up" && rem.Mul(rem, big.NewInt(2)).Cmp(den) >= 0 {
					want.Add(want, big.NewInt(1))
				}
				got, err := o.RunRecipe("jp-rsu.vesting-value", p, RunContext{Book: cfg})
				if err != nil || got.Figures["gross_jpy"] != want.Int64() {
					t.Fatalf("scales %d/%d %s: %+v %v; want %s", ps, fs, rounding, got, err, want)
				}
			}
		}
	}
}

func TestInvestmentPolicyBoundariesAndRefusals(t *testing.T) {
	o, _ := investmentPackages(t)
	cfg, chart := investmentBook(t)
	complete := func(lines string) error {
		_, err := o.AutocompleteJournal(autocomplete.Input{Config: cfg, Chart: chart, Journal: investmentJournal(t, cfg, "journals/vest.md", "2026-05-01", lines)})
		return err
	}
	for name, lines := range map[string]string{
		"bad quantity":         strings.Replace(vestLines, "quantity: 100, quantity_scale", "quantity: 99, quantity_scale", 1),
		"bad rounding":         strings.Replace(vestLines, "rounding: truncate", "rounding: implicit", 1),
		"coefficient overflow": strings.Replace(vestLines, "price_coefficient: 100", "price_coefficient: 9223372036854775807", 1),
		"unsupported scale":    strings.Replace(vestLines, "price_scale: 0", "price_scale: 9", 1),
		"missing evidence":     strings.Replace(vestLines, "payer: Amazon.com Inc.,", "", 1),
		"future FX":            strings.Replace(vestLines, "fx_date: '2026-05-01'", "fx_date: '2026-05-02'", 1),
		"recognition date":     strings.Replace(vestLines, "recognition_date: '2026-05-01'", "recognition_date: '2026-05-02'", 1),
		"recorded amount":      strings.Replace(vestLines, "debit: null", "debit: 1400000", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if err := complete(lines); err == nil {
				t.Fatal("accepted unsupported layer facts")
			}
		})
	}
	// Salary must stand alone without activating securities/currency policies.
	single, err := Load(o.fsys, "jp-rsu")
	if err != nil {
		t.Fatal(err)
	}
	j := investmentJournal(t, cfg, "journals/vest.md", "2026-05-01", vestLines)
	proposal, err := single.AutocompleteJournal(autocomplete.Input{Config: cfg, Chart: chart, Journal: j})
	if err != nil {
		t.Fatal(err)
	}
	j = proposal.Result.Journal
	j.Status = book.StatusPosted
	params := map[string]any{"scope_confirmed": true, "income_account": "Income:RSU", "from": "2026-01-01", "to": "2026-12-31"}
	if result, err := single.RunRecipe("jp-rsu.salary", params, RunContext{Book: cfg, Journals: []book.Journal{j}}); err != nil || result.Figures["additional_salary_receipts"] != int64(1500000) {
		t.Fatal(result, err)
	}
	params["from"] = "2026-02-01"
	if _, err := single.RunRecipe("jp-rsu.salary", params, RunContext{Book: cfg, Journals: []book.Journal{j}}); err == nil {
		t.Fatal("partial salary accepted")
	}
	params["from"] = "2026-01-01"
	duplicate := j
	duplicate.FilePath = "journals/duplicate.md"
	if _, err := single.RunRecipe("jp-rsu.salary", params, RunContext{Book: cfg, Journals: []book.Journal{j, duplicate}}); err == nil {
		t.Fatal("duplicate recognition accepted")
	}
	missing := j
	missing.Lines = append([]book.JournalLine(nil), j.Lines...)
	missing.Lines[0].Extra = nil
	if _, err := single.RunRecipe("jp-rsu.salary", params, RunContext{Book: cfg, Journals: []book.Journal{missing}}); err == nil {
		t.Fatal("income without evidence silently omitted")
	}
	// Arbitrary interpretation facts cannot smuggle lifecycle into replay.
	if _, err := decodeInventoryPolicy("x.y", &Overlay{ID: "x", Version: "1"}, map[string]any{"method": "moving-average", "accounts": []any{"Assets:AMZN"}, "commodities": []any{"AMZN"}, "facts": map[string]any{"approval_status": "posted"}}, cfg, nil); !errors.Is(err, ErrIncompatibleBindings) {
		t.Fatal("workflow in policy facts accepted")
	}
	// Recipe, completion and annual continuation must share the same limits
	// before replay/hash allocation, including host paths without a recipe.
	huge := j
	huge.Body = strings.Repeat("x", book.MaxExtraJSONBytes+1)
	if _, err := o.InventoryOpenings(cfg, []book.Journal{huge}); err == nil || !strings.Contains(err.Error(), "bounds") {
		t.Fatal("rollover bypassed source limits", err)
	}
	sale := investmentJournal(t, cfg, "journals/sale.md", "2026-06-01", "\n  - {account: 'Assets:AMZN', credit: null, quantity: 1, unit: AMZN}\n  - {account: 'Assets:JPY', debit: 20000}\n")
	if _, err := o.AutocompleteJournal(autocomplete.Input{Config: cfg, Chart: chart, Journal: sale, Journals: []book.Journal{huge}}); err == nil || !strings.Contains(err.Error(), "bounds") {
		t.Fatal("completion bypassed source limits", err)
	}
}
