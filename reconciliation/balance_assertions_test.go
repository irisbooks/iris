package reconciliation

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
)

func assertionDate(value string) book.Date {
	date, _ := time.Parse("2006-01-02", value)
	return book.Date{Time: date}
}

func assertionFixture(t *testing.T) (book.Config, *accounting.Chart, []book.Journal, book.BalanceAssertions, map[string]string) {
	t.Helper()
	cfg := book.Config{SchemaVersion: 1, FiscalYear: 2026, FiscalStartMonth: 4, Currency: "JPY", Units: []book.UnitDef{{Symbol: "FUND", Scale: 2}}}
	chart, err := accounting.NewChart(book.ChartOfAccounts{Accounts: []book.Account{
		{Path: "Assets:Cash", Type: book.AccountAsset}, {Path: "Assets:Fund", Type: book.AccountAsset},
		{Path: "Liabilities:Card", Type: book.AccountLiability}, {Path: "Equity:Owner", Type: book.AccountEquity},
		{Path: "Expenses:Supplies", Type: book.AccountExpense}, {Path: "Income:Gains", Type: book.AccountIncome},
	}})
	if err != nil {
		t.Fatal(err)
	}
	journal := func(date string, lines ...book.JournalLine) book.Journal {
		return book.Journal{SchemaVersion: 1, FilePath: "journals/" + date + ".md", Date: assertionDate(date), Status: book.StatusPosted, Lines: lines}
	}
	items := []book.Journal{
		journal("2026-04-01", book.JournalLine{Account: "Assets:Cash", Debit: 1000}, book.JournalLine{Account: "Equity:Owner", Credit: 1000}),
		journal("2026-04-03", book.JournalLine{Account: "Assets:Fund", Debit: 400, Quantity: 250, Unit: "FUND"}, book.JournalLine{Account: "Assets:Cash", Credit: 400}),
		journal("2026-04-05", book.JournalLine{Account: "Expenses:Supplies", Debit: 50}, book.JournalLine{Account: "Liabilities:Card", Credit: 50}),
		journal("2026-04-08", book.JournalLine{Account: "Assets:Cash", Debit: 180}, book.JournalLine{Account: "Assets:Fund", Credit: 160, Quantity: 100, Unit: "FUND"}, book.JournalLine{Account: "Income:Gains", Credit: 20}),
		journal("2026-04-09", book.JournalLine{Account: "Expenses:Supplies", Debit: 10}, book.JournalLine{Account: "Assets:Cash", Credit: 10}),
		journal("2026-05-01", book.JournalLine{Account: "Assets:Cash", Debit: 5}, book.JournalLine{Account: "Equity:Owner", Credit: 5}),
	}
	items[4].Status = book.StatusDraft
	evidence := book.BalanceEvidence{Path: "raw/statement.csv", Sha: book.ContentSha("raw/statement.csv", []byte("closing,780\n")), Locator: "row 31 closing balance"}
	source := book.BalanceAssertions{SchemaVersion: 1, Assertions: []book.BalanceAssertion{
		{ID: "cash-before-sale", Date: assertionDate("2026-04-06"), Account: "Assets:Cash", Measure: "amount", Unit: "JPY", Expected: "600", Evidence: evidence},
		{ID: "cash-posted", Date: assertionDate("2026-04-10"), Account: "Assets:Cash", Measure: "amount", Unit: "JPY", Expected: "780", Evidence: evidence},
		{ID: "cash-with-draft", Date: assertionDate("2026-04-10"), Account: "Assets:Cash", Measure: "amount", Unit: "JPY", Scope: "posted-and-drafts", Expected: "770", Evidence: evidence},
		{ID: "fund-units", Date: assertionDate("2026-04-10"), Account: "Assets:Fund", Measure: "quantity", Unit: "FUND", Expected: "1.50", Evidence: evidence},
		{ID: "fund-value", Date: assertionDate("2026-04-10"), Account: "Assets:Fund", Measure: "amount", Unit: "JPY", Expected: "240", Evidence: evidence},
		{ID: "card", Date: assertionDate("2026-04-10"), Account: "Liabilities:Card", Measure: "amount", Unit: "JPY", Expected: "50", Evidence: evidence},
	}}
	return cfg, chart, items, source, map[string]string{evidence.Path: evidence.Sha}
}

func TestBalanceAssertionsReconcileObservedBalancesAndExplicitScopes(t *testing.T) {
	cfg, chart, journals, source, evidence := assertionFixture(t)
	results, err := CheckBalanceAssertions(cfg, chart, journals, source, evidence)
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range results {
		if !result.OK || result.DifferenceMinor != "0" || result.EvidenceStatus != "matched" || result.FiscalYear != 2026 {
			t.Fatal(result)
		}
	}
	if results[3].ActualMinor != "150" || results[3].Scale != 2 || results[3].Actual != "1.50" || results[5].NormalSide != "credit" || results[1].Scope != "posted" {
		t.Fatal("unit precision, normal direction or default scope was lost", results)
	}
	// Every entry still balances when the bank observation is ten yen higher.
	source.Assertions[1].Expected = "790"
	results, err = CheckBalanceAssertions(cfg, chart, journals, source, evidence)
	if err != nil || results[1].OK || results[1].Actual != "780" || results[1].Difference != "-10" {
		t.Fatal("double entry concealed a bank mismatch", results, err)
	}
	for left, right := 0, len(journals)-1; left < right; left, right = left+1, right-1 {
		journals[left], journals[right] = journals[right], journals[left]
	}
	reversed, err := CheckBalanceAssertions(cfg, chart, journals, source, evidence)
	if err != nil || !reflect.DeepEqual(results, reversed) {
		t.Fatal("enumeration changed reconciliation", err)
	}
}

func TestBalanceAssertionsRequireEvidenceEvenWhenBalancesMatch(t *testing.T) {
	cfg, chart, journals, source, evidence := assertionFixture(t)
	for status, hash := range map[string]string{"missing": "", "changed": "sha256:changed"} {
		evidence[source.Assertions[0].Evidence.Path] = hash
		results, err := CheckBalanceAssertions(cfg, chart, journals, source, evidence)
		if err != nil || results[0].OK || results[0].EvidenceStatus != status || results[0].DifferenceMinor != "0" {
			t.Fatal("numerical agreement was mistaken for verified evidence", results, err)
		}
	}
}

func TestBalanceAssertionsRejectWrongYearUnitsAndLedgerInputs(t *testing.T) {
	for _, change := range []func(*book.Config, []book.Journal, *book.BalanceAssertions){
		func(_ *book.Config, _ []book.Journal, source *book.BalanceAssertions) {
			source.Assertions[0].Date = assertionDate("2026-03-31")
		},
		func(_ *book.Config, _ []book.Journal, source *book.BalanceAssertions) {
			source.Assertions[0].Date = assertionDate("2027-04-01")
		},
		func(_ *book.Config, _ []book.Journal, source *book.BalanceAssertions) {
			source.Assertions[0].Unit = "USD"
		},
		func(_ *book.Config, _ []book.Journal, source *book.BalanceAssertions) {
			source.Assertions[3].Unit = "UNKNOWN"
		},
		func(_ *book.Config, _ []book.Journal, source *book.BalanceAssertions) {
			source.Assertions[3].Expected = "1.501"
		},
		func(_ *book.Config, _ []book.Journal, source *book.BalanceAssertions) {
			source.Assertions[0].Account = "Assets:Missing"
		},
		func(_ *book.Config, journals []book.Journal, _ *book.BalanceAssertions) {
			journals[0].Date = assertionDate("2025-04-01")
		},
		func(_ *book.Config, journals []book.Journal, _ *book.BalanceAssertions) { journals[0].Lines[0].Debit++ },
		func(cfg *book.Config, _ []book.Journal, _ *book.BalanceAssertions) {
			cfg.Extra = map[string]any{"views": map[string]any{}}
		},
	} {
		cfg, chart, journals, source, evidence := assertionFixture(t)
		change(&cfg, journals, &source)
		if _, err := CheckBalanceAssertions(cfg, chart, journals, source, evidence); err == nil {
			t.Fatal("unsupported assertion inputs were certified")
		}
	}
}

// With strict_accounts: false an entry may use an account the chart
// doesn't list; the assertions still reconcile. Strict, it stays refused.
func TestBalanceAssertionsAcceptUnlistedAccountsWhenLenient(t *testing.T) {
	cfg, chart, journals, source, evidence := assertionFixture(t)
	journals[2].Lines[1].Account = "Liabilities:Card:Gold"
	source.Assertions = source.Assertions[:2]
	if _, err := CheckBalanceAssertions(cfg, chart, journals, source, evidence); err == nil {
		t.Fatal("a strict book certified an unlisted account")
	}
	lenient := false
	cfg.StrictAccounts = &lenient
	results, err := CheckBalanceAssertions(cfg, chart, journals, source, evidence)
	if err != nil || !results[0].OK || !results[1].OK {
		t.Fatal("an unlisted account broke a lenient book's assertions", results, err)
	}
	journals[2].Lines[1].Account = "Misc:Card"
	if _, err := CheckBalanceAssertions(cfg, chart, journals, source, evidence); err == nil {
		t.Fatal("an account with no recognized prefix was certified")
	}
}

// A lenient book's assertion may name an unlisted account with a recognized
// prefix, typed like its lines: here a liability by its listed parent.
func TestBalanceAssertionsOnUnlistedAccountWhenLenient(t *testing.T) {
	cfg, chart, journals, source, evidence := assertionFixture(t)
	journals[2].Lines[1].Account = "Liabilities:Card:Gold"
	source.Assertions = source.Assertions[5:6]
	source.Assertions[0].Account = "Liabilities:Card:Gold"
	if _, err := CheckBalanceAssertions(cfg, chart, journals, source, evidence); err == nil {
		t.Fatal("a strict book accepted an assertion on an unlisted account")
	}
	lenient := false
	cfg.StrictAccounts = &lenient
	results, err := CheckBalanceAssertions(cfg, chart, journals, source, evidence)
	if err != nil || !results[0].OK || results[0].NormalSide != "credit" {
		t.Fatal("an assertion on a lenient book's unlisted liability", results, err)
	}
	source.Assertions[0].Account = "Misc:Card"
	if _, err := CheckBalanceAssertions(cfg, chart, journals, source, evidence); err == nil || !strings.Contains(err.Error(), "recognized prefix") {
		t.Fatal("an assertion on an account with no recognized prefix", err)
	}
}

func TestBalanceAssertionsPreserveAggregateIntegerPrecision(t *testing.T) {
	cfg, chart, journals, source, evidence := assertionFixture(t)
	journals = journals[:2]
	for i := range journals {
		journals[i].Lines = []book.JournalLine{{Account: "Assets:Cash", Debit: math.MaxInt64}, {Account: "Equity:Owner", Credit: math.MaxInt64}}
	}
	source.Assertions = source.Assertions[1:2]
	source.Assertions[0].Expected = "0"
	results, err := CheckBalanceAssertions(cfg, chart, journals, source, evidence)
	if err != nil || results[0].ActualMinor != "18446744073709551614" || results[0].Difference != "18446744073709551614" {
		t.Fatal("aggregate integer overflow was hidden", results, err)
	}
	if !strings.Contains(results[0].Actual, "18446744073709551614") {
		t.Fatal(results)
	}
	source.Assertions[0].Expected = "18446744073709551614"
	results, err = CheckBalanceAssertions(cfg, chart, journals, source, evidence)
	if err != nil || !results[0].OK || results[0].ExpectedMinor != "18446744073709551614" || results[0].DifferenceMinor != "0" {
		t.Fatal("an exact observed aggregate was limited to one posting", results, err)
	}
}
