package book

import "strings"

// SummaryMaxRunes caps a journal summary. A caller that reads bodies from a
// store may fetch only their first SummaryPrefixChars characters: that prefix
// summarizes like the whole body unless the body opens with most of it blank.
const (
	SummaryMaxRunes    = 120
	SummaryPrefixChars = 1024
)

// BodySummary is the journal list's 摘要: the first non-blank line of the
// markdown body, without heading marks, capped at SummaryMaxRunes. Empty when
// the body has no text. Payee is a separate column, so this never falls back
// to it.
func BodySummary(body string) string {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#"))
		if line == "" {
			continue
		}
		if r := []rune(line); len(r) > SummaryMaxRunes {
			return strings.TrimSpace(string(r[:SummaryMaxRunes])) + "…"
		}
		return line
	}
	return ""
}
