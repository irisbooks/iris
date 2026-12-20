package networth

import (
	"testing"
	"time"
)

var (
	moversD1 = time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC)
	moversD2 = time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC)
)

// pos is a tiny holding constructor for the movers tests.
func pos(account, unit string, qty int64, scale int) Position {
	return Position{Account: account, Unit: unit, Quantity: qty, UnitScale: scale}
}

// TestMovers_priceOnly: same quantity, the price rose — all price effect.
func TestMovers_priceOnly(t *testing.T) {
	// 0.002 BTC (qty 200000 @ scale 8). ¥9,000,000 → ¥9,850,000 per BTC.
	// value: 18,000 → 19,700, Δ +1,700, entirely revaluation.
	holding := []Position{pos("資産:暗号資産:BTC", "BTC", 200000, 8)}
	prev := Value(holding, map[string]Price{"BTC": price("BTC", 9_000_000*1_000_000)}, "JPY", 0, "JPY", 0, moversD1)
	curr := Value(holding, map[string]Price{"BTC": price("BTC", 9_850_000*1_000_000)}, "JPY", 0, "JPY", 0, moversD2)

	res := Movers(curr, prev)
	if res.DeltaMinor != 1_700 || res.PrevTotal != 18_000 || res.CurrTotal != 19_700 {
		t.Fatalf("totals: delta=%d prev=%d curr=%d", res.DeltaMinor, res.PrevTotal, res.CurrTotal)
	}
	if len(res.Movers) != 1 {
		t.Fatalf("movers = %d, want 1: %+v", len(res.Movers), res.Movers)
	}
	m := res.Movers[0]
	if m.DeltaMinor != 1_700 || m.PriceEffect != 1_700 || m.QuantityEffect != 0 {
		t.Fatalf("mover = %+v", m)
	}
	if m.Kind != MoverPrice {
		t.Fatalf("kind = %s, want PRICE", m.Kind)
	}
}

// TestMovers_flow: quantity AND price changed — split into flow (at old price)
// + revaluation (at new quantity), summing to the delta exactly.
func TestMovers_flow(t *testing.T) {
	// 0.002 BTC @ ¥9,000,000 (18,000) → 0.003 BTC @ ¥9,850,000 (29,550).
	prev := Value([]Position{pos("A", "BTC", 200000, 8)}, map[string]Price{"BTC": price("BTC", 9_000_000*1_000_000)}, "JPY", 0, "JPY", 0, moversD1)
	curr := Value([]Position{pos("A", "BTC", 300000, 8)}, map[string]Price{"BTC": price("BTC", 9_850_000*1_000_000)}, "JPY", 0, "JPY", 0, moversD2)

	res := Movers(curr, prev)
	if len(res.Movers) != 1 {
		t.Fatalf("movers = %d, want 1", len(res.Movers))
	}
	m := res.Movers[0]
	// flow = +0.001 BTC @ old ¥9,000,000 = +9,000; revaluation = 0.003×850,000 = 2,550.
	if m.QuantityEffect != 9_000 || m.PriceEffect != 2_550 {
		t.Fatalf("effects: qty=%d price=%d (want 9000 / 2550)", m.QuantityEffect, m.PriceEffect)
	}
	if m.QuantityEffect+m.PriceEffect != m.DeltaMinor {
		t.Fatalf("effects don't sum to delta: %d + %d != %d", m.QuantityEffect, m.PriceEffect, m.DeltaMinor)
	}
	if m.Kind != MoverFlow {
		t.Fatalf("kind = %s, want FLOW", m.Kind)
	}
}

// TestMovers_newAndClosed: a holding that first appears (NEW) and one that
// disappears (CLOSED) are both surfaced, attributed wholly to the flow.
func TestMovers_newAndClosed(t *testing.T) {
	prev := Value([]Position{pos("A", "OLD", 1, 0)}, map[string]Price{"OLD": price("OLD", 5_000*1_000_000)}, "JPY", 0, "JPY", 0, moversD1)
	curr := Value([]Position{pos("A", "NEW", 1, 0)}, map[string]Price{"NEW": price("NEW", 8_000*1_000_000)}, "JPY", 0, "JPY", 0, moversD2)

	res := Movers(curr, prev)
	if len(res.Movers) != 2 {
		t.Fatalf("movers = %d, want 2: %+v", len(res.Movers), res.Movers)
	}
	byUnit := map[string]Mover{}
	for _, m := range res.Movers {
		byUnit[m.Unit] = m
	}
	if n := byUnit["NEW"]; n.Kind != MoverNew || n.DeltaMinor != 8_000 || n.QuantityEffect != 8_000 {
		t.Fatalf("NEW mover = %+v", n)
	}
	if o := byUnit["OLD"]; o.Kind != MoverClosed || o.DeltaMinor != -5_000 || o.QuantityEffect != -5_000 {
		t.Fatalf("CLOSED mover = %+v", o)
	}
}

// TestMovers_partitionAndRanking: every mover's delta sums to the headline
// change, zero-change holdings drop out, and the list ranks by |delta|.
func TestMovers_partitionAndRanking(t *testing.T) {
	prices1 := map[string]Price{
		"BTC":  price("BTC", 9_000_000*1_000_000),
		"USD":  price("USD", 150*1_000_000),
		"FLAT": price("FLAT", 100*1_000_000),
	}
	prices2 := map[string]Price{
		"BTC":  price("BTC", 9_850_000*1_000_000), // +850k/BTC
		"USD":  price("USD", 145*1_000_000),       // −5/USD
		"FLAT": price("FLAT", 100*1_000_000),      // unchanged
	}
	holdings := []Position{
		pos("A", "BTC", 200000, 8), // 0.002 BTC
		pos("B", "USD", 100_00, 2), // 100.00 USD
		pos("C", "FLAT", 10, 0),    // unchanged unit
	}
	prev := Value(holdings, prices1, "JPY", 0, "JPY", 0, moversD1)
	curr := Value(holdings, prices2, "JPY", 0, "JPY", 0, moversD2)

	res := Movers(curr, prev)
	// FLAT is unchanged → dropped. BTC +1,700, USD −500.
	if len(res.Movers) != 2 {
		t.Fatalf("movers = %d, want 2 (FLAT dropped): %+v", len(res.Movers), res.Movers)
	}
	if res.Movers[0].Unit != "BTC" {
		t.Fatalf("ranking: first = %s, want BTC (|1700| > |500|)", res.Movers[0].Unit)
	}
	var sum int64
	for _, m := range res.Movers {
		sum += m.DeltaMinor
	}
	if sum != res.DeltaMinor {
		t.Fatalf("movers partition: Σdelta=%d but headline=%d", sum, res.DeltaMinor)
	}
}

// TestMovers_carriesPeriodBounds: the result echoes the two statement dates.
func TestMovers_carriesPeriodBounds(t *testing.T) {
	prev := Value(nil, nil, "JPY", 0, "JPY", 0, moversD1)
	curr := Value(nil, nil, "JPY", 0, "JPY", 0, moversD2)
	res := Movers(curr, prev)
	if !res.AsOf.Equal(moversD2) || !res.ComparedTo.Equal(moversD1) {
		t.Fatalf("bounds: asOf=%s comparedTo=%s", res.AsOf, res.ComparedTo)
	}
	if res.Currency != "JPY" || len(res.Movers) != 0 {
		t.Fatalf("empty result wrong: %+v", res)
	}
}

// TestMovers_acrossYearBoundaryIsNotASale: the same holding sits in last
// year's book at the prior month-end and in this year's book now (the
// year-end copied it over). Keyed by (account, unit) across books, that is
// one position whose price moved — not a sale in one book and a purchase in
// the other.
func TestMovers_acrossYearBoundaryIsNotASale(t *testing.T) {
	btc := []Position{pos("資産:暗号資産:BTC", "BTC", 200000, 8)}
	cash := []Position{{Account: "資産:普通預金", BookValue: 1_000_000}}
	prevPrices := map[string]Price{"BTC": price("BTC", 9_000_000*1_000_000)}
	currPrices := map[string]Price{"BTC": price("BTC", 9_850_000*1_000_000)}

	prev := Aggregate("JPY", 0, moversD1, []BookStatement{
		{BookID: "bk_2025", Statement: Value(append(btc, cash...), prevPrices, "JPY", 0, "JPY", 0, moversD1)},
	})
	curr := Aggregate("JPY", 0, moversD2, []BookStatement{
		{BookID: "bk_2026", Statement: Value(append(btc, cash...), currPrices, "JPY", 0, "JPY", 0, moversD2)},
	})

	res := Movers(curr, prev)
	if len(res.Movers) != 1 {
		t.Fatalf("movers = %+v, want only the BTC revaluation (cash unchanged)", res.Movers)
	}
	m := res.Movers[0]
	if m.Unit != "BTC" || m.Kind != MoverPrice || m.PriceEffect != 1_700 || m.QuantityEffect != 0 {
		t.Fatalf("mover = %+v, want a PRICE move of 1,700", m)
	}
}

// TestMovers_sumsAcrossBooks: two counted books holding the same position
// read as one mover keyed by (account, unit).
func TestMovers_sumsAcrossBooks(t *testing.T) {
	cash := func(v int64) []Position { return []Position{{Account: "資産:普通預金", BookValue: v}} }
	prev := Aggregate("JPY", 0, moversD1, []BookStatement{
		{BookID: "bk_a", Statement: Value(cash(100), nil, "JPY", 0, "JPY", 0, moversD1)},
		{BookID: "bk_b", Statement: Value(cash(200), nil, "JPY", 0, "JPY", 0, moversD1)},
	})
	curr := Aggregate("JPY", 0, moversD2, []BookStatement{
		{BookID: "bk_a", Statement: Value(cash(150), nil, "JPY", 0, "JPY", 0, moversD2)},
		{BookID: "bk_b", Statement: Value(cash(200), nil, "JPY", 0, "JPY", 0, moversD2)},
	})
	res := Movers(curr, prev)
	if len(res.Movers) != 1 {
		t.Fatalf("movers = %+v, want one", res.Movers)
	}
	m := res.Movers[0]
	if m.PrevValue != 300 || m.CurrValue != 350 || m.DeltaMinor != 50 {
		t.Fatalf("mover = %+v, want 300 → 350", m)
	}
}

// TestMovers_bookValueIsFlow: a position valued at book value has no price
// to split by, so its whole change is flow — including an unpriced unit.
func TestMovers_bookValueIsFlow(t *testing.T) {
	prev := Value([]Position{
		{Account: "資産:普通預金", BookValue: 1_000_000},
		{Account: "資産:株式", Unit: "7203", Quantity: 100, BookValue: 250_000},
	}, nil, "JPY", 0, "JPY", 0, moversD1)
	curr := Value([]Position{
		{Account: "資産:普通預金", BookValue: 900_000},
		{Account: "資産:株式", Unit: "7203", Quantity: 200, BookValue: 500_000},
	}, nil, "JPY", 0, "JPY", 0, moversD2)

	res := Movers(curr, prev)
	if len(res.Movers) != 2 {
		t.Fatalf("movers = %+v, want 2", res.Movers)
	}
	for _, m := range res.Movers {
		if m.Kind != MoverFlow || m.QuantityEffect != m.DeltaMinor || m.PriceEffect != 0 {
			t.Fatalf("book-value mover = %+v, want all flow", m)
		}
	}
	if res.DeltaMinor != 150_000 {
		t.Fatalf("delta = %d, want 150,000", res.DeltaMinor)
	}
}
