package release

import "testing"

func TestNewestCountsWhatTheFilterCounts(t *testing.T) {
	versions := []Version{
		// The index lists pins in text order, where 10 comes before 9.
		{Pin: "p@2026.10.10", Withdrawn: true},
		{Pin: "p@2026.10.11", RequiresBindings: Bindings + 1},
		{Pin: "p@2026.10.8", Carried: true},
		{Pin: "p@2026.10.9"},
		{Pin: "other@2027.1.1"},
		{Pin: "p"},
	}
	for _, c := range []struct {
		f    Filter
		want string
	}{
		{Filter{}, "p@2026.10.9"},
		{Filter{IncludeWithdrawn: true}, "p@2026.10.10"},
		{Filter{IncludeNewer: true}, "p@2026.10.11"},
		{Filter{IncludeWithdrawn: true, IncludeNewer: true}, "p@2026.10.11"},
		{Filter{CarriedOnly: true}, "p@2026.10.8"},
	} {
		if got := Newest("p", versions, c.f); got != c.want {
			t.Errorf("%+v: %s, want %s", c.f, got, c.want)
		}
	}
	if got := Newest("absent", versions, Filter{}); got != "" {
		t.Error("absent:", got)
	}
	// Order of the list never matters.
	reversed := make([]Version, len(versions))
	for i, v := range versions {
		reversed[len(versions)-1-i] = v
	}
	if got := Newest("p", reversed, Filter{}); got != "p@2026.10.9" {
		t.Error("reversed:", got)
	}
}

func TestCompareOrdersFieldsAsNumbers(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"2026.10.10", "2026.10.9", 1},
		{"2026.9.1", "2026.10.1", -1},
		{"2026.10.1", "2026.10.1", 0},
		{"2026.10", "2026.10.1", -1},
		{"2026.10.rc", "2026.10.1", 1},
	} {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}
