package allocation

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/reconciliation"
)

func homeOfficeFailures(business, personal allocationBook) []string {
	var failures []string
	for _, item := range []struct {
		data                         allocationBook
		bank, expense, bankUnsettled int64
		clearing                     string
		sign                         int64
	}{
		{business, 9167, 5833, 12500, "Liabilities:PersonalClearing", -1},
		{personal, 90831, 14169, 87498, "Assets:BusinessClearing", 1},
	} {
		for _, check := range []struct {
			account, date string
			want          int64
		}{
			{"Assets:Bank", "2026-04-19", item.bankUnsettled},
			{"Assets:Bank", "2026-04-30", item.bank},
			{item.clearing, "2026-04-19", item.sign * 3333},
			{item.clearing, "2026-04-30", 0},
		} {
			got := accounting.AccountBalance(item.data.journals, check.account, time.Time{}, fixtureDate(check.date)).Signed()
			if got != check.want {
				failures = append(failures, fmt.Sprintf("%s %s at %s: %d != %d", item.data.config.BookID, check.account, check.date, got, check.want))
			}
		}
		pl := accounting.ProfitAndLoss(item.data.journals, item.data.accounts, fixtureDate("2026-01-01"), fixtureDate("2026-04-30"))
		bs := accounting.BalanceSheet(item.data.journals, item.data.accounts, fixtureDate("2026-04-30"))
		if pl.TotalIncome != 0 || pl.TotalExpense != item.expense || pl.Net != -item.expense || !bs.Balanced || bs.TotalAssets != item.bank {
			failures = append(failures, fmt.Sprintf("%s wrong income/expense/assets: %d/%d/%d", item.data.config.BookID, pl.TotalIncome, pl.TotalExpense, bs.TotalAssets))
		}
	}
	return failures
}

func TestCompleteHomeOfficeDatedBasisUpdate(t *testing.T) {
	business, personal := loadScenarioBook(t, "home-office-basis", "business", 6), loadScenarioBook(t, "home-office-basis", "personal", 6)
	checkScenarioPairs(t, business, personal)
	if failures := homeOfficeFailures(business, personal); len(failures) != 0 {
		t.Fatal(failures)
	}
	for _, data := range []allocationBook{business, personal} {
		name := filepath.Base(data.root)
		original := filepath.Join("testdata/dual-books", name)
		err := filepath.WalkDir(original, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(original, path)
			if filepath.ToSlash(rel) == book.FileBalanceAssertions {
				return nil // New observations append; the original four are checked below.
			}
			before, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			after, err := os.ReadFile(filepath.Join(data.root, rel))
			if err != nil || string(before) != string(after) {
				return fmt.Errorf("dated update rewrote prior source %s: %v", rel, err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		old, err := book.ParseBalanceAssertionsFile(filepath.Join(original, book.FileBalanceAssertions))
		if err != nil || len(data.assertions.Assertions) != 8 || !reflect.DeepEqual(old.Assertions, data.assertions.Assertions[:4]) {
			t.Fatal("old observations were not retained", err)
		}
		observed, err := reconciliation.ReadBook(data.root)
		if err != nil || !observed.OK || len(observed.Results) != 8 {
			t.Fatal("old and new balances do not reconcile", observed, err)
		}
		// Each month's charge is split by the basis in force on its dates:
		// floor(10,001 × 1/4) = 2,500 in January, floor(10,001 × 1/3) = 3,333
		// in April, the private share being the remainder.
		for _, month := range []struct {
			note, charge, basis   string
			wantCharge, wantBasis string
			business, private     string
		}{
			{"notes/allocation-january.md", "raw/rent.csv", "raw/area.csv", "2026-01-01,2026-01-31,January rent,10001,JPY", "home-office-q1,2026-01-01,2026-03-31,1,4,floor", "2,500", "7,501"},
			{"notes/allocation-april.md", "raw/rent-april.csv", "raw/area-april.csv", "2026-04-01,2026-04-30,Synthetic landlord,10001,JPY", "home-office-april,2026-04-01,2026-12-31,1,3,floor", "3,333", "6,668"},
		} {
			note, err := os.ReadFile(filepath.Join(data.root, month.note))
			if err != nil || !strings.Contains(string(note), month.business) || !strings.Contains(string(note), month.private) {
				t.Fatal("the note lost the recorded split", month.note, err)
			}
			for path, want := range map[string]string{month.charge: month.wantCharge, month.basis: month.wantBasis} {
				source, err := os.ReadFile(filepath.Join(data.root, path))
				if err != nil {
					t.Fatal(err)
				}
				rows, err := csv.NewReader(strings.NewReader(string(source))).ReadAll()
				if err != nil || len(rows) != 2 || strings.Join(rows[1], ",") != want {
					t.Fatal("charge or basis differs from the dated source", path, rows, err)
				}
			}
		}
	}
}

func TestHomeOfficeControlsRejectRetroactiveReallocation(t *testing.T) {
	// Apply April's shares to January while retaining both bank movements and
	// double entry. The old evidence/clearing and separate expense totals catch it.
	business, personal := loadScenarioBook(t, "home-office-basis", "business", 6), loadScenarioBook(t, "home-office-basis", "personal", 6)
	for _, data := range []*allocationBook{&business, &personal} {
		for i := range data.journals {
			j := &data.journals[i]
			if j.FilePath != "journals/2026-01/2026-01-10-rent.md" {
				continue
			}
			for n := range j.Lines {
				line := &j.Lines[n]
				if line.Debit == 2500 {
					line.Debit = 3333
				}
				if line.Credit == 2500 {
					line.Credit = 3333
				}
				if line.Debit == 7501 {
					line.Debit = 6668
				}
			}
			if issues := accounting.ValidateJournal(*j, data.chart); len(issues) != 0 {
				t.Fatal("retroactive control must remain balanced", issues)
			}
		}
		results, err := reconciliation.CheckBalanceAssertions(data.config, data.chart, data.journals, data.assertions, data.evidence)
		if err != nil {
			t.Fatal(err)
		}
		mismatch := false
		for _, result := range results {
			if result.Account == "Assets:Bank" && !result.OK {
				t.Fatal("retroactive allocation must retain full bank movements", result)
			}
			mismatch = mismatch || !result.OK
		}
		if !mismatch {
			t.Fatal("retroactive allocation escaped dated clearing checks")
		}
	}
	if failures := homeOfficeFailures(business, personal); len(failures) == 0 {
		t.Fatal("retroactive shares escaped per-Book expense checks")
	}
}
