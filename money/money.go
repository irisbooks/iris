// Package money does exact arithmetic on amounts and quantities held as
// integers in their smallest unit. Every operation that can leave the range
// of an int64 says so: a figure is right or it is an error, never wrapped.
package money

import (
	"errors"
	"math"
	"math/big"
)

// ErrOverflow is a result too large for iris to hold.
var ErrOverflow = errors.New("amount overflow: the result is too large to hold exactly")

// Add returns a + b.
func Add(a, b int64) (int64, error) {
	if b > 0 && a > math.MaxInt64-b || b < 0 && a < math.MinInt64-b {
		return 0, ErrOverflow
	}
	return a + b, nil
}

// Sub returns a - b.
func Sub(a, b int64) (int64, error) {
	if b < 0 && a > math.MaxInt64+b || b > 0 && a < math.MinInt64+b {
		return 0, ErrOverflow
	}
	return a - b, nil
}

// Neg returns -a. The smallest int64 has no positive counterpart.
func Neg(a int64) (int64, error) { return Sub(0, a) }

// Rounding says which way a ratio between two units goes.
type Rounding int

const (
	Down     Rounding = iota // toward zero
	Up                       // away from zero
	HalfAway                 // to the nearest, a half away from zero
)

// MulDiv returns a × b ÷ denominator, rounded once at the end. The product
// may be larger than an int64. denominator must be positive.
func MulDiv(a, b, denominator int64, rounding Rounding) (int64, error) {
	return Ratio(new(big.Int).Mul(big.NewInt(a), big.NewInt(b)), big.NewInt(denominator), rounding)
}

// Ratio returns numerator ÷ denominator, rounded, for a product of more than
// two factors. denominator must be positive.
func Ratio(numerator, denominator *big.Int, rounding Rounding) (int64, error) {
	if denominator.Sign() <= 0 {
		return 0, errors.New("a ratio needs a positive denominator")
	}
	q, r := new(big.Int).QuoRem(numerator, denominator, new(big.Int))
	away := false
	switch rounding {
	case Up:
		away = r.Sign() != 0
	case HalfAway:
		away = new(big.Int).Lsh(new(big.Int).Abs(r), 1).Cmp(denominator) >= 0
	}
	if away {
		q.Add(q, big.NewInt(int64(numerator.Sign())))
	}
	if !q.IsInt64() {
		return 0, ErrOverflow
	}
	return q.Int64(), nil
}

// Pow10 is 10^n, for a scale.
func Pow10(n int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
}
