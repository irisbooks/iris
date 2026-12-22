package book

import "fmt"

// Amounts and quantities are int64 counts of their smallest unit, so each
// decimal place a scale allows divides the largest value by ten.

// MaxCurrencyScale is the most decimal places a currency amount may have, in
// a book's currency or a reporting currency. At 8, bitcoin's satoshi, one
// amount still reaches about 92 billion.
const MaxCurrencyScale = 8

// MaxUnitScale is the most decimal places a declared unit's quantities may
// have.
const MaxUnitScale = MaxAmountScale

// ScaleError is a scale outside the range its kind allows.
type ScaleError struct {
	Scale, Max int
	Unit       bool // a unit's scale; otherwise a currency's
}

func (e *ScaleError) Error() string {
	kind := "a currency's"
	if e.Unit {
		kind = "a unit's"
	}
	return fmt.Sprintf("scale %d: %s scale must be between 0 and %d", e.Scale, kind, e.Max)
}

// CheckCurrencyScale refuses a currency scale outside 0 to MaxCurrencyScale.
// Creating, reading and validating a book all use it, so a book one of them
// accepts the others accept too.
func CheckCurrencyScale(scale int) error {
	if scale < 0 || scale > MaxCurrencyScale {
		return &ScaleError{Scale: scale, Max: MaxCurrencyScale}
	}
	return nil
}

// CheckUnitScale refuses a unit scale outside 0 to MaxUnitScale.
func CheckUnitScale(scale int) error {
	if scale < 0 || scale > MaxUnitScale {
		return &ScaleError{Scale: scale, Max: MaxUnitScale, Unit: true}
	}
	return nil
}
