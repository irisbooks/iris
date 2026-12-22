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
	invalid   error // why IRIS_NOW can't be used
)

// Check reports an IRIS_NOW that isn't RFC3339. A program calls it before it
// does anything else, and stops with the message.
func Check() error {
	once.Do(loadFrozen)
	return invalid
}

// Now returns the current UTC time, or the IRIS_NOW override if set. With an
// IRIS_NOW that Check refuses it panics: going on with the real time would
// date what is written wrongly.
func Now() time.Time {
	if err := Check(); err != nil {
		panic(err)
	}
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

func loadFrozen() { frozen, hasFrozen, invalid = parse(os.Getenv(envFrozen)) }

// parse reads the override; an empty one is none.
func parse(raw string) (at time.Time, set bool, err error) {
	if raw == "" {
		return time.Time{}, false, nil
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("%s is %q, want a time such as 2026-05-29T10:00:00Z", envFrozen, raw)
	}
	return t.UTC(), true, nil
}
