package allocation

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
	"github.com/irisbooks/iris/reconciliation"
	"gopkg.in/yaml.v3"
)

type allocationBook struct {
	root       string
	config     book.Config
	chart      *accounting.Chart
	accounts   []book.Account
	journals   []book.Journal
	assertions book.BalanceAssertions
	evidence   map[string]string
	pairs      map[string]pairReference
}

type pairReference struct {
	Book       string `yaml:"counterpart_book"`
	Journal    string `yaml:"counterpart_journal"`
	Allocation string `yaml:"allocation_ref"`
}

func loadAllocationBook(t *testing.T, name string) allocationBook {
	return loadScenarioBook(t, "dual-books", name, 4)
}

func loadScenarioBook(t *testing.T, scenario, name string, journalCount int) allocationBook {
	t.Helper()
	root := filepath.Join("testdata", scenario, name)
	cfg, err := book.ParseConfigFile(filepath.Join(root, book.FileBook))
	if err != nil {
		t.Fatal(err)
	}
	source, err := book.ParseChartFile(filepath.Join(root, book.FileChart))
	if err != nil || len(accounting.ValidateChart(source)) != 0 {
		t.Fatal("invalid fixture chart", err)
	}
	chart, err := accounting.NewChart(source)
	if err != nil {
		t.Fatal(err)
	}
	result := allocationBook{root: root, config: cfg, chart: chart, accounts: source.Accounts, evidence: map[string]string{}, pairs: map[string]pairReference{}}
	report, err := book.ValidateBook(root, book.WithJournalValidator(func(j book.Journal, rel string) []book.Issue {
		var issues []book.Issue
		for _, issue := range accounting.ValidateJournal(j, chart) {
			issues = append(issues, issue.In(rel))
		}
		return issues
	}))
	if err != nil || report.Err() {
		t.Fatal("fixture fails ordinary validation", report.Issues, err)
	}
	var paths []string
	err = filepath.WalkDir(filepath.Join(root, book.DirJournals), func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.HasSuffix(path, ".md") {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil || len(paths) != journalCount {
		t.Fatal("unexpected scenario journal count", paths, err)
	}
	for _, path := range paths {
		j, err := book.ParseJournalFile(path, cfg.Scale, cfg.UnitTable())
		if err != nil {
			t.Fatal(err)
		}
		j.FilePath, _ = filepath.Rel(root, path)
		j.FilePath = filepath.ToSlash(j.FilePath)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		fm, _, err := booktext.SplitFrontmatter(booktext.Canonicalize(raw))
		if err != nil {
			t.Fatal(err)
		}
		var pair pairReference
		if err := yaml.Unmarshal(fm, &pair); err != nil {
			t.Fatal(err)
		}
		result.pairs[j.FilePath] = pair
		result.journals = append(result.journals, j)
	}
	result.assertions, err = book.ParseBalanceAssertionsFile(filepath.Join(root, book.FileBalanceAssertions))
	if err != nil {
		t.Fatal(err)
	}
	for _, assertion := range result.assertions.Assertions {
		raw, err := os.ReadFile(filepath.Join(root, assertion.Evidence.Path))
		if err != nil {
			t.Fatal(err)
		}
		result.evidence[assertion.Evidence.Path] = book.ContentSha(assertion.Evidence.Path, raw)
		rows, err := csv.NewReader(strings.NewReader(string(raw))).ReadAll()
		line, lineErr := strconv.Atoi(strings.TrimPrefix(assertion.Evidence.Locator, "L"))
		if err != nil || lineErr != nil || line < 2 || line > len(rows) || rows[line-1][len(rows[0])-1] != assertion.Expected || rows[line-1][0] > assertion.Date.Format("2006-01-02") {
			t.Fatal("observation differs from its physical CSV source", assertion, err)
		}
	}
	return result
}

func fixtureDate(value string) time.Time {
	date, _ := time.Parse("2006-01-02", value)
	return date
}

func dualBookFailures(personal, business allocationBook) []string {
	var failures []string
	for _, in := range []struct {
		data          allocationBook
		bank, expense int64
	}{{personal, 97499, 7501}, {business, 12500, 2500}} {
		if got := accounting.AccountBalance(in.data.journals, "Assets:Bank", time.Time{}, fixtureDate("2026-01-31")).Signed(); got != in.bank {
			failures = append(failures, fmt.Sprintf("%s bank %d != %d", in.data.config.BookID, got, in.bank))
		}
		pl := accounting.ProfitAndLoss(in.data.journals, in.data.accounts, fixtureDate("2026-01-01"), fixtureDate("2026-01-31"))
		if pl.TotalIncome != 0 {
			failures = append(failures, fmt.Sprintf("%s income %d != 0", in.data.config.BookID, pl.TotalIncome))
		}
		if pl.TotalExpense != in.expense {
			failures = append(failures, fmt.Sprintf("%s expense %d != %d", in.data.config.BookID, pl.TotalExpense, in.expense))
		}
		bs := accounting.BalanceSheet(in.data.journals, in.data.accounts, fixtureDate("2026-01-31"))
		if !bs.Balanced {
			failures = append(failures, "balance sheet does not balance")
		}
	}
	combined := append(append([]book.Journal{}, personal.journals...), business.journals...)
	types := map[string]book.AccountType{}
	var accounts []book.Account
	for _, data := range []allocationBook{personal, business} {
		for _, account := range data.accounts {
			if previous, exists := types[account.Path]; exists && previous != account.Type {
				failures = append(failures, "consolidated account classification conflict")
			}
			types[account.Path] = account.Type
		}
		accounts = append(accounts, data.accounts...)
	}
	pl := accounting.ProfitAndLoss(combined, accounts, fixtureDate("2026-01-01"), fixtureDate("2026-01-31"))
	if pl.TotalIncome != 0 || pl.TotalExpense != 10001 || pl.Net != -10001 {
		failures = append(failures, fmt.Sprintf("consolidated income/expense/net %d/%d/%d != 0/10001/-10001", pl.TotalIncome, pl.TotalExpense, pl.Net))
	}
	return failures
}

func TestCompleteDualBookAllocation(t *testing.T) {
	personal, business := loadAllocationBook(t, "personal"), loadAllocationBook(t, "business")
	all := map[string]allocationBook{personal.config.BookID: personal, business.config.BookID: business}
	for _, data := range all {
		check, err := reconciliation.ReadBook(data.root)
		if err != nil || !check.OK || len(check.Results) != 4 {
			t.Fatal("bank/clearing observations do not reconcile", data.root, check, err)
		}
		// floor(10,001 × 1/4) = 2,500 business; the private 7,501 is the remainder.
		for path, want := range map[string]string{
			"raw/rent.csv": "2026-01-01,2026-01-31,January rent,10001,JPY",
			"raw/area.csv": "home-office-q1,2026-01-01,2026-03-31,1,4,floor",
		} {
			raw, err := os.ReadFile(filepath.Join(data.root, path))
			if err != nil {
				t.Fatal(err)
			}
			rows, err := csv.NewReader(strings.NewReader(string(raw))).ReadAll()
			if err != nil || len(rows) != 2 || strings.Join(rows[1], ",") != want {
				t.Fatal("charge or basis differs from its source CSV", path, rows, err)
			}
		}
		note, err := os.ReadFile(filepath.Join(data.root, "notes/allocation-january.md"))
		if err != nil || !strings.Contains(string(note), "2,500") || !strings.Contains(string(note), "7,501") {
			t.Fatal("the note lost the recorded split", err)
		}
		for _, entry := range data.journals {
			if entry.HasTag(book.TagOpeningBalance) {
				continue
			}
			pair := data.pairs[entry.FilePath]
			otherID, otherPath := pair.Book, pair.Journal
			other, exists := all[otherID]
			if !exists || otherID == data.config.BookID || pair.Allocation != "notes/allocation-january.md" {
				t.Fatal("missing/dangling paired Book", entry.FilePath)
			}
			found := false
			for _, counterpart := range other.journals {
				if counterpart.FilePath == otherPath {
					reverse := other.pairs[counterpart.FilePath]
					found = reverse.Book == data.config.BookID && reverse.Journal == entry.FilePath
				}
			}
			if !found {
				t.Fatal("one-sided counterpart reference", data.root, entry.FilePath, otherPath)
			}
		}
	}
	if failures := dualBookFailures(personal, business); len(failures) != 0 {
		t.Fatal(failures)
	}
	pre := fixtureDate("2026-01-19")
	if got := accounting.AccountBalance(personal.journals, "Assets:Bank", time.Time{}, pre).Signed(); got != 89999 {
		t.Fatal("paying bank did not retain the full 10,001 movement", got)
	}
	if got := accounting.AccountBalance(personal.journals, "Assets:BusinessClearing", time.Time{}, pre).Signed(); got != 2500 {
		t.Fatal("missing pre-settlement receivable", got)
	}
	if got := accounting.AccountBalance(business.journals, "Liabilities:PersonalClearing", time.Time{}, pre).Signed(); got != -2500 {
		t.Fatal("missing counterpart liability", got)
	}
	for _, item := range []struct {
		data allocationBook
		path string
	}{{personal, "Assets:BusinessClearing"}, {business, "Liabilities:PersonalClearing"}} {
		if got := accounting.AccountBalance(item.data.journals, item.path, time.Time{}, fixtureDate("2026-01-31")).Signed(); got != 0 {
			t.Fatal("settlement left a clearing balance", item.path, got)
		}
	}
}

func TestDualBookControlsCatchBalancedCashLossAndDoubleCounting(t *testing.T) {
	for _, control := range []string{"truncated bank movement", "reimbursement as income"} {
		t.Run(control, func(t *testing.T) {
			personal, business := loadAllocationBook(t, "personal"), loadAllocationBook(t, "business")
			for i := range personal.journals {
				j := &personal.journals[i]
				if strings.HasSuffix(j.FilePath, "-rent.md") {
					if control == "truncated bank movement" {
						j.Lines = []book.JournalLine{{Account: "Expenses:Rent", Debit: 7501}, {Account: "Assets:Bank", Credit: 7501}}
					} else {
						j.Lines = []book.JournalLine{{Account: "Expenses:Rent", Debit: 10001}, {Account: "Assets:Bank", Credit: 10001}}
					}
				}
				if strings.HasSuffix(j.FilePath, "-settlement.md") && control == "reimbursement as income" {
					j.Lines = []book.JournalLine{{Account: "Assets:Bank", Debit: 2500}, {Account: "Income:Reimbursement", Credit: 2500}}
				}
				if issues := accounting.ValidateJournal(*j, personal.chart); len(issues) != 0 {
					t.Fatal("control must remain natively balanced", issues)
				}
			}
			if failures := dualBookFailures(personal, business); len(failures) == 0 {
				t.Fatal("paired acceptance failed to reject the incorrect books")
			}
			observed, err := reconciliation.CheckBalanceAssertions(personal.config, personal.chart, personal.journals, personal.assertions, personal.evidence)
			if err != nil {
				t.Fatal(err)
			}
			if control == "truncated bank movement" {
				if observed[0].Difference != "2500" || observed[0].OK {
					t.Fatal("dropped business payment escaped bank reconciliation", observed)
				}
			} else {
				for _, result := range observed {
					if result.Account == "Assets:Bank" && !result.OK {
						t.Fatal("income misclassification control should preserve bank balances", result)
					}
				}
				p := accounting.ProfitAndLoss(personal.journals, personal.accounts, time.Time{}, fixtureDate("2026-12-31"))
				b := accounting.ProfitAndLoss(business.journals, business.accounts, time.Time{}, fixtureDate("2026-12-31"))
				if p.Net+b.Net != -10001 || p.TotalIncome+b.TotalIncome != 2500 || p.TotalExpense+b.TotalExpense != 12501 {
					t.Fatal("control no longer proves net profit can hide double counting", p, b)
				}
			}
		})
	}
}
