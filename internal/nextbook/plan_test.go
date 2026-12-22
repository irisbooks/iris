package nextbook

import (
	"testing"

	"github.com/irisbooks/iris/book"
)

// A sealed successor keeps an opening that another release of the same
// package policy recalculates identically; only a value or policy change
// requires reopening it.
func TestSameOpeningsIgnoresReleaseVersion(t *testing.T) {
	opening := func(label string, basis int64) []book.InventoryOpening {
		cost := int64(900000)
		return []book.InventoryOpening{{Account: "Assets:Shares", Unit: "XYZ", Quantity: 60, AcquisitionCostMinor: &cost, CarryingValueMinor: &cost, AllocationCostMinor: &basis, AllocationPolicy: label}}
	}
	filed := opening("p@2026.10.2#p.shares", 900000)
	if !sameOpenings(filed, opening("p@2026.11.1#p.shares", 900000)) {
		t.Fatal("version-only difference refused")
	}
	if sameOpenings(filed, opening("p@2026.11.1#p.shares", 900001)) {
		t.Fatal("changed basis accepted")
	}
	if sameOpenings(filed, opening("q@2026.10.2#p.shares", 900000)) {
		t.Fatal("other package accepted")
	}
	if sameOpenings(filed, nil) {
		t.Fatal("missing opening accepted")
	}
}

func TestDefaultPath(t *testing.T) {
	cases := map[string]string{
		"/books/acme-2025": "/books/acme-2026",
		"/books/2025-acme": "/books/2026-acme",
		"/books/acme":      "/books/acme-2026",
		"/books/2025/acme": "/books/2025/acme-2026",
	}
	for in, want := range cases {
		if got := defaultPath(in, 2025, 2026); got != want {
			t.Errorf("defaultPath(%s) = %s; want %s", in, got, want)
		}
	}
}
