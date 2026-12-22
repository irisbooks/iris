package money

import (
	"errors"
	"math"
	"math/big"
	"testing"
)

func TestDecimalText(t *testing.T) {
	for in, want := range map[string]string{
		"0.0000123456": "0.0000123456", "155.50": "155.5", "9850000": "9850000", "+1.0": "1", ".5": "0.5", "-0.05": "-0.05",
		"0": "0", "-0.0": "0", "100": "100", "0.000000000000000001": "0.000000000000000001", "1.0000000000000000000000": "1",
		"9223372036854775807": "9223372036854775807", "-9.223372036854775808": "-9.223372036854775808",
	} {
		d, err := ParseDecimal(in)
		if err != nil || d.String() != want {
			t.Errorf("ParseDecimal(%q) = %s, %v; want %s", in, d, err, want)
		}
		if again, err := ParseDecimal(d.String()); err != nil || again != d {
			t.Errorf("%q does not read back: %v, %v", d, again, err)
		}
	}
	for _, in := range []string{"", ".", "1.", "-", "--1", "+-1", "1,000", "1e3", " 1", "0x1", "1.2.3", "1.-2", "0.0000000000000000001", "9223372036854775808", "１"} {
		if d, err := ParseDecimal(in); err == nil {
			t.Errorf("ParseDecimal(%q) = %s; want an error", in, d)
		}
	}
}

func TestDecimalAt(t *testing.T) {
	if v, err := NewDecimal(1555, 1).At(6); err != nil || v != 155_500_000 {
		t.Errorf("155.5 at 6 places = %d, %v", v, err)
	}
	if v, err := NewDecimal(1234567, 7).At(6); err == nil {
		t.Errorf("0.1234567 at 6 places = %d; want an error", v)
	}
	if _, err := NewDecimal(math.MaxInt64, 0).At(1); !errors.Is(err, ErrOverflow) {
		t.Errorf("too large for the scale: %v", err)
	}
}

func FuzzDecimal(f *testing.F) {
	f.Add(int64(123456), uint8(10), int64(100_000_000), uint8(8), uint8(2))
	f.Add(int64(-5), uint8(1), int64(1), uint8(0), uint8(0))
	f.Add(int64(math.MinInt64), uint8(18), int64(math.MinInt64), uint8(18), uint8(8))
	f.Fuzz(func(t *testing.T, digits int64, places uint8, quantity int64, scale, toScale uint8) {
		places, scale, toScale = places%19, scale%19, toScale%9
		d := NewDecimal(digits, int(places))
		if back, err := ParseDecimal(d.String()); err != nil || back != d {
			t.Fatalf("%s reads back as %s, %v", d, back, err)
		}
		if at, err := d.At(int(places)); err != nil || at != digits {
			t.Fatalf("%s at %d places is %d, %v; want %d", d, places, at, err, digits)
		}
		got, err := d.Value(quantity, int(scale), int(toScale))
		n := new(big.Int).Mul(big.NewInt(quantity), big.NewInt(digits))
		want, wantErr := Ratio(n.Mul(n, Pow10(int(toScale))), Pow10(int(scale)+int(places)), HalfAway)
		if got != want || (err == nil) != (wantErr == nil) {
			t.Fatalf("%s × %d = %d, %v; want %d, %v", d, quantity, got, err, want, wantErr)
		}
	})
}
