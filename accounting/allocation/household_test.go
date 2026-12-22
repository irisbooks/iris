package allocation

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/reconciliation"
)

func checkScenarioPairs(t *testing.T, books ...allocationBook) {
	t.Helper()
	all := map[string]allocationBook{}
	for _, data := range books {
		all[data.config.BookID] = data
	}
	for _, data := range books {
		for _, entry := range data.journals {
			if entry.HasTag(book.TagOpeningBalance) {
				continue
			}
			ref := data.pairs[entry.FilePath]
			other, exists := all[ref.Book]
			if !exists || ref.Book == data.config.BookID || !strings.HasPrefix(ref.Allocation, "notes/") {
				t.Fatal("missing counterpart Book or retained note", data.root, entry.FilePath, ref)
			}
			if _, err := os.ReadFile(filepath.Join(data.root, ref.Allocation)); err != nil {
				t.Fatal(err)
			}
			reverse, exists := other.pairs[ref.Journal]
			if !exists || reverse.Book != data.config.BookID || reverse.Journal != entry.FilePath || reverse.Allocation != ref.Allocation {
				t.Fatal("non-reciprocal entry/note reference", entry.FilePath, ref, reverse)
			}
		}
	}
}

func householdFailures(ari, kei allocationBook) []string {
	var failures []string
	for _, item := range []struct {
		data        allocationBook
		banks       [4]int64
		deposit     int64
		expense     int64
		initialDebt string
		refundDebt  string
		debtSign    int64
	}{
		{ari, [4]int64{140000, 160000, 214000, 196000}, 40000, 4000, "Assets:KeiReceivable", "Liabilities:KeiPayable", 1},
		{kei, [4]int64{100000, 80000, 80000, 98000}, 20000, 2000, "Liabilities:AriPayable", "Assets:AriReceivable", -1},
	} {
		balance := func(account, date string, want int64) {
			got := accounting.AccountBalance(item.data.journals, account, time.Time{}, fixtureDate(date)).Signed()
			if got != want {
				failures = append(failures, fmt.Sprintf("%s %s at %s: %d != %d", item.data.config.BookID, account, date, got, want))
			}
		}
		for i, date := range []string{"2026-05-02", "2026-05-04", "2026-12-29", "2026-12-31"} {
			balance("Assets:Bank", date, item.banks[i])
			bs := accounting.BalanceSheet(item.data.journals, item.data.accounts, fixtureDate(date))
			if !bs.Balanced {
				failures = append(failures, "household balance sheet does not balance")
			}
		}
		balance("Assets:RefundableDeposit", "2026-05-02", item.deposit)
		balance("Assets:RefundableDeposit", "2026-12-29", 0)
		balance(item.initialDebt, "2026-05-02", 20000*item.debtSign)
		balance(item.initialDebt, "2026-05-04", 0)
		balance(item.initialDebt, "2026-12-31", 0)
		balance(item.refundDebt, "2026-12-29", -18000*item.debtSign)
		balance(item.refundDebt, "2026-12-31", 0)
		for _, end := range []string{"2026-05-04", "2026-12-31"} {
			pl := accounting.ProfitAndLoss(item.data.journals, item.data.accounts, fixtureDate("2026-01-01"), fixtureDate(end))
			want := int64(0)
			if end == "2026-12-31" {
				want = item.expense
			}
			if pl.TotalIncome != 0 || pl.TotalExpense != want || pl.Net != -want {
				failures = append(failures, fmt.Sprintf("%s income/expense/net at %s: %d/%d/%d", item.data.config.BookID, end, pl.TotalIncome, pl.TotalExpense, pl.Net))
			}
		}
	}
	return failures
}

func TestCompleteSharedHouseholdDepositAndAdvances(t *testing.T) {
	ari, kei := loadScenarioBook(t, "shared-household", "ari", 5), loadScenarioBook(t, "shared-household", "kei", 5)
	checkScenarioPairs(t, ari, kei)
	if failures := householdFailures(ari, kei); len(failures) != 0 {
		t.Fatal(failures)
	}
	for _, data := range []allocationBook{ari, kei} {
		observations, err := reconciliation.ReadBook(data.root)
		if err != nil || !observations.OK || len(observations.Results) != 10 {
			t.Fatal("cash/claim/debt observations failed", data.root, observations, err)
		}
		for path, want := range map[string]string{
			"raw/agreement.csv":  "2026-05-01,60000,40000,20000,JPY\n",
			"raw/settlement.csv": "2026-12-28,60000,6000,54000,36000,18000,JPY\n",
		} {
			raw, err := os.ReadFile(filepath.Join(data.root, path))
			if err != nil || !strings.HasSuffix(string(raw), want) || strings.Count(string(raw), "\n") != 2 {
				t.Fatal("original agreement/settlement facts changed", path, err)
			}
			note, err := os.ReadFile(filepath.Join(data.root, "notes/deposit-settlement.md"))
			if err != nil || !strings.Contains(string(note), book.ContentSha(path, raw)) {
				t.Fatal("retained agreement/settlement identity changed", path, err)
			}
		}
	}
	// Separate income/expense and both parties' cash are checked above. Together
	// they prove the 300,000 opening cash lost only the actual 6,000 deduction.
	combined := append(append([]book.Journal{}, ari.journals...), kei.journals...)
	accounts := append(append([]book.Account{}, ari.accounts...), kei.accounts...)
	pl := accounting.ProfitAndLoss(combined, accounts, time.Time{}, fixtureDate("2026-12-31"))
	if pl.TotalIncome != 0 || pl.TotalExpense != 6000 || pl.Net != -6000 || accounting.AccountBalance(combined, "Assets:Bank", time.Time{}, fixtureDate("2026-12-31")).Signed() != 294000 {
		t.Fatal("combined household economics changed", pl)
	}
}

func TestSharedHouseholdControlsRejectBalancedMisclassifications(t *testing.T) {
	for _, control := range []string{"expense deposit", "refund as income", "missing other bank", "premature reimbursement", "duplicate payout"} {
		t.Run(control, func(t *testing.T) {
			ari, kei := loadScenarioBook(t, "shared-household", "ari", 5), loadScenarioBook(t, "shared-household", "kei", 5)
			for i := range ari.journals {
				j := &ari.journals[i]
				if control == "expense deposit" && strings.HasSuffix(j.FilePath, "-deposit.md") {
					j.Lines[0].Account = "Expenses:MoveOut"
				}
				if control == "refund as income" && strings.HasSuffix(j.FilePath, "-refund.md") {
					j.Lines[2].Account = "Income:Other"
				}
				if control == "duplicate payout" && strings.HasSuffix(j.FilePath, "-payout.md") {
					duplicate := *j
					duplicate.FilePath = "journals/2026-12/2026-12-31-duplicate-payout.md"
					duplicate.Date = book.NewDate(2026, time.December, 31)
					ari.journals = append(ari.journals, duplicate)
				}
			}
			for i := range kei.journals {
				j := &kei.journals[i]
				if !strings.HasSuffix(j.FilePath, "-reimbursement.md") {
					continue
				}
				if control == "missing other bank" {
					j.Lines[1].Account = "Equity:Opening"
				}
				if control == "premature reimbursement" {
					j.Date = book.NewDate(2026, time.May, 1)
				}
			}
			for _, data := range []allocationBook{ari, kei} {
				for _, entry := range data.journals {
					if issues := accounting.ValidateJournal(entry, data.chart); len(issues) != 0 {
						t.Fatal("control must remain structurally valid and balanced", issues)
					}
				}
				results, err := reconciliation.CheckBalanceAssertions(data.config, data.chart, data.journals, data.assertions, data.evidence)
				if err != nil {
					t.Fatal(err)
				}
				if control == "expense deposit" || control == "refund as income" {
					for _, result := range results {
						if result.Account == "Assets:Bank" && !result.OK {
							t.Fatal("classification control must preserve bank reconciliation", result)
						}
					}
				}
			}
			if failures := householdFailures(ari, kei); len(failures) == 0 {
				t.Fatal("incorrect household economics escaped acceptance", control)
			}
		})
	}
}
