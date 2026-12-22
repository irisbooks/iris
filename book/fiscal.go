package book

import (
	"fmt"
	"time"
)

// FiscalYearRange returns the half-open [start, end) UTC time range for
// fiscal year `year` given a `startMonth` in 1-12.
//
// Convention is "begins-in": FY{year} starts on startMonth/1/year and
// ends the day before startMonth/1/(year+1). The convention matches
// Japanese 「2026年度」 (FY2026 = 2026-04-01 .. 2027-03-31 for a
// 4月始まり book) and collapses to the calendar year when startMonth=1.
//
// startMonth outside 1-12 falls back to 1 — defensive for legacy or
// malformed book.yaml. Callers that want strict validation should
// validate book.yaml separately.
func FiscalYearRange(year int, startMonth int) (start, end time.Time) {
	if startMonth < 1 || startMonth > 12 {
		startMonth = 1
	}
	start = time.Date(year, time.Month(startMonth), 1, 0, 0, 0, 0, time.UTC)
	end = start.AddDate(1, 0, 0)
	return start, end
}

// FiscalYearLastDay returns the inclusive last day of FY{year} for
// `startMonth`. Used as the default "as of" date for trial-balance
// outputs that summarize a closed fiscal year.
//
// Example: startMonth=4, year=2026 → 2027-03-31 23:59:59 UTC.
func FiscalYearLastDay(year int, startMonth int) time.Time {
	_, end := FiscalYearRange(year, startMonth)
	return end.Add(-time.Second)
}

// FiscalYearForDate returns the fiscal year a date belongs to — the
// inverse of FiscalYearRange. With the "begins-in" convention, a date in
// month >= startMonth belongs to FY{date.Year()}; an earlier month
// belongs to the prior fiscal year (e.g. startMonth=4, 2027-01 → FY2026).
// Collapses to the calendar year when startMonth=1.
func FiscalYearForDate(d time.Time, startMonth int) int {
	if startMonth < 1 || startMonth > 12 {
		startMonth = 1
	}
	if int(d.Month()) >= startMonth {
		return d.Year()
	}
	return d.Year() - 1
}

// CanonicalJournalDir returns the canonical folder (slash-separated,
// book-relative) for a journal dated d: journals/YYYY-MM, the first seven
// characters of the date. This is the single placement authority — every
// writer that files a journal by date (sample data, the opening entry
// `iris yearend` writes, asset depreciation, the server's journal naming)
// and the organize normalizer build paths through here.
//
// The folder carries no fiscal year: a book covers one fiscal year, so
// the calendar month is enough, sorts in fiscal order for any start
// month, and stays unique while next-year entries still sit in the book
// before `iris yearend` moves them.
func CanonicalJournalDir(d time.Time) string {
	return fmt.Sprintf("%s/%04d-%02d", DirJournals, d.Year(), int(d.Month()))
}

// ParseFiscalYear extracts the leading 4-digit year from a books.fiscal_year
// string ("YYYY" in practice). Returns ok=false on anything that isn't a
// plausible 4-digit year (1900-9999) so callers can fall back to the current
// calendar year. The single source for parsing the fiscal_year projection
// column — both the cross-book P&L window code and the accountant book-list
// counters read it through here.
func ParseFiscalYear(s string) (int, bool) {
	if len(s) < 4 {
		return 0, false
	}
	y := 0
	for i := 0; i < 4; i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		y = y*10 + int(c-'0')
	}
	if y < 1900 || y > 9999 {
		return 0, false
	}
	return y, true
}

// StartMonth is the month (1-12) the book's fiscal year starts in; January
// when book.yaml names none.
func (c Config) StartMonth() int {
	if c.FiscalStartMonth < 1 || c.FiscalStartMonth > 12 {
		return 1
	}
	return c.FiscalStartMonth
}
