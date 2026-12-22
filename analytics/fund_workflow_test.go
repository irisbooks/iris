package analytics

import (
	"context"
	"encoding/csv"
	jsonv2 "encoding/json/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/money"
	"github.com/irisbooks/iris/reconciliation"
)

const fundFixture = "testdata/fund-book"

func fundCSV(t *testing.T, path string) [][]string {
	t.Helper()
	f, err := os.Open(filepath.Join(fundFixture, path))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func fundInput(t *testing.T) Input {
	t.Helper()
	b, err := ReadBook(fundFixture)
	if err != nil {
		t.Fatal(err)
	}
	in := Input{Books: []Book{b}, Currency: "JPY", GeneratedAt: day("2026-09-01").Time}
	for i, row := range fundCSV(t, "raw/nav.csv")[1:] {
		quotedMicro, err := book.ParseDecimalAmount(row[2], 6)
		if err != nil {
			t.Fatal(err)
		}
		units, err := strconv.ParseInt(row[3], 10, 64)
		if err != nil || units <= 0 || quotedMicro%units != 0 {
			t.Fatal("fixture quotation is not exact at price precision", row, err)
		}
		in.Prices = append(in.Prices, Price{Unit: row[1], Currency: "JPY", Date: row[0], Price: money.NewDecimal(quotedMicro/units, 6), Source: "Synthetic raw/nav.csv L" + strconv.Itoa(i+2)})
	}
	return in
}

func fundAssertions(t *testing.T, b Book) []reconciliation.BalanceAssertionResult {
	t.Helper()
	source, err := book.ParseBalanceAssertionsFile(filepath.Join(fundFixture, book.FileBalanceAssertions))
	if err != nil {
		t.Fatal(err)
	}
	hashes := map[string]string{}
	for _, item := range source.Assertions {
		raw, err := os.ReadFile(filepath.Join(fundFixture, item.Evidence.Path))
		if err != nil {
			t.Fatal(err)
		}
		hashes[item.Evidence.Path] = book.ContentSha(item.Evidence.Path, raw)
	}
	chart, err := accounting.NewChart(b.Chart)
	if err != nil {
		t.Fatal(err)
	}
	results, err := reconciliation.CheckBalanceAssertions(b.Config, chart, b.Journals, source, hashes)
	if err != nil {
		t.Fatal(err)
	}
	return results
}

func lastFundState(data Dataset) State {
	var found State
	for _, state := range data.States {
		if state.Unit == "SYNTHFUND" {
			found = state
		}
	}
	return found
}

func TestCompleteFundWorkflowPreservesCashUnitsBasisAndDatedValue(t *testing.T) {
	in := fundInput(t)
	b := in.Books[0]
	chart, err := accounting.NewChart(b.Chart)
	if err != nil {
		t.Fatal(err)
	}
	checked, err := book.ValidateBook(fundFixture, book.WithJournalValidator(func(j book.Journal, path string) []book.Issue {
		var issues []book.Issue
		for _, issue := range accounting.ValidateJournal(j, chart) {
			issues = append(issues, issue.In(path))
		}
		return issues
	}))
	if err != nil || checked.Err() || len(b.Journals) != 3 {
		t.Fatal("complete native Book failed", checked, err)
	}
	reconciled, err := reconciliation.ReadBook(fundFixture)
	if err != nil || !reconciled.OK || len(reconciled.Results) != 6 {
		t.Fatal("independent bank/unit/cost evidence failed", reconciled, err)
	}
	trades, holdings, bank := fundCSV(t, "raw/trades.csv"), fundCSV(t, "raw/holdings.csv"), fundCSV(t, "raw/bank.csv")
	if trades[1][3] != "100000" || trades[1][4] != "100000" || trades[2][3] != "20000" || trades[2][4] != "26000" || trades[2][5] != "20000" || trades[2][6] != "6000" || holdings[2][2] != "80000" || holdings[2][3] != "80000" || bank[5][1] != "926000" {
		t.Fatal("independent broker/bank source facts changed")
	}
	if in.Prices[0].Price != money.NewDecimal(1234500, 6) || in.Prices[1].Price != money.NewDecimal(1500000, 6) {
		t.Fatal("per-10000 quotation used as one-unit price", in.Prices)
	}
	data, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	state := lastFundState(data)
	if state.Quantity != 80000 || state.CarryingValue != 80000 || state.AcquisitionCost == nil || *state.AcquisitionCost != 80000 || state.InventoryMethod != "moving-average" || len(data.Coverage) != 0 {
		t.Fatal("fund quantity/basis drift", state, data.Coverage)
	}
	for _, tc := range []struct {
		date, priceDate                  string
		total, quantity, carrying, price int64
	}{
		{"2026-07-31", "2026-06-30", 1023450, 100000, 100000, 1234500},
		{"2026-08-31", "2026-08-31", 1046000, 80000, 80000, 1500000},
	} {
		statement := data.StatementAt(day(tc.date).Time)
		if statement.Total != tc.total || len(statement.Unpriced) != 0 {
			t.Fatal("wrong dated valuation", tc, statement)
		}
		found := false
		for _, p := range statement.Positions {
			if p.Unit == "SYNTHFUND" {
				found = true
				if p.Quantity != tc.quantity || p.BookValue != tc.carrying || p.Price != money.NewDecimal(tc.price, 6) || p.PriceDate.Format("2006-01-02") != tc.priceDate {
					t.Fatal("future or mis-scaled observation used", p)
				}
			}
		}
		if !found {
			t.Fatal("holding disappeared")
		}
	}
	pl := accounting.ProfitAndLoss(b.Journals, b.Chart.Accounts, day("2026-01-01").Time, day("2026-08-31").Time)
	bs := accounting.BalanceSheet(b.Journals, b.Chart.Accounts, day("2026-08-31").Time)
	if pl.TotalIncome != 6000 || pl.TotalExpense != 0 || pl.Net != 6000 || !bs.Balanced || bs.TotalAssets != 1006000 {
		t.Fatal("market uplift became journal income", pl, bs)
	}
}

func TestFundWorkflowDistinguishesMissingQuantityBasisAndPrice(t *testing.T) {
	t.Run("price missing", func(t *testing.T) {
		in := fundInput(t)
		in.Prices = nil
		data, err := Compile(in)
		if err != nil {
			t.Fatal(err)
		}
		statement := data.StatementAt(day("2026-08-31").Time)
		state := lastFundState(data)
		if statement.Total != 1006000 || len(statement.Unpriced) != 1 || statement.Unpriced[0] != "SYNTHFUND" || state.Quantity != 80000 || state.AcquisitionCost == nil || *state.AcquisitionCost != 80000 {
			t.Fatal("missing price was confused with missing units/basis", statement, state)
		}
	})
	t.Run("quantity missing", func(t *testing.T) {
		in := fundInput(t)
		for i := range in.Books[0].Journals {
			for k := range in.Books[0].Journals[i].Lines {
				line := &in.Books[0].Journals[i].Lines[k]
				line.Quantity, line.Unit = 0, ""
			}
		}
		data, err := Compile(in)
		if err != nil {
			t.Fatal(err)
		}
		if data.StatementAt(day("2026-08-31").Time).Total != 1006000 || lastFundState(data).Unit != "" {
			t.Fatal("price invented missing quantities")
		}
		for _, result := range fundAssertions(t, in.Books[0]) {
			if strings.HasPrefix(result.ID, "units-") == result.OK {
				t.Fatal("quantity control did not isolate the missing holding", result)
			}
		}
	})
	t.Run("opening acquisition basis missing", func(t *testing.T) {
		in := fundInput(t)
		b := &in.Books[0]
		b.Config.FiscalYear, b.Config.BookID = 2027, "fund-2027"
		b.Journals = []book.Journal{journal("journals/2027-01/2027-01-01-opening.md", "2027-01-01", true,
			book.JournalLine{Account: "Assets:Bank", Debit: 926000},
			book.JournalLine{Account: "Assets:Fund", Debit: 80000, Quantity: 80000, Unit: "SYNTHFUND"},
			book.JournalLine{Account: "Equity:Opening", Credit: 1006000})}
		data, err := Compile(in)
		if err != nil {
			t.Fatal(err)
		}
		state := lastFundState(data)
		statement := data.StatementAt(day("2027-01-01").Time)
		if state.Quantity != 80000 || state.AcquisitionCost != nil || len(data.Coverage) != 1 || !strings.Contains(data.Coverage[0].Reason, "basis unavailable") || statement.Total != 1046000 || len(statement.Unpriced) != 0 {
			t.Fatal("market value or book value invented proven acquisition cost", state, data.Coverage, statement)
		}
	})
	t.Run("quoted NAV used as one unit", func(t *testing.T) {
		in := fundInput(t)
		in.Prices[1].Price = money.NewDecimal(15000, 0)
		data, err := Compile(in)
		if err != nil {
			t.Fatal(err)
		}
		for _, check := range fundAssertions(t, in.Books[0]) {
			if !check.OK {
				t.Fatal("price-only mistake changed ledger reconciliation", check)
			}
		}
		if data.StatementAt(day("2026-08-31").Time).Total == 1046000 {
			t.Fatal("quotation-denominator error escaped valuation acceptance")
		}
	})
}

func TestCompleteFundNativeDuckDBHistoryMatchesCompiler(t *testing.T) {
	if _, err := exec.LookPath("duckdb"); err != nil {
		t.Skip("native DuckDB unavailable; pure fund checks run separately")
	}
	data, err := Compile(fundInput(t))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "fund.duckdb")
	if err := Export(context.Background(), "", file, data); err != nil {
		t.Fatal(err)
	}
	sql := "PREPARE history AS " + HistorySQL + "\nEXECUTE history('2026-07-31','2026-08-31','JPY',0,true,'[\"fund-2026\"]');"
	raw, err := exec.Command("duckdb", "-readonly", "-json", file, "-c", sql).CombinedOutput()
	if err != nil {
		t.Fatal(string(raw), err)
	}
	var rows []struct {
		Date        string `json:"date"`
		Value       int64  `json:"valuation"`
		Cost        int64  `json:"holdings_acquisition_cost"`
		Cash        int64  `json:"cash_book_value"`
		CostAndCash int64  `json:"acquisition_cost"`
	}
	if err := jsonv2.Unmarshal(raw, &rows); err != nil || len(rows) == 0 {
		t.Fatal(string(raw), err)
	}
	last := rows[len(rows)-1]
	if last.Value != 1046000 || last.Cost != 80000 || last.Cash != 926000 || last.CostAndCash != 1006000 {
		t.Fatal("native query drifted from the source-backed fund compiler", last)
	}
}
