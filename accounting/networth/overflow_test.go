package networth

import (
	"math"
	"slices"
	"testing"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/money"
)

func overflowed(st Statement) []string {
	for _, d := range st.Diagnostics {
		if d.Code == accounting.DiagAmountOverflow {
			return d.Accounts
		}
	}
	return nil
}

// A value too large to hold is left out of the total and named; the others
// still count.
func TestValueLeavesOutWhatItCannotHold(t *testing.T) {
	prices := map[string]Price{"BIG": price("BIG", math.MaxInt64), "BTC": price("BTC", 9_850_000*1_000_000)}
	st := Value([]Position{
		pos("Assets:Big", "BIG", math.MaxInt64, 0),
		pos("Assets:BTC", "BTC", 200000, 8),
	}, prices, "JPY", 0, "JPY", 0, moversD1)
	if st.Total != 19_700 || !slices.Equal(overflowed(st), []string{"Assets:Big"}) {
		t.Errorf("total %d, left out %v", st.Total, overflowed(st))
	}
	for _, p := range st.Positions {
		if p.Priced != (p.Account == "Assets:BTC") || !p.Priced && p.Value != 0 {
			t.Errorf("position %+v", p)
		}
	}
	if len(st.Unpriced) != 0 {
		t.Errorf("unpriced = %v; the price exists", st.Unpriced)
	}
}

func cash(account string, amount int64) Position {
	return Position{Account: account, Quantity: amount, BookValue: amount}
}

func TestTotalsStayWithinRange(t *testing.T) {
	const half = math.MaxInt64 / 2
	value := func(positions ...Position) Statement {
		return Value(positions, nil, "JPY", 0, "JPY", 0, moversD1)
	}
	if st := value(cash("Assets:A", half)); st.Total != half || overflowed(st) != nil {
		t.Errorf("the largest total: %d, left out %v", st.Total, overflowed(st))
	}
	st := value(cash("Assets:A", half), cash("Assets:B", 1), cash("Assets:C", math.MinInt64))
	if st.Total != half || !slices.Equal(overflowed(st), []string{"Assets:B", "Assets:C"}) {
		t.Errorf("total %d, left out %v", st.Total, overflowed(st))
	}

	// Books that each fit may not fit together, and what one left out stays
	// named.
	both := Aggregate("JPY", 0, moversD1, []BookStatement{
		{BookID: "one", Statement: st},
		{BookID: "two", Statement: value(cash("Assets:D", 5))},
	})
	if both.Total != half || !slices.Equal(overflowed(both), []string{"Assets:B", "Assets:C", "Assets:D"}) {
		t.Errorf("aggregate total %d, left out %v", both.Total, overflowed(both))
	}

	// The difference between two extreme statements still fits.
	down := value(cash("Assets:A", -half))
	if m := Movers(down, value(cash("Assets:A", half))); m.DeltaMinor != -2*half {
		t.Errorf("delta = %d; want %d", m.DeltaMinor, -2*half)
	}
}

func TestConvertCurrencyRefusesWhatItCannotHold(t *testing.T) {
	rates := map[string]money.Decimal{"USD": money.NewDecimal(1555, 1)}
	// 9.2e16 dollars × 155.5 is above an int64's 9.2e18.
	if got, ok := ConvertCurrency(math.MaxInt64, "USD", 2, "JPY", 0, rates); ok {
		t.Errorf("converted to %d", got)
	}
	if got, ok := ConvertCurrency(math.MaxInt64, "JPY", 0, "JPY", 2, nil); ok {
		t.Errorf("rescaled to %d", got)
	}
}
