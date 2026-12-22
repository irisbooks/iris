package bykey

import (
	"maps"
	"slices"
	"testing"
)

func TestAllVisitsKeysInOrderAndCanStop(t *testing.T) {
	m := map[string]int{"c": 3, "a": 1, "d": 4, "b": 2}
	var keys []string
	for k, v := range All(m) {
		if m[k] != v {
			t.Fatalf("%s = %d, want %d", k, v, m[k])
		}
		if keys = append(keys, k); k == "c" {
			break
		}
	}
	if !slices.Equal(keys, []string{"a", "b", "c"}) {
		t.Fatalf("visited %v", keys)
	}
	if !maps.Equal(maps.Collect(All(m)), m) {
		t.Fatal("All leaves an entry out")
	}
}
