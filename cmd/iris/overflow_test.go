package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// Amounts that each fit but don't add up are an error everywhere, never a
// book that balances.
func TestAmountsTooLargeToAddUp(t *testing.T) {
	newBook := func(t *testing.T) string {
		bookPath := filepath.Join(t.TempDir(), "book")
		if code := silence(t, func(e *env) int {
			return cmdInit(e, []string{"--region", "US", "--fiscal-year", "2026", bookPath})
		}); code != 0 {
			t.Fatalf("init: %d", code)
		}
		return bookPath
	}
	entry := func(day int, lines string) string {
		return fmt.Sprintf("---\nschema_version: 1\ndate: 2026-04-%02d\npayee: Owner\nstatus: posted\nlines:\n%s---\n", day, lines)
	}
	const huge = "50000000000000000.00" // over half of what an int64 of cents holds
	cash, equity := "  - account: Assets:Cash\n", "  - account: Equity:OwnersEquity\n"

	t.Run("in one entry", func(t *testing.T) {
		bookPath := newBook(t)
		// Two debits and two credits wrap to the same figure.
		writeJournal(t, filepath.Join(bookPath, "journals/2026-04/2026-04-01-owner-01.md"),
			entry(1, strings.Repeat(cash+"    debit: "+huge+"\n", 2)+strings.Repeat(equity+"    credit: "+huge+"\n", 2)))
		out, code := captureBoth(t, func(e *env) int { return cmdValidate(e, []string{"--json", bookPath}) })
		if code != 1 || !strings.Contains(out, `"lines.amounts-too-large"`) {
			t.Errorf("validate: exit %d\n%s", code, out)
		}
	})

	t.Run("across entries", func(t *testing.T) {
		bookPath := newBook(t)
		for day := 1; day <= 2; day++ {
			writeJournal(t, filepath.Join(bookPath, fmt.Sprintf("journals/2026-04/2026-04-%02d-owner-01.md", day)),
				entry(day, cash+"    debit: "+huge+"\n"+equity+"    credit: "+huge+"\n"))
		}
		out, code := captureBoth(t, func(e *env) int { return cmdValidate(e, []string{"--json", bookPath}) })
		if code != 1 || strings.Count(out, `"book.amounts-too-large"`) != 1 {
			t.Errorf("validate: exit %d\n%s", code, out)
		}
		for _, args := range [][]string{
			{"report", "tb", "--as-of", "2026-12-31", "--json", bookPath},
			{"report", "bs", "--as-of", "2026-12-31", bookPath},
			{"yearend", "--dry-run", "--json", bookPath},
		} {
			var stdout, stderr strings.Builder
			code := realMain(captured(&stdout, &stderr), args)
			if code != 1 || !strings.Contains(stderr.String(), "add up to more than iris can calculate exactly") || strings.Contains(stdout.String(), "balanced") {
				t.Errorf("iris %s: exit %d\nstdout: %s\nstderr: %s", strings.Join(args[:2], " "), code, stdout.String(), stderr.String())
			}
		}
	})
}
