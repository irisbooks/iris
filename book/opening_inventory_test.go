package book

import (
	"strings"
	"testing"
)

const openingBookYAML = `schema_version: 1
book_id: lb_opening
name: Opening
region: US
language: en
currency: USD
scale: 2
fiscal_start_month: 1
fiscal_year: 2027
units:
  - {symbol: BTC, scale: 8}
`

// book.yaml writes opening inventory as journal files write amounts:
// cost at the book's scale, quantity at the unit's.
func TestOpeningInventoryWritesAndReadsDecimals(t *testing.T) {
	cost, carry := int64(123456), int64(123456)
	opening := []InventoryOpening{{Account: "Assets:Crypto", Unit: "BTC", Method: "fifo", Quantity: 50000000,
		CarryingValueMinor: &carry, AcquisitionCostMinor: &cost,
		Lots: []InventoryOpeningLot{{ID: "a", Date: Date{}, Quantity: 50000000, CostMinor: 123456}}}}
	raw, err := WithOpeningInventory([]byte(openingBookYAML), opening)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"quantity: 0.50000000", "acquisition_cost: 1234.56", "carrying_value: 1234.56", "cost: 1234.56"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("missing %q in\n%s", want, raw)
		}
	}
	if strings.Contains(string(raw), "_minor") {
		t.Fatalf("wrote minor units:\n%s", raw)
	}
	cfg, err := ParseConfigBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	got := cfg.OpeningInventory[0]
	if got.Quantity != 50000000 || *got.AcquisitionCostMinor != 123456 || *got.CarryingValueMinor != 123456 || got.Lots[0].CostMinor != 123456 || got.Lots[0].Quantity != 50000000 {
		t.Fatalf("round trip: %+v", got)
	}
}

// An entry written with *_minor keys is the earlier form and reads as
// written: minor units and a scaled-integer quantity.
func TestOpeningInventoryEarlierFormStillReads(t *testing.T) {
	raw := openingBookYAML + `opening_inventory:
  - account: Assets:Crypto
    unit: BTC
    quantity: 50000000
    carrying_value_minor: 123456
    acquisition_cost_minor: 123456
    lots:
      - {id: a, date: 2026-01-01, quantity: 50000000, cost_minor: 123456}
`
	cfg, err := ParseConfigBytes([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	got := cfg.OpeningInventory[0]
	if got.Quantity != 50000000 || *got.AcquisitionCostMinor != 123456 || got.Lots[0].CostMinor != 123456 {
		t.Fatalf("earlier form: %+v", got)
	}
	nullCost := openingBookYAML + "opening_inventory:\n  - {account: Assets:Crypto, unit: BTC, quantity: 3, acquisition_cost_minor: null}\n"
	if cfg, err := ParseConfigBytes([]byte(nullCost)); err != nil || cfg.OpeningInventory[0].Quantity != 3 || cfg.OpeningInventory[0].AcquisitionCostMinor != nil {
		t.Fatalf("a null *_minor key still marks the earlier form: %v %+v", err, cfg.OpeningInventory)
	}
}

func TestOpeningInventoryRefusesMixedOrUnknown(t *testing.T) {
	for name, entry := range map[string]string{
		"mixed":        "{account: Assets:Crypto, unit: BTC, quantity: 0.5, acquisition_cost: 1234.56, carrying_value_minor: 123456}",
		"unknown unit": "{account: Assets:Crypto, unit: ETH, quantity: 0.5, acquisition_cost: 1}",
		"too precise":  "{account: Assets:Crypto, unit: BTC, quantity: 0.5, acquisition_cost: 1.234}",
	} {
		if _, err := ParseConfigBytes([]byte(openingBookYAML + "opening_inventory:\n  - " + entry + "\n")); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The rest of book.yaml is written again from what was read. A block a
// person wrote that starts with blank lines reads, but yaml.v3 writes it
// back with one fewer.
func TestOpeningInventoryKeepsTheRestReadable(t *testing.T) {
	source := strings.Replace(openingBookYAML, "name: Opening\n", "name: |-\n\n\n  leading breaks\n", 1)
	before, err := ParseConfigBytes([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := WithOpeningInventory([]byte(source), nil)
	if err != nil {
		t.Fatal(err)
	}
	after, err := ParseConfigBytes(raw)
	if err != nil {
		t.Fatalf("the edited book.yaml doesn't read: %v\n%s", err, raw)
	}
	if after.Name != before.Name {
		t.Fatalf("name %q → %q", before.Name, after.Name)
	}
}
