package book

import (
	"regexp"
	"strings"
)

// A todo is a Markdown task item in an entry's body: `- [ ] text`. One whose
// box is still empty is open; `iris validate` warns about each, so what is
// left to do stays on the entry it concerns. `[x]` (or `[X]`) is done, and the
// lenient `[]` counts as open.

// taskItem matches a list item whose text starts with a task box: a bullet
// (-, *, +) or a number (1. or 1)), then [ ], [] or [x], then a space or the
// end of the line.
var taskItem = regexp.MustCompile(`^\s*(?:[-*+]|\d{1,9}[.)])\s+\[( ?|[xX])\](?:\s+(.*))?$`)

// OpenTodos returns the text of each open task item in a Markdown body, in
// order. Fenced code blocks are skipped.
func OpenTodos(body string) []string {
	var out []string
	fence := ""
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fence = trimmed[:3]
			continue
		}
		m := taskItem.FindStringSubmatch(line)
		if m == nil || strings.TrimSpace(m[1]) != "" {
			continue
		}
		out = append(out, strings.TrimSpace(m[2]))
	}
	return out
}
