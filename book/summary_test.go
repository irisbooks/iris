package book

import (
	"strings"
	"testing"
)

func TestBodySummary(t *testing.T) {
	long := strings.Repeat("あ", SummaryMaxRunes+5)
	for _, tc := range []struct{ body, want string }{
		{"", ""},
		{"\n\n  \n", ""},
		{"Shop and studio rent.", "Shop and studio rent."},
		{"\n\n店舗兼事務所の家賃。\n二行目", "店舗兼事務所の家賃。"},
		{"## Invoice 2026-10\r\nTo: Northwind", "Invoice 2026-10"},
		{"#\n\nAfter an empty heading", "After an empty heading"},
		{long, strings.Repeat("あ", SummaryMaxRunes) + "…"},
	} {
		if got := BodySummary(tc.body); got != tc.want {
			t.Errorf("BodySummary(%q) = %q, want %q", tc.body, got, tc.want)
		}
	}
	// The stored prefix summarizes like the whole body.
	body := []rune("短い一行目。\n" + strings.Repeat("x", 3*SummaryPrefixChars))
	if got := BodySummary(string(body[:SummaryPrefixChars])); got != BodySummary(string(body)) {
		t.Errorf("prefix summary %q differs from %q", got, BodySummary(string(body)))
	}
}
