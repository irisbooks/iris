// Package display puts the engine's figures in the shape a person reads:
// amounts with their currency and grouping, and the chart of accounts as the
// screens list it. Nothing in the engine depends on it.
package display

import (
	"fmt"
	"strings"
)

// currencySymbols maps a handful of well-known currencies to a single
// display glyph. Anything not in the table renders as
// `12.34 XYZ` (numeric value + space + ISO code), which is honest and
// readable for any currency we haven't curated.
var currencySymbols = map[string]string{
	"JPY": "¥",
	"USD": "$",
	"EUR": "€",
	"GBP": "£",
	"KRW": "₩",
}

// FormatAmount renders an integer minor-unit amount as a human-readable
// string. The single source of truth used by every CLI display + CSV
// export site; the frontend has its own mirror in components/utils.ts.
//
//	FormatAmount(1234, "JPY", 0) → "¥1,234"
//	FormatAmount(1234, "USD", 2) → "$12.34"
//	FormatAmount(1234, "EUR", 2) → "€12.34"
//	FormatAmount(50,   "USD", 2) → "$0.50"
//	FormatAmount(-5,   "USD", 2) → "-$0.05"
//	FormatAmount(1234, "XYZ", 2) → "12.34 XYZ"
func FormatAmount(minor int64, currency string, scale int) string {
	neg := minor < 0
	if neg {
		minor = -minor
	}
	body := numberWithScale(minor, scale)
	sym, ok := currencySymbols[currency]
	if !ok {
		// Unknown currency: numeric value + space + ISO code. Negative
		// sign goes in front of the number, before the symbol-less form.
		if neg {
			return "-" + body + " " + currency
		}
		return body + " " + currency
	}
	if neg {
		return "-" + sym + body
	}
	return sym + body
}

// numberWithScale renders a positive int64 minor-unit amount with
// thousands grouping on the integer part and exactly `scale` fractional
// digits. Mirrors FormatDecimalAmount but adds the thousand separator.
func numberWithScale(positive int64, scale int) string {
	if scale <= 0 {
		return groupThousands(positive)
	}
	digits := fmt.Sprintf("%d", positive)
	for len(digits) <= scale {
		digits = "0" + digits
	}
	intPart := digits[:len(digits)-scale]
	fracPart := digits[len(digits)-scale:]
	n, _ := parsePositiveInt64(intPart)
	return groupThousands(n) + "." + fracPart
}

func parsePositiveInt64(s string) (int64, error) {
	var n int64
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("not a positive integer: %q", s)
		}
		n = n*10 + int64(r-'0')
	}
	return n, nil
}

// groupThousands returns the absolute integer n with comma-separated thousand
// groups: 1000 → "1,000", 1234567 → "1,234,567".
func groupThousands(n int64) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	pre := len(s) % 3
	if pre > 0 {
		b.WriteString(s[:pre])
		if len(s) > pre {
			b.WriteString(",")
		}
	}
	for i := pre; i < len(s); i += 3 {
		b.WriteString(s[i : i+3])
		if i+3 < len(s) {
			b.WriteString(",")
		}
	}
	return b.String()
}
