package money

import (
	"errors"
	"math"
	"math/big"
	"testing"
)

var edges = []int64{0, 1, -1, 2, -2, 7, -7, 1000, -1000, math.MaxInt64, math.MaxInt64 - 1, math.MinInt64, math.MinInt64 + 1, math.MaxInt64/2 + 1, math.MinInt64/2 - 1}

// checked compares a result with the exact one: the same number when an
// int64 holds it, ErrOverflow when none does.
func checked(t *testing.T, what string, got int64, err error, exact *big.Int) {
	t.Helper()
	if !exact.IsInt64() {
		if !errors.Is(err, ErrOverflow) || got != 0 {
			t.Fatalf("%s = %d, %v; the exact result %s doesn't fit", what, got, err, exact)
		}
		return
	}
	if err != nil || got != exact.Int64() {
		t.Fatalf("%s = %d, %v; want %s", what, got, err, exact)
	}
}

func checkSums(t *testing.T, a, b int64) {
	x, y := big.NewInt(a), big.NewInt(b)
	got, err := Add(a, b)
	checked(t, "Add", got, err, new(big.Int).Add(x, y))
	got, err = Sub(a, b)
	checked(t, "Sub", got, err, new(big.Int).Sub(x, y))
	got, err = Neg(a)
	checked(t, "Neg", got, err, new(big.Int).Neg(x))
}

func checkRatio(t *testing.T, a, b, d int64) {
	if d <= 0 {
		if _, err := MulDiv(a, b, d, Down); err == nil {
			t.Fatalf("a denominator of %d accepted", d)
		}
		return
	}
	exact := new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(a), big.NewInt(b)), big.NewInt(d))
	size := new(big.Rat).Abs(exact)
	floor := new(big.Int).Quo(size.Num(), size.Denom())
	for _, rounding := range []Rounding{Down, Up, HalfAway} {
		want := new(big.Int).Set(floor)
		left := new(big.Rat).Sub(size, new(big.Rat).SetInt(floor))
		if rounding == Up && left.Sign() > 0 || rounding == HalfAway && left.Cmp(big.NewRat(1, 2)) >= 0 {
			want.Add(want, big.NewInt(1))
		}
		if exact.Sign() < 0 {
			want.Neg(want)
		}
		got, err := MulDiv(a, b, d, rounding)
		checked(t, "MulDiv", got, err, want)
	}
}

func TestEdges(t *testing.T) {
	for _, a := range edges {
		for _, b := range edges {
			checkSums(t, a, b)
			for _, d := range edges {
				checkRatio(t, a, b, d)
			}
		}
	}
}

func FuzzExact(f *testing.F) {
	f.Add(int64(3), int64(5), int64(2))
	f.Fuzz(func(t *testing.T, a, b, d int64) {
		checkSums(t, a, b)
		checkRatio(t, a, b, d)
	})
}
