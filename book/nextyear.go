package book

import (
	"fmt"
	"strings"
	"time"
)

// NextYearConfig renders the next fiscal year's config/book.yaml from this
// book's bytes, for the book `iris yearend` copies out: book_id,
// fiscal_year and created_at are replaced, and everything else — comments,
// key order, jurisdiction blocks such as consumption_tax — is kept, so the
// new book starts with the settings the owner already chose and can change
// them for the new year without touching the old one.
//
// A key the source lacks is inserted — fiscal_year after
// fiscal_start_month, created_at at the end.
func NextYearConfig(body []byte, bookID string, fiscalYear int, createdAt time.Time) []byte {
	lines := strings.SplitAfter(string(body), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	lines = setTopLevelScalar(lines, "book_id", yamlQuoteIfNeeded(bookID), "schema_version")
	lines = setTopLevelScalar(lines, "fiscal_year", fmt.Sprint(fiscalYear), "fiscal_start_month")
	lines = setTopLevelScalar(lines, "created_at", `"`+createdAt.UTC().Format(time.RFC3339)+`"`, "")
	return []byte(strings.Join(lines, ""))
}

// setTopLevelScalar replaces the value of the first top-level `key:` line,
// or inserts `key: value` after the top-level `after:` line (appends when
// after is empty or absent). Only single-line scalars are handled — the
// three keys NextYearConfig sets are all scalars.
func setTopLevelScalar(lines []string, key, value, after string) []string {
	entry := key + ": " + value + "\n"
	for i, l := range lines {
		if isTopLevelKeyLine(l, key) {
			lines[i] = entry
			return lines
		}
	}
	if after != "" {
		for i, l := range lines {
			if isTopLevelKeyLine(l, after) {
				out := append([]string{}, lines[:i+1]...)
				out = append(out, entry)
				return append(out, lines[i+1:]...)
			}
		}
	}
	if n := len(lines); n > 0 && !strings.HasSuffix(lines[n-1], "\n") {
		lines[n-1] += "\n"
	}
	return append(lines, entry)
}

func isTopLevelKeyLine(line, key string) bool {
	if !strings.HasPrefix(line, key) {
		return false
	}
	rest := strings.TrimLeft(line[len(key):], " \t")
	return strings.HasPrefix(rest, ":")
}
