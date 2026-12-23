package analytics

import (
	"context"
	jsonv2 "encoding/json/v2"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
	"github.com/irisbooks/iris/money"
)

func day(s string) book.Date { d, _ := time.Parse("2006-01-02", s); return book.Date{Time: d} }
func journal(path, date string, opening bool, lines ...book.JournalLine) book.Journal {
	j := book.Journal{FilePath: path, Date: day(date), Status: book.StatusPosted, Lines: lines}
	if opening {
		j.Tags = []string{book.TagOpeningBalance}
	}
	return j
}
func goldenInput() Input {
	chart := book.ChartOfAccounts{Accounts: []book.Account{{Path: "Assets", Type: book.AccountAsset}, {Path: "Equity", Type: book.AccountEquity}, {Path: "Income", Type: book.AccountIncome}}}
	cfg := book.Config{BookID: "b25", Currency: "JPY", Region: "JP", FiscalYear: 2025, FiscalStartMonth: 1, Units: []book.UnitDef{{Symbol: "FUND", Scale: 0}}, Extra: map[string]any{"inventory": map[string]any{"params": map[string]any{"method": "fifo", "commodity": "FUND", "accounts": map[string]any{"exact": []any{"Assets:Fund"}}}}}}
	old := Book{Config: cfg, Chart: chart, Journals: []book.Journal{
		journal("journals/opening.md", "2025-01-01", true, book.JournalLine{Account: "Assets:Cash", Debit: 1000000}, book.JournalLine{Account: "Equity", Credit: 1000000}),
		journal("journals/buy.md", "2025-11-01", false, book.JournalLine{Account: "Assets:Fund", Debit: 1000000, Quantity: 100, Unit: "FUND", Lot: "lot-a"}, book.JournalLine{Account: "Assets:Cash", Credit: 1000000}),
		journal("journals/revalue.md", "2025-12-31", false, book.JournalLine{Account: "Assets:Fund", Debit: 200000}, book.JournalLine{Account: "Income", Credit: 200000}),
	}}
	cfg.BookID = "b26"
	cfg.FiscalYear = 2026
	carrying, cost := int64(1200000), int64(1000000)
	cfg.OpeningInventory = []book.InventoryOpening{{Account: "Assets:Fund", Unit: "FUND", Method: "fifo", Quantity: 100, CarryingValueMinor: &carrying, AcquisitionCostMinor: &cost, Lots: []book.InventoryOpeningLot{{ID: "lot-a", Date: day("2025-11-01"), Quantity: 100, CostMinor: 1000000}}}}
	next := Book{Config: cfg, Chart: chart, Journals: []book.Journal{
		journal("journals/opening.md", "2026-01-01", true, book.JournalLine{Account: "Assets:Fund", Debit: 1200000, Quantity: 100, Unit: "FUND"}, book.JournalLine{Account: "Equity", Credit: 1200000}),
		journal("journals/sale.md", "2026-01-15", false, book.JournalLine{Account: "Assets:Fund", Credit: 300000, Quantity: 25, Unit: "FUND"}, book.JournalLine{Account: "Assets:Cash", Debit: 325000}, book.JournalLine{Account: "Income", Credit: 25000}),
	}}
	return Input{Books: []Book{next, old}, Currency: "JPY", GeneratedAt: day("2026-01-15").Time, Prices: []Price{{"FUND", "JPY", "2025-11-01", money.NewDecimal(12000000000, 6), "fixture"}, {"FUND", "JPY", "2026-01-15", money.NewDecimal(13000000000, 6), "fixture"}}}
}
func TestCompileRolloverBasisAndCarrying(t *testing.T) {
	d, err := Compile(goldenInput())
	if err != nil {
		t.Fatal(err)
	}
	var last State
	for _, s := range d.States {
		if s.Unit == "FUND" {
			last = s
		}
		if s.Account == "Assets:Fund" && s.Unit == "" {
			t.Fatal("carrying adjustment duplicated as cash")
		}
	}
	if last.Quantity != 75 || last.AcquisitionCost == nil || *last.AcquisitionCost != 750000 || last.CarryingValue != 900000 {
		t.Fatalf("last=%+v", last)
	}
	if len(d.Openings["b26"]) != 1 || *d.Openings["b26"][0].AcquisitionCostMinor != 750000 {
		t.Fatalf("opening=%+v", d.Openings)
	}
	if _, err := exec.LookPath("duckdb"); err != nil {
		t.Skip("native DuckDB is optional; pure compiler assertions passed")
	}
	file := filepath.Join(t.TempDir(), "portfolio.duckdb")
	if err = Export(context.Background(), "", file, d); err != nil {
		t.Fatal(err)
	}
	sql := "PREPARE history AS " + HistorySQL + "\nEXECUTE history('2025-12-31','2026-01-15','JPY',0,true,'[\"b25\",\"b26\"]');"
	raw, err := exec.Command("duckdb", "-readonly", "-json", file, "-c", sql).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	var rows []struct {
		Valuation int64 `json:"valuation"`
		Cost      int64 `json:"acquisition_cost"`
	}
	if err = jsonv2.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	if rows[0].Valuation != 1200000 || rows[0].Cost != 1000000 || rows[len(rows)-1].Valuation != 1300000 || rows[len(rows)-1].Cost != 1075000 {
		t.Fatalf("%s", raw)
	}
	if err = Export(context.Background(), "", file, d); err == nil {
		t.Fatal("overwrote an existing artifact")
	}
}

func TestCompileRefusesUnacceptedNamedSourceScope(t *testing.T) {
	in := goldenInput()
	in.Books[0].Config.Extra["views"] = map[string]any{"names": []string{"management", "tax"}, "default": "management"}
	if _, err := Compile(in); err == nil || !strings.Contains(err.Error(), "declares accounting views") {
		t.Fatal("frozen named source became approved financial data", err)
	}
}
func TestCompileAnnualBooksAreIndependent(t *testing.T) {
	in := goldenInput()
	combined, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	in.Books = []Book{in.Books[0]}
	alone, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	at := day("2026-01-15").Time
	if alone.StatementAt(at).Total != combined.StatementAt(at).Total {
		t.Fatal("annual book depends on prior book")
	}
	if combined.KnownAt(day("2027-01-01").Time) {
		t.Fatal("expired annual book carried forward")
	}
	if combined.StatementAt(day("2027-01-01").Time).Total != 0 {
		t.Fatal("expired position counted")
	}
	in = goldenInput()
	in.Books[1].Journals[1].Lines[0].Debit = 900000
	if _, err = Compile(in); err != nil {
		t.Fatalf("prior book was reconciled during independent compilation: %v", err)
	}
}

func TestCompileSameDayTradeOrder(t *testing.T) {
	in := goldenInput()
	in.Books = []Book{in.Books[1]}
	b := &in.Books[0]
	b.Chart.Accounts = append(b.Chart.Accounts, book.Account{Path: "Assets:Fund", Type: book.AccountAsset})
	b.Journals = b.Journals[:2]
	b.Journals[1].Lines[0].Account = "Assets:Fund"
	b.Journals[1].FilePath = "journals/a-buy.md"
	// Same-day journals follow their file paths, independently of input order.
	sale := journal("journals/z-sale.md", "2025-11-01", false,
		book.JournalLine{Account: "Assets:Fund", Credit: 100000, Quantity: 10, Unit: "FUND"},
		book.JournalLine{Account: "Assets:Cash", Debit: 100000})
	b.Journals = append([]book.Journal{sale}, b.Journals...)
	d, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	if d.Openings["b25"][0].Quantity != 90 || *d.Openings["b25"][0].AcquisitionCostMinor != 900000 {
		t.Fatalf("wrong trade order: %+v", d.Openings)
	}
}
func TestCompileUnknownOpeningDoesNotInventCost(t *testing.T) {
	in := goldenInput()
	in.Books = []Book{in.Books[0]}
	in.Books[0].Journals = in.Books[0].Journals[:1]
	in.Books[0].Config.OpeningInventory = nil
	d, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range d.States {
		if s.Unit == "FUND" && s.AcquisitionCost != nil {
			t.Fatal("invented acquisition basis from carrying amount")
		}
	}
	if len(d.Coverage) == 0 {
		t.Fatal("missing basis was hidden")
	}
}

func TestCompileImplicitFIFOAndExplicitOverride(t *testing.T) {
	for _, tc := range []struct {
		name, method string
		cost         int64
	}{
		{"no inventory configuration", "", 250000},
		{"omitted method", "omitted", 250000},
		{"explicit moving average", "moving-average", 225000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := goldenInput()
			in.Books = []Book{in.Books[1]}
			b := &in.Books[0]
			b.Config.Units = append(b.Config.Units, book.UnitDef{Symbol: "UNIT-B", Scale: 0})
			b.Config.Extra = nil
			if tc.method != "" {
				params := map[string]any{}
				if tc.method != "omitted" {
					params["method"] = tc.method
				}
				b.Config.Extra = map[string]any{"inventory": map[string]any{"params": params}}
			}
			b.Journals = []book.Journal{
				journal("journals/01-buy.md", "2025-01-01", false, book.JournalLine{Account: "Assets:Fund", Debit: 100000, Quantity: 10, Unit: "FUND"}, book.JournalLine{Account: "Assets:Cash", Credit: 100000}),
				journal("journals/02-buy.md", "2025-02-01", false, book.JournalLine{Account: "Assets:Fund", Debit: 200000, Quantity: 10, Unit: "FUND"}, book.JournalLine{Account: "Assets:Cash", Credit: 200000}),
				journal("journals/03-sale.md", "2025-03-01", false, book.JournalLine{Account: "Assets:Fund", Credit: 50000, Quantity: 5, Unit: "FUND"}, book.JournalLine{Account: "Assets:Cash", Debit: 120000}, book.JournalLine{Account: "Income", Credit: 70000}),
			}
			b.Journals[0].Lines = append(b.Journals[0].Lines[:1],
				book.JournalLine{Account: "Assets:Other", Debit: 80000, Quantity: 2, Unit: "FUND"},
				book.JournalLine{Account: "Assets:Fund", Debit: 30000, Quantity: 3, Unit: "UNIT-B"},
				book.JournalLine{Account: "Assets:Cash", Credit: 210000})
			got, err := Compile(in)
			if err != nil {
				t.Fatal(err)
			}
			opening := got.Openings["b25"][0]
			method := "fifo"
			if tc.method == "moving-average" {
				method = tc.method
			}
			if opening.Quantity != 15 || opening.AcquisitionCostMinor == nil || *opening.AcquisitionCostMinor != tc.cost || opening.Method != method || len(got.Coverage) != 0 {
				t.Fatalf("opening=%+v coverage=%+v", opening, got.Coverage)
			}
			if len(got.Openings["b25"]) != 3 || *got.Openings["b25"][1].AcquisitionCostMinor != 30000 || *got.Openings["b25"][2].AcquisitionCostMinor != 80000 {
				t.Fatalf("account/commodity inventories were merged: %+v", got.Openings["b25"])
			}
			for _, state := range got.States {
				if state.Unit == "FUND" && state.InventoryMethod != method {
					t.Fatalf("method missing from position: %+v", state)
				}
			}
			if b.Journals[0].Lines[0].Lot != "" {
				t.Fatal("compiler added a lot label to the source")
			}
			for _, p := range got.StatementAt(day("2025-03-01").Time).Positions {
				if p.Unit == "FUND" && p.CostMethod != method {
					t.Fatalf("method missing from statement: %+v", p)
				}
			}
		})
	}
}

func TestCompileRejectsInvalidExplicitMethod(t *testing.T) {
	for _, method := range []any{"lifo", 123} {
		in := goldenInput()
		in.Books = []Book{in.Books[0]}
		in.Books[0].Journals = in.Books[0].Journals[:1]
		in.Books[0].Config.Extra["inventory"].(map[string]any)["params"].(map[string]any)["method"] = method
		if _, err := Compile(in); err == nil || !strings.Contains(err.Error(), "method") {
			t.Fatalf("invalid explicit method %v: %v", method, err)
		}
	}
}

func TestCompileImplicitFIFOOpeningAndUnknownBasis(t *testing.T) {
	for _, known := range []bool{true, false} {
		in := goldenInput()
		in.Books = []Book{in.Books[0]}
		b := &in.Books[0]
		b.Config.Extra = nil
		b.Config.OpeningInventory[0].Method = ""
		if !known {
			b.Config.OpeningInventory = nil
		}
		got, err := Compile(in)
		if err != nil {
			t.Fatal(err)
		}
		last := got.Openings["b26"][0]
		if last.Method != "fifo" || last.Quantity != 75 || (last.AcquisitionCostMinor != nil) != known {
			t.Fatalf("known=%v opening=%+v", known, last)
		}
		if known && *last.AcquisitionCostMinor != 750000 || !known && len(got.Coverage) == 0 {
			t.Fatalf("basis or coverage: %+v %+v", last, got.Coverage)
		}
	}
}

func TestCompileStandaloneOpeningAndDisposalMethods(t *testing.T) {
	for _, method := range []string{"fifo", "specific", "moving-average"} {
		t.Run(method, func(t *testing.T) {
			in := goldenInput()
			first, err := Compile(in)
			if err != nil {
				t.Fatal(err)
			}
			in.Books = []Book{in.Books[0]}
			in.Books[0].Config.Extra = nil
			opening := first.Openings["b25"][0]
			opening.Method = method
			if method == "moving-average" {
				opening.Lots = nil
			}
			in.Books[0].Config.OpeningInventory = []book.InventoryOpening{opening}
			in.Books[0].Journals[1].Lines[0].Lot = "lot-a"
			got, err := Compile(in)
			if err != nil {
				t.Fatal(err)
			}
			last := got.Openings["b26"][0]
			if last.Quantity != 75 || last.AcquisitionCostMinor == nil || *last.AcquisitionCostMinor != 750000 {
				t.Fatalf("%+v", last)
			}
			if st := got.StatementAt(day("2026-01-15").Time); st.Total != 1300000 {
				t.Fatalf("%+v", st)
			}
			in.Books[0].Config.Extra = map[string]any{"inventory": map[string]any{"params": map[string]any{}}}
			inherited, err := Compile(in)
			if err != nil || inherited.Openings["b26"][0].Method != method || inherited.Openings["b26"][0].AcquisitionCostMinor == nil || *inherited.Openings["b26"][0].AcquisitionCostMinor != 750000 {
				t.Fatalf("omitted method lost persisted opening policy: %+v %v", inherited.Openings, err)
			}
		})
	}
}

func TestCompileUnknownMovingAverageTracksSalesWithoutInventingCost(t *testing.T) {
	in := goldenInput()
	in.Books = []Book{in.Books[0]}
	in.Books[0].Config.Extra["inventory"].(map[string]any)["params"].(map[string]any)["method"] = "moving-average"
	in.Books[0].Config.OpeningInventory = nil
	got, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	last := got.Openings["b26"][0]
	if last.Quantity != 75 || last.AcquisitionCostMinor != nil {
		t.Fatalf("%+v", last)
	}
}

func TestCompileRefusesContradictoryAcquisitionOpening(t *testing.T) {
	in := goldenInput()
	first, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	in.Books[0].Config.OpeningInventory = first.Openings["b25"]
	wrong := int64(1200000)
	in.Books[0].Config.OpeningInventory[0].AcquisitionCostMinor = &wrong

	if _, err = Compile(in); err == nil || !strings.Contains(err.Error(), "lots do not add up") {
		t.Fatalf("%v", err)
	}
	in.Books = []Book{in.Books[0]}
	in.Books[0].Config.OpeningInventory[0].Lots[0].Quantity = 99
	if _, err = Compile(in); err == nil || !strings.Contains(err.Error(), "lots do not add up") {
		t.Fatalf("%v", err)
	}
}

func TestCompileHistoricalFXCostAndNoFutureValuation(t *testing.T) {
	in := goldenInput()
	in.Books = []Book{in.Books[1]}
	in.Currency = "USD"
	in.Scale = 2
	in.Prices = []Price{{"JPY", "USD", "2025-01-01", money.NewDecimal(10000, 6), "fixture"}, {"JPY", "USD", "2025-12-01", money.NewDecimal(20000, 6), "fixture"}, {"FUND", "USD", "2025-11-01", money.NewDecimal(120000000, 6), "fixture"}, {"FUND", "USD", "2026-01-01", money.NewDecimal(999000000, 6), "future"}}
	data, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	opening := data.Openings["b25"][0]
	if opening.AcquisitionCostMinor == nil || *opening.AcquisitionCostMinor != 1000000 {
		t.Fatalf("native basis lost: %+v", opening)
	}
	var last State
	for _, s := range data.States {
		if s.Unit == "FUND" {
			last = s
		}
	}
	if last.AcquisitionCost == nil || *last.AcquisitionCost != 1000000 {
		t.Fatalf("historical USD basis should stay $10,000: %+v", last)
	}
	if st := data.StatementAt(day("2025-12-31").Time); st.Total != 1200000 {
		t.Fatalf("future price leaked: %+v", st)
	}
	// No acquisition-date FX: reporting basis is unknown, native rollover basis survives.
	in.Prices = in.Prices[1:]
	data, err = Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	opening = data.Openings["b25"][0]
	if opening.AcquisitionCostMinor == nil || *opening.AcquisitionCostMinor != 1000000 {
		t.Fatalf("%+v", opening)
	}
	for _, s := range data.States {
		if s.Unit == "FUND" && s.AcquisitionCost != nil {
			t.Fatal("invented historical FX basis")
		}
	}
}

func TestCompileMixedCashAndUnitsInSameAccountStayDistinct(t *testing.T) {
	in := goldenInput()
	in.Books = []Book{in.Books[1]}
	b := &in.Books[0]
	b.Journals[0].Lines[0].Account = "Assets:Fund"
	b.Journals[1].Lines[1].Account = "Equity"
	// This account already explicitly holds book-currency cash; subsequent
	// amount-only entries are cash, not a second revaluation of its unit holding.
	b.Journals[2].Lines[0].Debit = 200000
	data, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	var cash, fund State
	for _, s := range data.States {
		if s.Account == "Assets:Fund" {
			if s.Unit == "" {
				cash = s
			} else {
				fund = s
			}
		}
	}
	if cash.CarryingValue != 1200000 || fund.CarryingValue != 1000000 || *fund.AcquisitionCost != 1000000 {
		t.Fatalf("cash=%+v fund=%+v", cash, fund)
	}
}

func TestCompileLotIdentitySurvivesCloudLinking(t *testing.T) {
	in := goldenInput()
	// No explicit lot ID: the compiler derives it within the annual book.
	in.Books[1].Journals[1].Lines[0].Lot = ""
	before, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	in.Books[0].Config.OpeningInventory = before.Openings["b25"]
	in.Books[1].Config.BookID = "cloud25"
	in.Books[0].Config.BookID = "cloud26"
	after, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	if before.Openings["b25"][0].Lots[0].ID != after.Openings["cloud25"][0].Lots[0].ID {
		t.Fatal("cloud linking changed generated lot ID")
	}
	if after.StatementAt(day("2026-01-15").Time).Total != before.StatementAt(day("2026-01-15").Time).Total {
		t.Fatal("cloud linking changed portfolio value")
	}
}

func TestCompileGeneratedLotUsesOriginalLineAndAnnualScope(t *testing.T) {
	in := goldenInput()
	in.Books = []Book{in.Books[1]}
	buy := &in.Books[0].Journals[1]
	buy.Lines[0].Lot = ""
	buy.Lines[0], buy.Lines[1] = buy.Lines[1], buy.Lines[0]
	d, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	oldID := d.Openings["b25"][0].Lots[0].ID
	if oldID != "2025/journals/buy.md/1" || buy.Lines[1].Lot != "" {
		t.Fatalf("wrong line identity or source mutation: %s %+v", oldID, buy.Lines)
	}
	// Reusing a journal path in the next annual book cannot collide with
	// the IDs already carried in its complete opening inventory.
	b := &in.Books[0]
	b.Config.FiscalYear = 2026
	for i := range b.Journals {
		b.Journals[i].Date.Time = b.Journals[i].Date.AddDate(1, 0, 0)
	}
	d, err = Compile(in)
	if err != nil || d.Openings["b25"][0].Lots[0].ID == oldID {
		t.Fatalf("annual lot identity collision: %+v %v", d.Openings, err)
	}
}

// An empty selection has nothing to value, so it compiles without a reporting
// currency rather than under a guessed one; a selection with books still
// needs one.
func TestCompileNeedsCurrencyOnlyForBooks(t *testing.T) {
	data, err := Compile(Input{GeneratedAt: day("2026-01-15").Time})
	if err != nil || len(data.Generation) != 1 || data.Generation[0].Currency != "" {
		t.Fatalf("empty selection: generation=%+v err=%v", data.Generation, err)
	}
	in := goldenInput()
	in.Currency = ""
	if _, err := Compile(in); err == nil {
		t.Fatal("books with no reporting currency compiled")
	}
}

// One book that can't be compiled is left out and named; the others come out
// exactly as they would without it, and the strict form still refuses.
func TestCompileAvailableLeavesOutOnlyTheFailingBook(t *testing.T) {
	good := goldenInput()
	want, err := Compile(good)
	if err != nil {
		t.Fatal(err)
	}
	for name, broken := range map[string]Book{
		"journal before the year": {Config: book.Config{BookID: "b24", Name: "Old", Currency: "JPY", FiscalYear: 2024, FiscalStartMonth: 1}, Chart: good.Books[0].Chart, Journals: []book.Journal{
			journal("journals/a.md", "2024-03-01", false, book.JournalLine{Account: "Assets:Cash", Debit: 500}, book.JournalLine{Account: "Equity", Credit: 500}),
			journal("journals/z.md", "2023-12-31", false, book.JournalLine{Account: "Assets:Cash", Debit: 1}, book.JournalLine{Account: "Equity", Credit: 1}),
		}},
		"declares views":   {Config: book.Config{BookID: "b24", Name: "Old", Currency: "JPY", FiscalYear: 2024, Extra: map[string]any{"views": map[string]any{}}}},
		"loader could not": {Config: book.Config{BookID: "b24", FiscalYear: 2024}, Unreadable: "an entry file has not been read"},
	} {
		in := goldenInput()
		in.Books = append([]Book{broken}, in.Books...)
		if _, err := Compile(in); err == nil {
			t.Fatalf("%s: strict compile accepted the book", name)
		}
		got, err := CompileAvailable(in)
		if err != nil || len(got.Unreadable) != 1 || got.Unreadable[0].BookID != "b24" || got.Unreadable[0].Detail == "" {
			t.Fatalf("%s: %+v %v", name, got.Unreadable, err)
		}
		excluded := got.StatementAt(in.GeneratedAt).Excluded
		if len(excluded) != 1 || excluded[0].BookID != "b24" || excluded[0].Reason != "unreadable" {
			t.Fatalf("%s: statement excluded=%+v", name, excluded)
		}
		got.Unreadable = nil
		left, _ := jsonx.Marshal(got)
		right, _ := jsonx.Marshal(want)
		if string(left) != string(right) {
			t.Fatalf("%s: the other books' figures changed", name)
		}
	}
	// Every book unreadable: an empty report that names them, not a failure.
	if got, err := CompileAvailable(Input{Books: []Book{{Config: book.Config{BookID: "b24"}}}, GeneratedAt: good.GeneratedAt}); err != nil || len(got.Unreadable) != 1 || len(got.Sources) != 0 {
		t.Fatalf("all unreadable: %+v %v", got, err)
	}
}

// Entries dated after a book's year belong to the next one's: the book
// compiles to what it is without them.
func TestCompileLeavesOutEntriesAfterTheYear(t *testing.T) {
	want, err := Compile(goldenInput())
	if err != nil {
		t.Fatal(err)
	}
	in := goldenInput()
	b := &in.Books[0]
	_, end := book.FiscalYearRange(b.Config.FiscalYear, b.Config.FiscalStartMonth)
	b.Journals = append(append([]book.Journal(nil), b.Journals...),
		journal("journals/zz.md", end.Format("2006-01-02"), false, book.JournalLine{Account: "Assets:Cash", Debit: 1}, book.JournalLine{Account: "Equity", Credit: 1}))
	got, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	left, _ := jsonx.Marshal(got)
	right, _ := jsonx.Marshal(want)
	if string(left) != string(right) {
		t.Fatalf("the entry changed the book's rows:\n%s\n%s", right, left)
	}
}
