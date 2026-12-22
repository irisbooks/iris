package networth

import (
	"testing"
	"time"

	"github.com/irisbooks/iris/money"
)

func price(unit string, valueMicro int64) Price {
	return Price{Unit: unit, Price: money.NewDecimal(valueMicro, 6), PriceDate: time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC), Source: "test"}
}

func TestValue_jpyBase(t *testing.T) {
	// JPY base (scale 0).
	// 0.002 BTC (qty 200000 @ scale 8), ¥9,850,000/BTC → ¥19,700.
	// 100.00 USD (qty 10000 @ scale 2), ¥155.50/USD → ¥15,550.
	positions := []Position{
		{Account: "資産:暗号資産:BTC", Unit: "BTC", Quantity: 200000, UnitScale: 8},
		{Account: "資産:外貨預金:USD", Unit: "USD", Quantity: 10000, UnitScale: 2},
	}
	prices := map[string]Price{
		"BTC": price("BTC", 9_850_000*1_000_000),
		"USD": price("USD", 155_500_000),
	}
	st := Value(positions, prices, "JPY", 0, "JPY", 0, time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC))

	if st.Total != 19_700+15_550 {
		t.Fatalf("Total = %d, want %d", st.Total, 19_700+15_550)
	}
	if st.Currency != "JPY" || st.CurrencyScale != 0 {
		t.Fatalf("currency = %s/%d, want JPY/0", st.Currency, st.CurrencyScale)
	}
	if len(st.Unpriced) != 0 {
		t.Fatalf("Unpriced = %v, want empty", st.Unpriced)
	}
	if st.Positions[0].Unit != "BTC" || st.Positions[0].Value != 19_700 {
		t.Fatalf("position[0] = %+v", st.Positions[0])
	}
	if st.Positions[1].Unit != "USD" || st.Positions[1].Value != 15_550 {
		t.Fatalf("position[1] = %+v", st.Positions[1])
	}
}

func TestValue_usdBase(t *testing.T) {
	// USD base (scale 2 → minor unit is cents).
	// 50.00 EUR (qty 5000 @ scale 2), $1.08/EUR → $54.00 = 5400 cents.
	// 1 BTC (qty 1e8 @ scale 8), $65,000/BTC → $65,000.00 = 6,500,000 cents.
	positions := []Position{
		{Account: "Assets:Cash:EUR", Unit: "EUR", Quantity: 5000, UnitScale: 2},
		{Account: "Assets:Crypto:BTC", Unit: "BTC", Quantity: 100_000_000, UnitScale: 8},
	}
	prices := map[string]Price{
		"EUR": price("EUR", 1_080_000),        // $1.080000 / EUR
		"BTC": price("BTC", 65_000*1_000_000), // $65,000.000000 / BTC
	}
	st := Value(positions, prices, "USD", 2, "USD", 2, time.Time{})

	if st.Total != 5_400+6_500_000 {
		t.Fatalf("Total = %d cents, want %d", st.Total, 5_400+6_500_000)
	}
	if st.CurrencyScale != 2 {
		t.Fatalf("CurrencyScale = %d, want 2", st.CurrencyScale)
	}
}

func TestValue_unpricedFallsBackToBookValue(t *testing.T) {
	// 100 shares of 7203 bought for ¥250,000 have no recorded price: they
	// count at what the books say they cost, and the unit is still flagged.
	positions := []Position{
		{Account: "資産:株式:7203", Unit: "7203", Quantity: 100, UnitScale: 0, BookValue: 250_000},
		{Account: "資産:暗号資産:BTC", Unit: "BTC", Quantity: 100000000, UnitScale: 8, BookValue: 5_000_000}, // 1 BTC
	}
	prices := map[string]Price{"BTC": price("BTC", 9_850_000*1_000_000)}
	st := Value(positions, prices, "JPY", 0, "JPY", 0, time.Time{})

	if st.Total != 9_850_000+250_000 {
		t.Fatalf("Total = %d, want BTC at price + 7203 at book value", st.Total)
	}
	if len(st.Unpriced) != 1 || st.Unpriced[0] != "7203" {
		t.Fatalf("Unpriced = %v, want [7203]", st.Unpriced)
	}
	for _, p := range st.Positions {
		switch p.Unit {
		case "7203":
			if !p.Priced || p.Basis != BasisBook || p.Value != 250_000 || p.BookValue != 250_000 {
				t.Fatalf("unpriced unit should count at book value, got %+v", p)
			}
		case "BTC":
			if p.Basis != BasisPrice || p.Value != 9_850_000 || p.BookValue != 5_000_000 {
				t.Fatalf("priced unit should count at price and still carry its book value, got %+v", p)
			}
		}
	}
}

// Book-currency positions (cash, receivables, loans) count at book value,
// and a liability's credit balance subtracts.
func TestValue_bookCurrencyPositionsAndLiabilities(t *testing.T) {
	positions := []Position{
		{Account: "資産:普通預金", BookValue: 1_200_000},
		{Account: "資産:売掛金", BookValue: 300_000},
		{Account: "負債:借入金", BookValue: -500_000},
	}
	st := Value(positions, nil, "JPY", 0, "JPY", 0, time.Time{})

	if st.Total != 1_000_000 {
		t.Fatalf("Total = %d, want 1,000,000 (assets − liabilities)", st.Total)
	}
	if len(st.Unpriced) != 0 {
		t.Fatalf("Unpriced = %v, want none (book-currency positions need no price)", st.Unpriced)
	}
	for _, p := range st.Positions {
		if !p.Priced || p.Basis != BasisBook || p.Value != p.BookValue || p.Currency != "JPY" || p.Unit != "" {
			t.Fatalf("book-currency position = %+v", p)
		}
		if p.Account == "負債:借入金" && p.Value != -500_000 {
			t.Fatalf("liability value = %d, want -500,000", p.Value)
		}
	}
}

// A book in another currency converts through the recorded rate: its cash
// at book value, an unpriced unit at its converted book value.
func TestValue_convertsForeignBook(t *testing.T) {
	positions := []Position{
		{Account: "Assets:Bank", BookValue: 100_000},                                               // $1,000.00
		{Account: "Assets:Art", Unit: "ART", Quantity: 1, UnitScale: 0, BookValue: 50_000},         // $500.00 cost, no price
		{Account: "Assets:Crypto", Unit: "BTC", Quantity: 100_000_000, UnitScale: 8, BookValue: 1}, // priced in JPY directly
	}
	prices := map[string]Price{
		"USD": price("USD", 150_000_000),         // ¥150 / USD
		"BTC": price("BTC", 9_000_000*1_000_000), // ¥9,000,000 / BTC
	}
	st := Value(positions, prices, "USD", 2, "JPY", 0, time.Time{})

	if st.Total != 150_000+75_000+9_000_000 {
		t.Fatalf("Total = %d, want %d", st.Total, 150_000+75_000+9_000_000)
	}
	if len(st.Unpriced) != 1 || st.Unpriced[0] != "ART" {
		t.Fatalf("Unpriced = %v, want [ART]", st.Unpriced)
	}
	for _, p := range st.Positions {
		if p.Currency != "USD" {
			t.Fatalf("position currency = %q, want the book's USD", p.Currency)
		}
		if p.Account == "Assets:Bank" && (p.BookValue != 150_000 || p.Value != 150_000) {
			t.Fatalf("converted cash = %+v", p)
		}
	}
}

// With no rate for the book's currency the book-value positions can't be
// put in the reporting currency: left out, the currency flagged. A priced
// unit still counts — its price is already in the reporting currency.
func TestValue_noRateLeavesBookValueOut(t *testing.T) {
	positions := []Position{
		{Account: "Assets:Bank", BookValue: 100_000},
		{Account: "Assets:Crypto", Unit: "BTC", Quantity: 100_000_000, UnitScale: 8, BookValue: 1},
	}
	prices := map[string]Price{"BTC": price("BTC", 9_000_000*1_000_000)}
	st := Value(positions, prices, "USD", 2, "JPY", 0, time.Time{})

	if st.Total != 9_000_000 {
		t.Fatalf("Total = %d, want only the priced BTC", st.Total)
	}
	if len(st.Unpriced) != 1 || st.Unpriced[0] != "USD" {
		t.Fatalf("Unpriced = %v, want [USD] (no rate)", st.Unpriced)
	}
	for _, p := range st.Positions {
		if p.Account == "Assets:Bank" && (p.Priced || p.Value != 0 || p.BookValue != 0) {
			t.Fatalf("unconvertible position should be left out, got %+v", p)
		}
	}
}

func TestValue_rounding(t *testing.T) {
	// 3 units @ scale 0, ¥0.50 each → 1.5 → 2 (half away from zero), JPY base.
	st := Value(
		[]Position{{Unit: "X", Quantity: 3, UnitScale: 0}},
		map[string]Price{"X": price("X", 500_000)},
		"JPY", 0, "JPY", 0, time.Time{},
	)
	if st.Total != 2 {
		t.Fatalf("Total = %d, want 2", st.Total)
	}
}

func TestValue_negativeRounding(t *testing.T) {
	st := Value(
		[]Position{{Unit: "X", Quantity: -3, UnitScale: 0}},
		map[string]Price{"X": price("X", 500_000)},
		"JPY", 0, "JPY", 0, time.Time{},
	)
	if st.Total != -2 {
		t.Fatalf("Total = %d, want -2", st.Total)
	}
}

func TestValue_largeNoOverflow(t *testing.T) {
	// quantity×price×10^scale overflows int64; big.Int must carry it.
	st := Value(
		[]Position{{Unit: "BTC", Quantity: 100_000_000_000_000, UnitScale: 8}},
		map[string]Price{"BTC": price("BTC", 10_000_000*1_000_000)},
		"JPY", 0, "JPY", 0, time.Time{},
	)
	if st.Total != 10_000_000_000_000 {
		t.Fatalf("Total = %d, want 10,000,000,000,000", st.Total)
	}
}

func TestAggregate_sumsAcrossBooks(t *testing.T) {
	asOf := time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC)
	// Two books, both valued in JPY. Book A holds BTC; book B holds BTC + an
	// unpriced unit. Aggregate sums totals, tags positions with their book,
	// and surfaces the union of unpriced units.
	a := Value(
		[]Position{{Account: "資産:暗号資産:BTC", Unit: "BTC", Quantity: 200000, UnitScale: 8}},
		map[string]Price{"BTC": price("BTC", 9_850_000*1_000_000)},
		"JPY", 0, "JPY", 0, asOf,
	) // ¥19,700
	b := Value(
		[]Position{
			{Account: "資産:暗号資産:BTC", Unit: "BTC", Quantity: 100000, UnitScale: 8},
			{Account: "資産:その他:ART", Unit: "ART", Quantity: 1, UnitScale: 0, BookValue: 1_000},
		},
		map[string]Price{"BTC": price("BTC", 9_850_000*1_000_000)},
		"JPY", 0, "JPY", 0, asOf,
	) // ¥9,850 priced, ART unpriced at its ¥1,000 book value

	agg := Aggregate("JPY", 0, asOf, []BookStatement{
		{BookID: "bk_a", Statement: a},
		{BookID: "bk_b", Statement: b},
	})

	if agg.Total != 19_700+9_850+1_000 {
		t.Fatalf("Total = %d, want %d", agg.Total, 19_700+9_850+1_000)
	}
	if len(agg.Unpriced) != 1 || agg.Unpriced[0] != "ART" {
		t.Fatalf("Unpriced = %v, want [ART]", agg.Unpriced)
	}
	// Positions sort by (unit, book, account): ART < BTC, then BTC by book.
	if len(agg.Positions) != 3 {
		t.Fatalf("len(Positions) = %d, want 3", len(agg.Positions))
	}
	if agg.Positions[0].Unit != "ART" || agg.Positions[0].Book != "bk_b" {
		t.Fatalf("position[0] = %+v, want ART/bk_b", agg.Positions[0])
	}
	if agg.Positions[1].Unit != "BTC" || agg.Positions[1].Book != "bk_a" {
		t.Fatalf("position[1] = %+v, want BTC/bk_a", agg.Positions[1])
	}
	if agg.Positions[2].Unit != "BTC" || agg.Positions[2].Book != "bk_b" {
		t.Fatalf("position[2] = %+v, want BTC/bk_b", agg.Positions[2])
	}
}

func TestAggregate_empty(t *testing.T) {
	asOf := time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC)
	agg := Aggregate("USD", 2, asOf, nil)
	if agg.Total != 0 || len(agg.Positions) != 0 || len(agg.Unpriced) != 0 {
		t.Fatalf("empty aggregate not zero: %+v", agg)
	}
	if agg.Excluded == nil {
		t.Fatalf("Excluded is nil; it must encode as [] for clients")
	}
	if agg.Currency != "USD" || agg.CurrencyScale != 2 {
		t.Fatalf("currency = %s/%d, want USD/2", agg.Currency, agg.CurrencyScale)
	}
}

// TestConvertCurrency pins the conversion-policy branches: same-currency
// identity, same-currency rescale (unit rate of 1), cross-currency via an ECB
// rate, and the "no usable rate" miss that returns ok=false so a caller drops
// the amount rather than under-counting it.
func TestConvertCurrency(t *testing.T) {
	rates := map[string]money.Decimal{"USD": money.NewDecimal(150, 0)}

	cases := []struct {
		name      string
		amount    int64
		fromCur   string
		fromScale int
		toCur     string
		toScale   int
		rates     map[string]money.Decimal
		want      int64
		wantOK    bool
	}{
		{"same currency same scale", 12345, "JPY", 0, "JPY", 0, nil, 12345, true},
		{"same currency rescale up", 100, "JPY", 0, "JPY", 2, nil, 10000, true},
		{"usd cents to yen", 1000, "USD", 2, "JPY", 0, rates, 1500, true},
		{"negative converts", -1000, "USD", 2, "JPY", 0, rates, -1500, true},
		{"missing rate drops", 1000, "EUR", 2, "JPY", 0, rates, 0, false},
		{"nil rates drops", 1000, "USD", 2, "JPY", 0, nil, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ConvertCurrency(tc.amount, tc.fromCur, tc.fromScale, tc.toCur, tc.toScale, tc.rates)
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("ConvertCurrency=%d,%v want %d,%v", got, ok, tc.want, tc.wantOK)
			}
		})
	}
}
