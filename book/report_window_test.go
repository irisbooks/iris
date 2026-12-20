package book

import (
	"testing"
	"time"
)

func date(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

// 08:00 in Tokyo is still the previous day in UTC; a JP book's today is
// Tokyo's.
func TestTodayAt_UsesTheBooksZone(t *testing.T) {
	now := time.Date(2026, 9, 25, 23, 0, 0, 0, time.UTC) // 2026-09-26 08:00 JST
	if got := TodayAt(now, "JP"); !got.Equal(date("2026-09-26")) {
		t.Errorf("JP today = %s, want 2026-09-26", got.Format("2006-01-02"))
	}
	if got := TodayAt(now, "US"); !got.Equal(date("2026-09-25")) {
		t.Errorf("US today = %s, want 2026-09-25 (UTC)", got.Format("2006-01-02"))
	}
}

// Books read together share the latest of their todays. It pins the RIT
// v0.2.0 finding: at 07:46 JST on 09-28 the Net worth card said "As of
// 2026-09-27" (the UTC date) while every report said 09-28.
func TestLatestTodayAt(t *testing.T) {
	now := time.Date(2026, 9, 27, 22, 46, 0, 0, time.UTC) // 2026-09-28 07:46 JST
	cases := []struct {
		name    string
		regions []string
		want    string
	}{
		{"no books: UTC", nil, "2026-09-27"},
		{"a JP book", []string{"JP"}, "2026-09-28"},
		{"a region with no local clock: UTC", []string{"US"}, "2026-09-27"},
		{"mixed: the latest date", []string{"US", "JP"}, "2026-09-28"},
	}
	for _, c := range cases {
		if got := LatestTodayAt(now, c.regions...); !got.Equal(date(c.want)) {
			t.Errorf("%s: LatestTodayAt = %s, want %s", c.name, got.Format("2006-01-02"), c.want)
		}
	}
}

func TestDefaultReportWindow(t *testing.T) {
	cases := []struct {
		name             string
		fy, startMonth   int
		today            string
		wantFrom, wantTo string
	}{
		{"year in progress stops at today", 2026, 1, "2026-09-26", "2026-01-01", "2026-09-26"},
		{"april start in progress", 2026, 4, "2026-09-26", "2026-04-01", "2026-09-26"},
		{"finished year runs to its end", 2026, 1, "2027-02-15", "2026-01-01", "2026-12-31"},
		{"finished april year", 2025, 4, "2026-09-26", "2025-04-01", "2026-03-31"},
		{"last day of the year", 2026, 1, "2026-12-31", "2026-01-01", "2026-12-31"},
		{"year not begun reads its first day", 2027, 1, "2026-12-02", "2027-01-01", "2027-01-01"},
		{"april year not begun", 2027, 4, "2026-12-02", "2027-04-01", "2027-04-01"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := DefaultReportWindow(tc.fy, tc.startMonth, date(tc.today))
			if w.FiscalYear != tc.fy || !w.From.Equal(date(tc.wantFrom)) || !w.To.Equal(date(tc.wantTo)) {
				t.Errorf("window = FY%d %s..%s, want FY%d %s..%s", w.FiscalYear,
					w.From.Format("2006-01-02"), w.To.Format("2006-01-02"), tc.fy, tc.wantFrom, tc.wantTo)
			}
		})
	}
}

func TestFiscalYearStart(t *testing.T) {
	if got := FiscalYearStart(date("2027-03-31"), 4); !got.Equal(date("2026-04-01")) {
		t.Errorf("FiscalYearStart(2027-03-31, April) = %s, want 2026-04-01", got.Format("2006-01-02"))
	}
	if got := FiscalYearStart(date("2026-06-30"), 1); !got.Equal(date("2026-01-01")) {
		t.Errorf("FiscalYearStart(2026-06-30, Jan) = %s, want 2026-01-01", got.Format("2006-01-02"))
	}
}

func TestReportWindowRange_FillsUnnamedEnds(t *testing.T) {
	w := DefaultReportWindow(2026, 4, date("2026-09-26"))
	cases := []struct {
		name             string
		from, to         string
		wantFrom, wantTo string
	}{
		{"neither", "", "", "2026-04-01", "2026-09-26"},
		{"only to: its fiscal year to date", "", "2026-03-31", "2025-04-01", "2026-03-31"},
		{"only from: through today", "2025-10-01", "", "2025-10-01", "2026-09-26"},
		{"both", "2026-05-01", "2026-05-31", "2026-05-01", "2026-05-31"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var from, to time.Time
			if tc.from != "" {
				from = date(tc.from)
			}
			if tc.to != "" {
				to = date(tc.to)
			}
			gotFrom, gotTo := w.Range(from, to)
			if gotFrom.Format("2006-01-02") != tc.wantFrom || gotTo.Format("2006-01-02") != tc.wantTo {
				t.Errorf("Range = %s..%s, want %s..%s", gotFrom.Format("2006-01-02"), gotTo.Format("2006-01-02"), tc.wantFrom, tc.wantTo)
			}
		})
	}
	if got := w.AsOf(time.Time{}); !got.Equal(date("2026-09-26")) {
		t.Errorf("AsOf(zero) = %s, want the window end", got.Format("2006-01-02"))
	}
	if got := w.AsOf(date("2025-12-31")); !got.Equal(date("2025-12-31")) {
		t.Errorf("AsOf(named) = %s, want it unchanged", got.Format("2006-01-02"))
	}
}
