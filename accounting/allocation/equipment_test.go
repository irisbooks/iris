package allocation

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/asset"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/reconciliation"
	"github.com/irisbooks/iris/validate"
)

func equipmentScenario(t *testing.T) (allocationBook, allocationBook, book.Asset) {
	t.Helper()
	business, personal := loadScenarioBook(t, "mixed-equipment", "business", 4), loadScenarioBook(t, "mixed-equipment", "personal", 2)
	a, err := book.ParseAssetFile(filepath.Join(business.root, "assets/2026/equipment.md"), business.config.Scale)
	if err != nil || len(validate.StructuralAssetIssues(a, 0)) != 0 {
		t.Fatal("invalid equipment fixture", a, err)
	}
	return business, personal, a
}

// Exercise the actual report builders, not just the final bank/net-profit pair.
func equipmentFailures(business, personal allocationBook, a book.Asset) []string {
	var failures []string
	end := fixtureDate("2026-12-31")
	if a.AcquisitionCost != 240049 {
		failures = append(failures, "original acquisition basis changed")
	}
	schedule, err := asset.ComputeSchedule(a)
	if err != nil {
		return append(failures, err.Error())
	}
	var gross int64
	for _, entry := range schedule.Entries {
		if !entry.Period.Before(fixtureDate("2026-01-01")) && !entry.Period.After(end) {
			gross += entry.Amount
		}
	}
	carrying, err := asset.BookValue(a, end)
	if err != nil || gross != 40008 || carrying != 200041 {
		failures = append(failures, "gross schedule/carrying value changed")
	}
	for _, check := range []struct {
		account string
		want    int64
	}{
		{"Assets:Bank", 259951}, {"Assets:Equipment", 240049}, {"Assets:AccumulatedDepreciation", -40008},
	} {
		if got := accounting.AccountBalance(business.journals, check.account, time.Time{}, end).Signed(); got != check.want {
			failures = append(failures, fmt.Sprintf("%s balance %d != %d", check.account, got, check.want))
		}
	}
	if got := accounting.AccountBalance(personal.journals, "Assets:Bank", time.Time{}, end).Signed(); got != 100000 {
		failures = append(failures, "private-use entry changed personal cash")
	}
	combined := append(append([]book.Journal{}, business.journals...), personal.journals...)
	accounts := append(append([]book.Account{}, business.accounts...), personal.accounts...)
	all := accounting.ProfitAndLoss(combined, accounts, fixtureDate("2026-01-01"), end)
	b := accounting.ProfitAndLoss(business.journals, business.accounts, fixtureDate("2026-01-01"), end)
	p := accounting.ProfitAndLoss(personal.journals, personal.accounts, fixtureDate("2026-01-01"), end)
	if b.TotalExpense != 24004 || p.TotalExpense != 16004 || all.TotalExpense != 40008 || all.TotalIncome != 0 || all.Net != -40008 {
		failures = append(failures, fmt.Sprintf("expense allocation/double counting: business %d, personal %d, consolidated %d/%d/%d", b.TotalExpense, p.TotalExpense, all.TotalIncome, all.TotalExpense, all.Net))
	}
	bs := accounting.BalanceSheet(business.journals, business.accounts, end)
	ps := accounting.BalanceSheet(personal.journals, personal.accounts, end)
	if !bs.Balanced || !ps.Balanced || bs.TotalAssets != 459992 || ps.TotalAssets != 100000 || bs.TotalAssets+ps.TotalAssets != 559992 {
		failures = append(failures, "balance sheets lost original asset/owner-use economics")
	}
	return failures
}

func TestCompleteMixedEquipmentAllocation(t *testing.T) {
	business, personal, a := equipmentScenario(t)
	// One annual split of the gross charge: floor(40,008 × 3/5) business, the
	// remainder private. Flooring each 5,001 month would give 24,000 instead.
	if business, private := int64(40008)*3/5, int64(40008)-int64(40008)*3/5; business != 24004 || private != 16004 {
		t.Fatal("documented annual split drifted", business, private)
	}
	if failures := equipmentFailures(business, personal, a); len(failures) != 0 {
		t.Fatal(failures)
	}
	assetBytes, _ := os.ReadFile(filepath.Join(business.root, "assets/2026/equipment.md"))
	for _, data := range []allocationBook{business, personal} {
		observed, err := reconciliation.ReadBook(data.root)
		if err != nil || !observed.OK {
			t.Fatal("full acquisition/cash did not reconcile", observed, err)
		}
		for path, want := range map[string][]string{
			"raw/gross-depreciation.csv": {"2026-05-01", "2026-12-31", "40008", "200041", book.ContentSha("assets/2026/equipment.md", assetBytes)},
			"raw/use.csv":                {"equipment-2026", "2026-05-01", "2026-12-31", "3", "5", "floor"},
		} {
			raw, err := os.ReadFile(filepath.Join(data.root, path))
			if err != nil {
				t.Fatal(err)
			}
			rows, err := csv.NewReader(strings.NewReader(string(raw))).ReadAll()
			if err != nil || len(rows) != 2 || strings.Join(rows[1], ",") != strings.Join(want, ",") {
				t.Fatal("retained source differs from the native asset schedule or the recorded basis", path, rows, err)
			}
		}
		note, err := os.ReadFile(filepath.Join(data.root, "notes/equipment-allocation.md"))
		if err != nil || !strings.Contains(string(note), "24,004") || !strings.Contains(string(note), "16,004") {
			t.Fatal("the note lost the recorded split", err)
		}
	}
	// The gross purchase and retained source cost are independently checked.
	raw, _ := os.ReadFile(filepath.Join(business.root, "raw/purchase.csv"))
	rows, err := csv.NewReader(strings.NewReader(string(raw))).ReadAll()
	if err != nil || len(rows) != 2 || rows[1][2] != fmt.Sprint(a.AcquisitionCost) || rows[1][3] != business.config.Currency {
		t.Fatal("asset basis differs from original invoice", rows, err)
	}
	br := business.pairs["journals/2026-12/2026-12-31-private-use.md"]
	pr := personal.pairs["journals/2026-12/2026-12-31-equipment-use.md"]
	if br.Book != personal.config.BookID || pr.Book != business.config.BookID || br.Journal != "journals/2026-12/2026-12-31-equipment-use.md" || pr.Journal != "journals/2026-12/2026-12-31-private-use.md" {
		t.Fatal("private-use counterpart references are not reciprocal", br, pr)
	}
}

func TestMixedEquipmentControlsCatchRepeatedExpenseAndReducedBasis(t *testing.T) {
	for _, control := range []string{"preallocated basis", "expense purchase and depreciate", "repeat private reclassification"} {
		t.Run(control, func(t *testing.T) {
			business, personal, a := equipmentScenario(t)
			switch control {
			case "preallocated basis":
				a.AcquisitionCost = 144029 // First applying 3/5 is not this full-basis pattern.
				if len(validate.StructuralAssetIssues(a, 0)) != 0 {
					t.Fatal("control must remain structurally valid")
				}
			case "expense purchase and depreciate":
				for i := range business.journals {
					if strings.HasSuffix(business.journals[i].FilePath, "-equipment.md") {
						business.journals[i].Lines[0].Account = "Expenses:AcquisitionError"
					}
				}
			case "repeat private reclassification":
				for _, entry := range business.journals {
					if strings.HasSuffix(entry.FilePath, "-private-use.md") {
						entry.FilePath = "journals/2026-12/duplicate.md"
						business.journals = append(business.journals, entry)
						break
					}
				}
			}
			for _, j := range business.journals {
				if issues := accounting.ValidateJournal(j, business.chart); len(issues) != 0 {
					t.Fatal("control must remain balanced", issues)
				}
			}
			if failures := equipmentFailures(business, personal, a); len(failures) == 0 {
				t.Fatal("wrong mixed-use treatment escaped complete acceptance")
			}
			observed, err := reconciliation.CheckBalanceAssertions(business.config, business.chart, business.journals, business.assertions, business.evidence)
			if err != nil {
				t.Fatal(err)
			}
			for _, result := range observed {
				if !result.OK {
					t.Fatal("control should preserve bank reconciliation while corrupting asset/expense treatment", result)
				}
			}
		})
	}
}
