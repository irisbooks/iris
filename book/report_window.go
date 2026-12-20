package book

import (
	"strings"
	"time"

	"github.com/irisbooks/iris/clock"
)

// Today is the current calendar date where the book is kept, as midnight
// UTC — the shape of a parsed journal date, so `d.After(Today(r))` means
// "dated after today". It is the book's date, not UTC's: at 08:00 in
// Tokyo it is still yesterday in UTC, and a receipt dated today would
// drop out of today's balance.
//
// The zone comes from the region table (Japan time for JP); a region
// without a single zone uses UTC. Honors the IRIS_NOW override via clock.Now.
func Today(region string) time.Time {
	return TodayAt(clock.Now(), region)
}

// TodayAt is Today for an explicit instant — for callers that carry their
// own clock (the server's services, tests).
func TodayAt(now time.Time, region string) time.Time {
	now = now.In(Location(region))
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

// LatestTodayAt is what today means for several books read together (Net
// Worth, the consolidated P&L and its movers, on every surface): the latest
// of their regions' TodayAt, never earlier than the UTC date. Each book's
// own reports count an entry dated its today, so a reading across books
// that ended sooner would leave that entry out; at 00:30 in Tokyo a Japanese
// book's today is already tomorrow by UTC.
func LatestTodayAt(now time.Time, regions ...string) time.Time {
	today := TodayAt(now, "")
	for _, region := range regions {
		if date := TodayAt(now, region); date.After(today) {
			today = date
		}
	}
	return today
}

// Location is the time zone a book's dates are kept in: the region table's
// zone, or UTC for a region without a single zone.
func Location(region string) *time.Location {
	if zone := regions[strings.ToUpper(region)].TimeZone; zone != nil {
		return zone
	}
	return time.UTC
}

// ReportWindow is the date range a report covers when the caller names
// none: balances are read as of To, flows run From..To inclusive. It also
// carries what AsOf and Range need to fill a partly named range.
type ReportWindow struct {
	FiscalYear int
	From       time.Time
	To         time.Time
	StartMonth int
	Today      time.Time
}

// DefaultReportWindow returns fiscal year fy from its first day up to
// today, or up to its last day when the year is already over, or its first
// day when the year hasn't begun. Inside the year it never reaches past
// today: an entry dated ahead (an annual depreciation posted early) is not
// part of the current figures until its date arrives.
func DefaultReportWindow(fy, startMonth int, today time.Time) ReportWindow {
	start, end := FiscalYearRange(fy, startMonth)
	last := end.AddDate(0, 0, -1)
	to := today
	if last.Before(to) {
		to = last
	}
	// A year that hasn't begun reads as of its first day, where its opening
	// entry is; as of today it would be empty and the range would run backwards.
	if to.Before(start) {
		to = start
	}
	return ReportWindow{FiscalYear: fy, From: start, To: to, StartMonth: startMonth, Today: today}
}

// AsOf fills an unnamed stock-report cutoff (trial balance, balance
// sheet, ledger) with the window's end.
func (w ReportWindow) AsOf(asOf time.Time) time.Time {
	if asOf.IsZero() {
		return w.To
	}
	return asOf
}

// Range fills a flow report's unnamed ends (P&L, sums): neither named is
// the window; only an end starts at that date's fiscal year, so "P&L to
// March 31" reads as that year to date; only a start runs through today.
func (w ReportWindow) Range(from, to time.Time) (time.Time, time.Time) {
	switch {
	case from.IsZero() && to.IsZero():
		return w.From, w.To
	case from.IsZero():
		return FiscalYearStart(to, w.StartMonth), to
	case to.IsZero():
		return from, w.Today
	}
	return from, to
}

// FiscalYearStart returns the first day of the fiscal year containing d —
// the default start of a flow report whose caller named only its end.
func FiscalYearStart(d time.Time, startMonth int) time.Time {
	start, _ := FiscalYearRange(FiscalYearForDate(d, startMonth), startMonth)
	return start
}
