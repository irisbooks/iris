package book

import (
	"testing"
	"time"
)

func TestParseFiscalYear(t *testing.T) {
	cases := map[string]struct {
		want int
		ok   bool
	}{
		"2026":    {2026, true},
		"2026-FY": {2026, true},
		"":        {0, false},
		"abcd":    {0, false},
		"19":      {0, false},
		"0001":    {0, false},
	}
	for in, exp := range cases {
		got, ok := ParseFiscalYear(in)
		if ok != exp.ok || got != exp.want {
			t.Fatalf("ParseFiscalYear(%q) = %d,%v want %d,%v", in, got, ok, exp.want, exp.ok)
		}
	}
}

func TestFiscalYearForDate(t *testing.T) {
	d := func(y int, m time.Month, day int) time.Time {
		return time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
	}
	cases := []struct {
		date       time.Time
		startMonth int
		want       int
	}{
		// Calendar year (startMonth 1, and the 0/invalid fallback to 1).
		{d(2026, 1, 1), 1, 2026},
		{d(2026, 12, 31), 1, 2026},
		{d(2026, 7, 15), 0, 2026},
		// April-start fiscal year (Japanese 年度).
		{d(2026, 4, 1), 4, 2026},   // first day of FY2026
		{d(2026, 12, 31), 4, 2026}, // still FY2026
		{d(2027, 3, 31), 4, 2026},  // last day of FY2026 (prior year)
		{d(2027, 4, 1), 4, 2027},   // FY2027 begins
		{d(2026, 3, 31), 4, 2025},  // belongs to FY2025
	}
	for _, c := range cases {
		if got := FiscalYearForDate(c.date, c.startMonth); got != c.want {
			t.Errorf("FiscalYearForDate(%s, start=%d) = %d, want %d",
				c.date.Format("2006-01-02"), c.startMonth, got, c.want)
		}
	}
	// Inverse-of-FiscalYearRange property: every FY's bounds map back to it.
	for _, fy := range []int{2024, 2025, 2026} {
		for _, sm := range []int{1, 4, 7} {
			start, end := FiscalYearRange(fy, sm)
			if got := FiscalYearForDate(start, sm); got != fy {
				t.Errorf("start of FY%d (start=%d) maps to %d", fy, sm, got)
			}
			if got := FiscalYearForDate(end.Add(-24*time.Hour), sm); got != fy {
				t.Errorf("last day of FY%d (start=%d) maps to %d", fy, sm, got)
			}
		}
	}
}

func TestCanonicalJournalDir(t *testing.T) {
	d := func(y int, m time.Month, day int) time.Time {
		return time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
	}
	cases := []struct {
		date time.Time
		want string
	}{
		{d(2026, 7, 15), "journals/2026-07"},
		{d(2026, 12, 31), "journals/2026-12"},
		// No fiscal-year arithmetic: an April-start book's February entry
		// files under its own calendar month.
		{d(2027, 2, 15), "journals/2027-02"},
		{d(2027, 4, 1), "journals/2027-04"},
	}
	for _, c := range cases {
		if got := CanonicalJournalDir(c.date); got != c.want {
			t.Errorf("CanonicalJournalDir(%s) = %q, want %q", c.date.Format("2006-01-02"), got, c.want)
		}
	}
}

func TestFiscalYearRange(t *testing.T) {
	cases := []struct {
		name       string
		year       int
		startMonth int
		wantStart  time.Time
		wantEnd    time.Time
	}{
		{
			name:       "calendar year (start_month=1)",
			year:       2026,
			startMonth: 1,
			wantStart:  time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			wantEnd:    time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:       "Japanese fiscal year (4月始まり)",
			year:       2026,
			startMonth: 4,
			wantStart:  time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC),
			wantEnd:    time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:       "mid-year start (July)",
			year:       2025,
			startMonth: 7,
			wantStart:  time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC),
			wantEnd:    time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:       "invalid startMonth defaults to 1",
			year:       2026,
			startMonth: 0,
			wantStart:  time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			wantEnd:    time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:       "out-of-range startMonth defaults to 1",
			year:       2026,
			startMonth: 13,
			wantStart:  time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			wantEnd:    time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start, end := FiscalYearRange(tc.year, tc.startMonth)
			if !start.Equal(tc.wantStart) {
				t.Errorf("start = %s, want %s", start, tc.wantStart)
			}
			if !end.Equal(tc.wantEnd) {
				t.Errorf("end = %s, want %s", end, tc.wantEnd)
			}
		})
	}
}

func TestFiscalYearLastDay(t *testing.T) {
	got := FiscalYearLastDay(2026, 4)
	want := time.Date(2027, 3, 31, 23, 59, 59, 0, time.UTC)
	if !got.Equal(want) {
		t.Errorf("FY2026 (start_month=4) last day = %s, want %s", got, want)
	}
}
