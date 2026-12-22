package analytics

import (
	"context"
	jsonv2 "encoding/json/v2"
	"fmt"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/money"
)

// A price counts with every decimal place it has, in Go and in the DuckDB
// file alike, whatever the sizes of the price, the quantity and their scales.
func TestValuesUseEveryPlaceOfAPrice(t *testing.T) {
	cases := []struct {
		unit, price string
		scale       int
		quantity    int64
		want        int64 // cents
	}{
		{"COIN", "0.0000123456", 0, 1_000_000_000, 1234560},              // a billion coins: $12,345.60
		{"HALF", "0.005", 0, 1, 1},                                       // half a cent rounds away from zero
		{"WEI", "2500.123456789", 18, 1_000_000_000_000_000_000, 250012}, // one whole coin in its smallest unit
		{"DEAR", "9850000", 8, 200_000, 1970000},
		{"TINY", "0.000000000000000001", 0, 9_000_000_000_000_000_00, 90},
	}
	cfg := book.Config{BookID: "b26", Currency: "USD", Scale: 2, Region: "US", FiscalYear: 2026, FiscalStartMonth: 1}
	in := Input{Currency: "USD", Scale: 2, GeneratedAt: day("2026-06-30").Time}
	var journals []book.Journal
	var total int64
	for i, c := range cases {
		cfg.Units = append(cfg.Units, book.UnitDef{Symbol: c.unit, Scale: c.scale})
		price, err := money.ParseDecimal(c.price)
		if err != nil {
			t.Fatal(err)
		}
		in.Prices = append(in.Prices, Price{Unit: c.unit, Currency: "USD", Date: "2026-06-01", Price: price, Source: "fixture"})
		journals = append(journals, journal(fmt.Sprintf("journals/%d.md", i), "2026-05-01", false,
			book.JournalLine{Account: "Assets:" + c.unit, Debit: 100, Quantity: c.quantity, Unit: c.unit},
			book.JournalLine{Account: "Equity", Credit: 100}))
		total += c.want
	}
	in.Books = []Book{{Config: cfg, Journals: journals, Chart: book.ChartOfAccounts{Accounts: []book.Account{{Path: "Assets", Type: book.AccountAsset}, {Path: "Equity", Type: book.AccountEquity}}}}}
	data, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, p := range data.StatementAt(day("2026-06-30").Time).Positions {
		got[p.Unit] = p.Value
	}
	for _, c := range cases {
		if got[c.unit] != c.want {
			t.Errorf("Go values %s at %d; want %d", c.unit, got[c.unit], c.want)
		}
	}

	if _, err := exec.LookPath("duckdb"); err != nil {
		t.Skip("native duckdb not installed")
	}
	file := filepath.Join(t.TempDir(), "prices.duckdb")
	if err := Export(context.Background(), "duckdb", file, data); err != nil {
		t.Fatal(err)
	}
	raw, err := exec.Command("duckdb", "-readonly", "-json", file, "-c",
		"SELECT unit, valuation, price::VARCHAR AS price FROM portfolio_at('2026-06-30', 'USD', 2) WHERE unit<>'' ORDER BY unit").CombinedOutput()
	if err != nil {
		t.Fatal(err, string(raw))
	}
	var rows []struct {
		Unit      string `json:"unit"`
		Valuation int64  `json:"valuation"`
	}
	if err := jsonv2.Unmarshal(raw, &rows); err != nil || len(rows) != len(cases) {
		t.Fatal(err, string(raw))
	}
	for _, r := range rows {
		if r.Valuation != got[r.Unit] {
			t.Errorf("DuckDB values %s at %d; Go at %d", r.Unit, r.Valuation, got[r.Unit])
		}
	}
}
