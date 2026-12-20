package book

import (
	"fmt"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestConfigCurrencyPrecisionDefaults(t *testing.T) {
	for _, tc := range []struct {
		currency, scaleYAML string
		want                int
	}{
		{"JPY", "", 0}, {"USD", "", 2}, {"EUR", "", 2}, {"KWD", "", 3},
		{"CUSTOM", "", 0}, {"USD", "scale: 0\n", 0}, {"USD", "scale: 4\n", 4},
	} {
		t.Run(tc.currency+tc.scaleYAML, func(t *testing.T) {
			body := []byte("currency: " + tc.currency + "\n" + tc.scaleYAML + "custom_setting: value\n")
			cfg, err := ParseConfigBytes(body)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Scale != tc.want || cfg.Extra["custom_setting"] != "value" {
				t.Fatalf("decoded config = %+v; want scale %d and preserved extra", cfg, tc.want)
			}
			encoded, err := yaml.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			roundtrip, err := ParseConfigBytes(encoded)
			if err != nil || roundtrip.Scale != tc.want {
				t.Fatalf("roundtrip scale = %d; want %d (err %v)", roundtrip.Scale, tc.want, err)
			}
		})
	}
}

func TestCurrencyUnitPrecisionRoundtrip(t *testing.T) {
	for _, tc := range []struct {
		name    string
		units   []UnitDef
		qty     string
		wantQty int64
	}{
		{"built-in USD", nil, "12.34", 1234},
		{"USD override", []UnitDef{{Symbol: "USD", Scale: 4}}, "12.3456", 123456},
		{"USD whole-unit override", []UnitDef{{Symbol: "USD", Scale: 0}}, "12", 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			units := Units{Units: tc.units}
			body := fmt.Sprintf(`---
schema_version: 1
date: 2026-10-08
status: posted
lines:
  - account: Assets:Bank
    debit: 12.34
    quantity: %s
    unit: USD
  - account: Equity:Capital
    credit: 12.34
---
`, tc.qty)
			j, err := ParseJournalBytes("journals/x.md", []byte(body), 2, units)
			if err != nil {
				t.Fatal(err)
			}
			if j.Lines[0].Debit != 1234 || j.Lines[0].Quantity != tc.wantQty {
				t.Fatalf("line = %+v; want amount 1234 and quantity %d", j.Lines[0], tc.wantQty)
			}
			encoded, err := SerializeJournal(j, 2, units)
			if err != nil {
				t.Fatal(err)
			}
			roundtrip, err := ParseJournalBytes("journals/x.md", encoded, 2, units)
			if err != nil || roundtrip.Lines[0].Quantity != tc.wantQty {
				t.Fatalf("roundtrip = %+v (err %v)", roundtrip, err)
			}
		})
	}
	for _, currency := range []string{"JPY", "USD", "EUR", "KWD"} {
		u, ok := (Units{}).Lookup(currency)
		want, _ := DefaultScale(currency)
		if !ok || u.Scale != want {
			t.Errorf("lookup %s = %+v, %v; want scale %d", currency, u, ok, want)
		}
	}
	if _, ok := (Units{}).Lookup("CUSTOM"); ok {
		t.Error("unknown units must still require a declaration")
	}
}
