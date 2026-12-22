package money

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// MaxDecimalPlaces is how many decimal places a Decimal can have.
const MaxDecimalPlaces = 18

// Decimal is an exact decimal number, such as a price or an exchange rate:
// what one whole unit is worth. It is written and read as text ("0.00001234"),
// and equal numbers are ==, however many zeros they were written with.
type Decimal struct {
	digits int64 // the number without its point
	places int   // how many of the digits are after it; no trailing zeros
}

// NewDecimal is digits ÷ 10^places: NewDecimal(15550, 2) is 155.5.
func NewDecimal(digits int64, places int) Decimal {
	for places > 0 && digits%10 == 0 {
		digits, places = digits/10, places-1
	}
	return Decimal{digits, places}
}

// ParseDecimal reads a plain decimal number: an optional sign, digits, and at
// most MaxDecimalPlaces decimal places after zeros at the end are dropped.
func ParseDecimal(text string) (Decimal, error) {
	whole, fraction, point := strings.Cut(text, ".")
	number := strings.TrimLeft(whole, "+-")
	if len(whole)-len(number) > 1 || number == "" && fraction == "" || point && fraction == "" || strings.Trim(number+fraction, "0123456789") != "" {
		return Decimal{}, fmt.Errorf("%q is not a decimal number", text)
	}
	fraction = strings.TrimRight(fraction, "0")
	if len(fraction) > MaxDecimalPlaces {
		return Decimal{}, fmt.Errorf("%q has more than %d decimal places", text, MaxDecimalPlaces)
	}
	digits, err := strconv.ParseInt(whole+fraction, 10, 64)
	if err != nil {
		return Decimal{}, fmt.Errorf("%q has too many digits to hold exactly", text)
	}
	return NewDecimal(digits, len(fraction)), nil
}

func (d Decimal) String() string {
	digits := strconv.FormatInt(d.digits, 10)
	if d.places == 0 {
		return digits
	}
	sign := ""
	if d.digits < 0 {
		sign, digits = "-", digits[1:]
	}
	if missing := d.places + 1 - len(digits); missing > 0 {
		digits = strings.Repeat("0", missing) + digits
	}
	return sign + digits[:len(digits)-d.places] + "." + digits[len(digits)-d.places:]
}

// Sign is -1, 0 or 1.
func (d Decimal) Sign() int    { return big.NewInt(d.digits).Sign() }
func (d Decimal) IsZero() bool { return d.digits == 0 }

func (d Decimal) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

func (d *Decimal) UnmarshalText(text []byte) (err error) {
	*d, err = ParseDecimal(string(text))
	return err
}

// At is d as an integer with places decimal places. A number with more of
// them is an error, never rounded.
func (d Decimal) At(places int) (int64, error) {
	if d.places > places {
		return 0, fmt.Errorf("%s has more than %d decimal places", d, places)
	}
	return Ratio(new(big.Int).Mul(big.NewInt(d.digits), Pow10(places-d.places)), big.NewInt(1), Down)
}

// Value is what quantity is worth at d each, half away from zero: quantity
// has scale decimal places, and the result has toScale.
func (d Decimal) Value(quantity int64, scale, toScale int) (int64, error) {
	n := new(big.Int).Mul(big.NewInt(quantity), big.NewInt(d.digits))
	return Ratio(n.Mul(n, Pow10(toScale)), Pow10(scale+d.places), HalfAway)
}
