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

// Now keeps the first IRIS_NOW it reads for the life of the process, so this
// tests the parser; testdata/golden/broken.txtar in cmd/iris runs the
// program.
func TestParse(t *testing.T) {
	want := time.Date(2026, 5, 29, 10, 0, 0, 0, time.UTC)
	for raw, set := range map[string]bool{"2026-05-29T10:00:00Z": true, "2026-05-29T19:00:00+09:00": true, "": false} {
		got, ok, err := parse(raw)
		if err != nil || ok != set || set && got != want {
			t.Errorf("parse(%q) = %v, %v, %v", raw, got, ok, err)
		}
	}
	for _, raw := range []string{"not-a-date", "2020-01-01"} {
		if _, ok, err := parse(raw); err == nil || ok {
			t.Errorf("parse(%q) is accepted", raw)
		}
	}
}

// A program that didn't call Check must not go on with the real time, on the
// first call or a later one.
func TestNowRefusesAnInvalidOverride(t *testing.T) {
	Now() // the environment is read, so it doesn't replace what is set here
	was := invalid
	defer func() { invalid = was }()
	_, _, invalid = parse("2020-01-01")
	for range 2 {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("Now gives a time with an invalid IRIS_NOW")
				}
			}()
			Now()
		}()
	}
}
