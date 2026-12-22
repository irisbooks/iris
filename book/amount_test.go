package book

import (
	jsonv2 "encoding/json/v2"
	"fmt"
	"testing"

	"github.com/irisbooks/iris/book/bookmsg"
)

func TestParseDecimalAmount(t *testing.T) {
	cases := []struct {
		name  string
		in    string
		scale int
		want  int64
	}{
		// scale=0 (JPY-like): integer is whole units; no fractional allowed.
		{"jpy_integer", "1000", 0, 1000},
		{"jpy_zero", "0", 0, 0},
		{"jpy_negative", "-1000", 0, -1000},

		// scale=2 (USD-like): integer = whole dollars; decimal ≤ 2 frac digits.
		{"usd_integer_is_whole", "12", 2, 1200},
		{"usd_decimal", "12.34", 2, 1234},
		{"usd_one_decimal_pads", "12.3", 2, 1230},
		{"usd_zero_cents", "12.00", 2, 1200},
		{"usd_sub_unit", "0.50", 2, 50},
		{"usd_sub_unit_no_lead", ".50", 2, 50},
		{"usd_negative", "-12.34", 2, -1234},
		{"usd_zero", "0", 2, 0},
		{"usd_zero_decimal", "0.00", 2, 0},
		{"usd_thousands_no_separator", "1234567.89", 2, 123456789},

		// scale=3 (BHD-like).
		{"bhd_integer_is_whole", "5", 3, 5000},
		{"bhd_decimal_three", "5.123", 3, 5123},
		{"bhd_decimal_one", "5.1", 3, 5100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseDecimalAmount(tc.in, tc.scale)
			if err != nil {
				t.Fatalf("ParseDecimalAmount(%q, %d) = err %v; want %d", tc.in, tc.scale, err, tc.want)
			}
			if got != tc.want {
				t.Errorf("ParseDecimalAmount(%q, %d) = %d; want %d", tc.in, tc.scale, got, tc.want)
			}
		})
	}
}

func TestParseDecimalAmount_Errors(t *testing.T) {
	cases := []struct {
		name  string
		in    string
		scale int
	}{
		{"jpy_decimal_rejected", "12.5", 0},
		{"empty", "", 0},
		{"blank", "  ", 2},
		{"too_many_frac_digits_usd", "12.345", 2},
		{"trailing_dot", "12.", 2},
		{"non_digit", "12a", 2},
		{"sign_only", "-", 2},
		{"double_dot", "12..3", 2},
		{"negative_scale", "1", -1},
		{"unsupported_scale", "1", MaxAmountScale + 1},
		{"unbounded_scale", "1", int(^uint(0) >> 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseDecimalAmount(tc.in, tc.scale)
			if err == nil {
				t.Errorf("ParseDecimalAmount(%q, %d) returned no error; want error", tc.in, tc.scale)
			}
		})
	}
}

func TestUnitPrecisionBoundsMatchSourceAndProjection(t *testing.T) {
	for _, scale := range []int{-1, MaxAmountScale + 1, int(^uint(0) >> 1)} {
		config := []byte(fmt.Sprintf("schema_version: 1\nunits: [{symbol: CUSTOM, scale: %d}]\n", scale))
		if _, err := ParseConfigBytes(config); err == nil {
			t.Fatal("source accepted unsupported precision", scale)
		}
		var unit UnitDef
		if err := jsonv2.Unmarshal([]byte(fmt.Sprintf(`{"symbol":"CUSTOM","scale":%d}`, scale)), &unit); err == nil {
			t.Fatal("projection accepted unsupported precision", scale)
		}
	}
	if got, err := ParseDecimalAmount("0.000000000000000001", MaxAmountScale); err != nil || got != 1 {
		t.Fatal("maximum supported precision was lost", got, err)
	}
}

func TestFormatDecimalAmount(t *testing.T) {
	cases := []struct {
		name  string
		minor int64
		scale int
		want  string
	}{
		{"jpy_thousand", 1000, 0, "1000"},
		{"jpy_zero", 0, 0, "0"},
		{"jpy_negative", -1000, 0, "-1000"},

		{"usd_dollars_and_cents", 1234, 2, "12.34"},
		{"usd_whole_dollars", 1200, 2, "12.00"},
		{"usd_sub_dollar", 50, 2, "0.50"},
		{"usd_zero", 0, 2, "0.00"},
		{"usd_negative_sub_dollar", -5, 2, "-0.05"},
		{"usd_negative_dollars", -1234, 2, "-12.34"},

		{"bhd_full", 5123, 3, "5.123"},
		{"bhd_whole", 5000, 3, "5.000"},
		{"bhd_small", 1, 3, "0.001"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FormatDecimalAmount(tc.minor, tc.scale); got != tc.want {
				t.Errorf("FormatDecimalAmount(%d, %d) = %q; want %q", tc.minor, tc.scale, got, tc.want)
			}
		})
	}
}

func TestAmountRoundTrip(t *testing.T) {
	scales := []int{0, 2, 3}
	values := []int64{0, 1, 5, 50, 100, 1234, -1234, 999999, -999999}
	for _, s := range scales {
		for _, v := range values {
			text := FormatDecimalAmount(v, s)
			back, err := ParseDecimalAmount(text, s)
			if err != nil {
				t.Errorf("round-trip scale=%d value=%d: format=%q parse err: %v", s, v, text, err)
				continue
			}
			if back != v {
				t.Errorf("round-trip scale=%d value=%d: format=%q parsed back to %d", s, v, text, back)
			}
		}
	}
}

func TestMessageAmountArgs(t *testing.T) {
	args := map[string]any{"debits": int64(3240), "credits": int64(2340), "diff": int64(900)}
	got := bookmsg.Format(bookmsg.LineImbalance, MessageAmountArgs(bookmsg.LineImbalance, args, 2), "en")
	if want := "double-entry imbalance: debits=32.40, credits=23.40 (diff=9.00)"; got != want {
		t.Errorf("scale 2: got %q, want %q", got, want)
	}
	if got := MessageAmountArgs(bookmsg.LineImbalance, args, 0)["debits"]; got != "3240" {
		t.Errorf("scale 0 debits = %v, want 3240", got)
	}
	if args["debits"] != int64(3240) {
		t.Error("MessageAmountArgs changed its input")
	}
	other := map[string]any{"path": "x"}
	if got := MessageAmountArgs(bookmsg.AccountNotInChart, other, 2); fmt.Sprint(got) != fmt.Sprint(other) {
		t.Errorf("other message changed: %v", got)
	}
}

// A rule's amount_min and amount_max are written as journal amounts are, in
// the book's currency: kept as written, and refused where a journal amount
// would be, instead of a fraction cut off (49.99 read as 49).
func TestRuleAmountsReadAsJournalAmounts(t *testing.T) {
	rules := func(value string) []byte {
		return []byte("schema_version: 1\ncategorization:\n  - when:\n      payee_matches: Amazon\n      amount_max: " + value + "\n    propose:\n      account: 費用:消耗品費\n")
	}
	for value, want := range map[string]string{"50000": "50000", "49.99": "49.99", `"1234.5"`: "1234.5", "0.000000000000000001": "0.000000000000000001", "null": ""} {
		r, err := ParseRulesBytes(rules(value))
		if err != nil {
			t.Errorf("amount_max: %s: %v", value, err)
		} else if got := r.Categorization[0].When.AmountMax; got != want {
			t.Errorf("amount_max: %s read as %q; want %q", value, got, want)
		}
	}
	for _, value := range []string{"1e3", "12.", "abc", "[5]", "{amount: 5}", "true"} {
		if _, err := ParseRulesBytes(rules(value)); err == nil {
			t.Errorf("amount_max: %s read; want it refused", value)
		}
	}
}
