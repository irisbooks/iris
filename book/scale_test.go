package book

import (
	"errors"
	"path/filepath"
	"testing"
)

// B12: creating, reading and validating a book accept one range of scales,
// 0 to 8 for its currency and 0 to 18 for a declared unit.
func TestCurrencyAndUnitScaleRanges(t *testing.T) {
	config := func(scale, unitScale string) []byte {
		return []byte("schema_version: 1\nname: B\nregion: US\ncurrency: USD\nscale: " + scale + "\nfiscal_start_month: 1\nunits:\n  - symbol: SAT\n    scale: " + unitScale + "\n")
	}
	if c, err := ParseConfigBytes(config("8", "18")); err != nil || c.Scale != 8 || c.Units[0].Scale != 18 {
		t.Fatalf("scale 8 and unit scale 18: %+v, %v", c, err)
	}
	for _, tc := range []struct {
		scale, unitScale string
		want             ScaleError
	}{
		{"9", "0", ScaleError{Scale: 9, Max: MaxCurrencyScale}},
		{"-1", "0", ScaleError{Scale: -1, Max: MaxCurrencyScale}},
		{"2", "19", ScaleError{Scale: 19, Max: MaxUnitScale, Unit: true}},
	} {
		_, err := ParseConfigBytes(config(tc.scale, tc.unitScale))
		var got *ScaleError
		if !errors.As(err, &got) || *got != tc.want {
			t.Errorf("scale %s, unit scale %s: got %v, want %+v", tc.scale, tc.unitScale, err, tc.want)
		}
	}

	if _, err := InitBook(InitOptions{Path: filepath.Join(t.TempDir(), "b"), Region: "US", Scale: 9}); !errors.As(err, new(*ScaleError)) {
		t.Errorf("init at scale 9: %v", err)
	}
	cfg, err := InitBook(InitOptions{Path: filepath.Join(t.TempDir(), "b"), Region: "US", Scale: 8})
	if err != nil || cfg.Scale != 8 {
		t.Fatalf("init at scale 8: %+v, %v", cfg, err)
	}
}
