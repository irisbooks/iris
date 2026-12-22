// Package bykey loops over maps in key order.
package bykey

import (
	"cmp"
	"iter"
	"maps"
	"slices"
)

// All is m's entries in key order. Use it when the loop can stop early: Go
// visits a map in a different order each time, so when two entries are wrong,
// a plain loop would report either one.
func All[K cmp.Ordered, V any](m map[K]V) iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		for _, k := range slices.Sorted(maps.Keys(m)) {
			if !yield(k, m[k]) {
				return
			}
		}
	}
}
