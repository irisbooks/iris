package book

import (
	"slices"

	"golang.org/x/text/unicode/norm"
)

// ComposedPath is p in composed Unicode (NFC), the spelling keyboards type
// and the form the cloud keeps new book paths in. Mac apps write names in
// decomposed form (NFD): the same text on screen, but another path to the
// cloud and to Windows and Linux, which keep the two spellings apart.
func ComposedPath(p string) string {
	return norm.NFC.String(p)
}

// IsComposedPath reports whether p is already in composed form.
func IsComposedPath(p string) bool {
	return norm.NFC.IsNormalString(p)
}

// PathSpellings lists the spellings a book path may be stored under, without
// repeats: p as given, composed (NFC) and decomposed (NFD). A lookup of a
// cited path tries each, so a citation finds its file whether the file was
// stored composed or, by an older client or another computer, decomposed. A
// path with nothing to compose or decompose (ASCII) has one spelling.
func PathSpellings(p string) []string {
	out := []string{p}
	for _, s := range []string{norm.NFC.String(p), norm.NFD.String(p)} {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}
