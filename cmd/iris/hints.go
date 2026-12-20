package main

import "strings"

// nearestName returns the candidate a mistyped name most likely meant: the
// only candidate the name begins, so a shortened `--book` finds `--book-path`
// and `val` finds `validate`; else the closest within two edits (and fewer
// edits than the name has letters). "" when nothing is close.
func nearestName(name string, candidates []string) string {
	best, bestDistance := "", 3
	var prefixed []string
	for _, candidate := range candidates {
		if len(name) >= 2 && strings.HasPrefix(candidate, name) {
			prefixed = append(prefixed, candidate)
		}
		if d := editDistance(name, candidate); d < bestDistance {
			best, bestDistance = candidate, d
		}
	}
	if len(prefixed) == 1 {
		return prefixed[0]
	}
	if best != "" && bestDistance < len(name) {
		return best
	}
	return ""
}

// editDistance is the Levenshtein distance between a and b.
func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, min(cur[j-1]+1, prev[j-1]+cost))
		}
		prev = cur
	}
	return prev[len(b)]
}
