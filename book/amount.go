package book

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/irisbooks/iris/book/bookmsg"
)

const MaxAmountScale = 18

// ParseDecimalAmount converts a YAML scalar string into int64 minor
// units, given the book's scale (minor-unit exponent).
//
// Two accepted forms:
//
//	"1234"   → 1234 * 10^scale     // integer = whole units of currency
//	"12.34"  → 1234   (when scale=2) // decimal, up to `scale` fractional digits
//
// Examples (scale=2, USD-like):
//
//	"12"    → 1200      // $12.00
//	"12.34" → 1234      // $12.34
//	"12.3"  → 1230      // $12.30 (one fractional digit is fine, pads)
//	"12.345"→ error     // 3 fractional digits > scale=2
//
// Examples (scale=0, JPY-like):
//
//	"1000"  → 1000      // ¥1000
//	"1000.0"→ error     // any fractional with scale=0 is rejected
//
// Empty text is an error: a caller that allows an absent or null amount
// decides that before calling. Negative values are tolerated at the parse
// layer; downstream invariants reject them.
func ParseDecimalAmount(s string, scale int) (int64, error) {
	if scale < 0 || scale > MaxAmountScale {
		return 0, fmt.Errorf("amount scale must be between 0 and %d", MaxAmountScale)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("amount is empty")
	}

	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	} else if strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	if s == "" {
		return 0, fmt.Errorf("amount %q: missing digits after sign", s)
	}

	intPart, fracPart, hasDot := s, "", false
	if i := strings.IndexByte(s, '.'); i >= 0 {
		intPart, fracPart, hasDot = s[:i], s[i+1:], true
	}
	if intPart == "" && fracPart == "" {
		return 0, fmt.Errorf("amount %q: no digits", s)
	}
	if hasDot && fracPart == "" {
		return 0, fmt.Errorf("amount %q: trailing dot with no fractional digits", s)
	}
	if !allDigits(intPart) {
		return 0, fmt.Errorf("amount %q: non-digit in integer part", s)
	}
	if !allDigits(fracPart) {
		return 0, fmt.Errorf("amount %q: non-digit in fractional part", s)
	}
	if len(fracPart) > scale {
		return 0, fmt.Errorf("amount %q: %d fractional digit(s) exceeds scale=%d", s, len(fracPart), scale)
	}

	// Right-pad fractional with zeros so the combined string is exactly
	// scale digits wide on the fractional side. Then strip and parse the
	// whole thing as a single int64.
	if scale > 0 {
		for len(fracPart) < scale {
			fracPart += "0"
		}
	}
	combined := intPart + fracPart
	combined = strings.TrimLeft(combined, "0")
	if combined == "" {
		return 0, nil
	}

	// The magnitude is built unsigned: int64 reaches one further below zero
	// than above it, so the limit depends on the sign.
	limit := uint64(math.MaxInt64)
	if neg {
		limit++
	}
	var n uint64
	for _, r := range combined {
		d := uint64(r - '0')
		if n > (limit-d)/10 {
			return 0, fmt.Errorf("amount %q: overflows int64", s)
		}
		n = n*10 + d
	}
	if neg {
		return int64(-n), nil
	}
	return int64(n), nil
}

// FormatDecimalAmount renders int64 minor units as a YAML-friendly
// decimal string at exactly `scale` fractional digits.
//
//	scale=0:  1000 → "1000"
//	scale=2:  1234 → "12.34"
//	scale=2:  1200 → "12.00"   (trailing zeros preserved — scale dictates width)
//	scale=2:    50 →  "0.50"
//	scale=2:    -5 → "-0.05"
//
// The wide-fixed form is what the canonical writer emits so file
// round-trips are deterministic.
func FormatDecimalAmount(minor int64, scale int) string {
	if scale <= 0 {
		return strconv.FormatInt(minor, 10)
	}
	// Unsigned, so the most negative int64, which has no positive
	// counterpart, keeps its digits.
	neg := minor < 0
	magnitude := uint64(minor)
	if neg {
		magnitude = -magnitude
	}
	digits := strconv.FormatUint(magnitude, 10)
	// Left-pad so digits has at least scale+1 chars (one for the integer
	// part + scale fractional). Allows splitting at position len-scale.
	for len(digits) <= scale {
		digits = "0" + digits
	}
	out := digits[:len(digits)-scale] + "." + digits[len(digits)-scale:]
	if neg {
		out = "-" + out
	}
	return out
}

// FormatDecimalDigits is FormatDecimalAmount for an integer of any size,
// given as its decimal digits with an optional leading minus (a big.Int's
// String, a JSON number): "5499" at 2 is "54.99", "-5" at 2 is "-0.05".
func FormatDecimalDigits(minor string, scale int) (string, error) {
	if scale < 0 || scale > MaxAmountScale {
		return "", fmt.Errorf("amount scale must be between 0 and %d", MaxAmountScale)
	}
	neg := strings.HasPrefix(minor, "-")
	digits := strings.TrimPrefix(minor, "-")
	if digits == "" || !allDigits(digits) {
		return "", fmt.Errorf("%q is not a minor-unit integer", minor)
	}
	digits = strings.TrimLeft(digits, "0")
	if digits == "" {
		neg = false
	}
	if scale > 0 {
		for len(digits) <= scale {
			digits = "0" + digits
		}
		digits = digits[:len(digits)-scale] + "." + digits[len(digits)-scale:]
	} else if digits == "" {
		digits = "0"
	}
	if neg {
		digits = "-" + digits
	}
	return digits, nil
}

// checkDecimalText reports whether s is written as a journal amount is,
// read at the precision s itself shows. Where the book's scale isn't known,
// this checks the form; a book with fewer fractional digits still refuses
// the extra ones.
func checkDecimalText(s string) error {
	scale := 0
	if i := strings.IndexByte(s, '.'); i >= 0 {
		scale = min(len(s)-i-1, MaxAmountScale)
	}
	_, err := ParseDecimalAmount(s, scale)
	return err
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// messageAmountArgs names the arguments of a message that are minor-unit
// amounts.
var messageAmountArgs = map[bookmsg.Code][]string{
	bookmsg.LineImbalance:     {"debits", "credits", "diff"},
	bookmsg.UnbalancedJournal: {"debits", "credits", "net"},
}

// MessageAmountArgs returns args with the message's minor-unit amounts
// written as decimals at scale, the way journal files write them ("32.40",
// not 3240). Journal checks run without the book's scale, so a caller that
// knows it converts before rendering. Other messages come back unchanged.
func MessageAmountArgs(code bookmsg.Code, args map[string]any, scale int) map[string]any {
	keys := messageAmountArgs[code]
	if len(keys) == 0 {
		return args
	}
	out := make(map[string]any, len(args))
	for k, v := range args {
		out[k] = v
	}
	for _, k := range keys {
		if n, ok := out[k].(int64); ok {
			out[k] = FormatDecimalAmount(n, scale)
		}
	}
	return out
}
