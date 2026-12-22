// Package clock returns the current wall-clock time, with an env-var
// override so end-to-end specs get deterministic timestamps on fields
// they assert against (book CreatedAt, seal signed_at).
//
// Production callers see no behavior change: with IRIS_NOW unset, Now()
// is exactly time.Now().UTC(). When IRIS_NOW is set (RFC3339, e.g.
// "2026-05-29T10:00:00Z"), every call returns that fixed instant.
//
// It is the one place iris reads the time, apart from measuring how long
// something took: package clock's test fails on a time.Now anywhere else. A
// command decides what "today" is once, from book.Today, and hands the date
// down; the packages that build statements never ask.
package clock

import (
	"fmt"
	"os"
	"sync"
	"time"
)

const envFrozen = "IRIS_NOW"

var (
	once      sync.Once
	frozen    time.Time
	hasFrozen bool
)

// Now returns the current UTC time, or the IRIS_NOW override if set.
// Panics on an unparseable IRIS_NOW value so a typo'd CI invocation
// can't silently degrade to wall-clock time and break assertions.
func Now() time.Time {
	once.Do(loadFrozen)
	if hasFrozen {
		return frozen
	}
	return time.Now().UTC()
}

// Freeze makes Now return at until restore is called, for tests in this
// process. A test that runs iris as a program sets IRIS_NOW instead.
func Freeze(at time.Time) (restore func()) {
	once.Do(loadFrozen)
	was, had := frozen, hasFrozen
	frozen, hasFrozen = at.UTC(), true
	return func() { frozen, hasFrozen = was, had }
}

func loadFrozen() {
	raw := os.Getenv(envFrozen)
	if raw == "" {
		return
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		panic(fmt.Errorf("clock: %s=%q: %w", envFrozen, raw, err))
	}
	frozen = t.UTC()
	hasFrozen = true
}
