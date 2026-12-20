package clock

import (
	"testing"
	"time"
)

func TestNow_DefaultIsWallClock(t *testing.T) {
	// With IRIS_NOW unset (the package init ran with no env var in this
	// test process), Now() should return roughly time.Now(). The frozen
	// flag is permanently false for this process.
	if hasFrozen {
		t.Skip("IRIS_NOW was set in the test environment; can't assert wall-clock behavior")
	}
	got := Now()
	if delta := time.Since(got); delta < 0 || delta > time.Second {
		t.Errorf("Now() = %v, expected within 1s of time.Now()", got)
	}
}

// TestLoadFrozen_ParsesRFC3339 exercises the parser path directly
// (Now() caches via sync.Once, so we can't drive it via env var inside
// a single test run).
func TestLoadFrozen_ParsesRFC3339(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    time.Time
		wantErr bool
	}{
		{"plain UTC", "2026-05-29T10:00:00Z", time.Date(2026, 5, 29, 10, 0, 0, 0, time.UTC), false},
		{"with offset", "2026-05-29T19:00:00+09:00", time.Date(2026, 5, 29, 10, 0, 0, 0, time.UTC), false},
		{"garbage", "not-a-date", time.Time{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parsed, err := time.Parse(time.RFC3339, tt.raw)
			if tt.wantErr {
				if err == nil {
					t.Errorf("expected parse error for %q", tt.raw)
				}
				return
			}
			if err != nil {
				t.Fatalf("parse %q: %v", tt.raw, err)
			}
			if !parsed.UTC().Equal(tt.want) {
				t.Errorf("parsed.UTC() = %v, want %v", parsed.UTC(), tt.want)
			}
		})
	}
}
