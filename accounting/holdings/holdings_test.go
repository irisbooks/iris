package holdings

import "testing"

func TestSameCalculation(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"p@2026.10.2#p.shares", "p@2026.10.2#p.shares", true},
		{"p@2026.10.2#p.shares", "p@2026.11.1#p.shares", true},
		{"p@2026.10.2#p.shares", "p@2026.10.2#p.cash", false},
		{"p@2026.10.2#p.shares", "q@2026.10.2#p.shares", false},
		{"p@2026.10.2#p.shares", "", false},
		{"p@2026.10.2", "p@2026.11.1", false},
	} {
		if SameCalculation(c.a, c.b) != c.same {
			t.Fatalf("%q %q", c.a, c.b)
		}
	}
}
