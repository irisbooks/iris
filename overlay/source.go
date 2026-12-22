package overlay

import (
	"errors"
	"fmt"
	"github.com/irisbooks/iris/book"
	"regexp"
	"strings"
)

// Source resolves exact definitions. Runtime callers supply a BookSource;
// distribution implementations are restricted to explicit installation/upgrade.
// Lookup never substitutes another identity. Implementations bound their own IO.
type Source interface {
	Lookup(pin string) (*Overlay, error)
}

// ErrPinUnavailable: no source has this `<id>@<version>`.
var ErrPinUnavailable = errors.New("overlay version not available")

// FirstSource looks a pin up in each source in turn, skipping nil ones; a
// source that answers with an error other than ErrPinUnavailable stops the
// lookup.
type FirstSource []Source

func (s FirstSource) Lookup(pin string) (*Overlay, error) {
	for _, src := range s {
		if src == nil {
			continue
		}
		o, err := src.Lookup(pin)
		if err == nil && o != nil {
			return o, nil
		}
		if err != nil && !errors.Is(err, ErrPinUnavailable) {
			return nil, err
		}
	}
	return nil, fmt.Errorf("%w: %s", ErrPinUnavailable, pin)
}

// ErrNeedsNewerEngine: the overlay requires bindings this build does not
// implement — an iris (or server) release has to ship before it can load.
var ErrNeedsNewerEngine = errors.New("overlay needs a newer iris")

var versionRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

// ValidPin reports whether pin is an exact, path-safe package reference.
func ValidPin(pin string) bool {
	id, version := ParsePin(pin)
	return pin == strings.TrimSpace(pin) && idRe.MatchString(id) && versionRe.MatchString(version)
}

// Pinned resolves an exact identity exclusively from the supplied Book source.
// Distribution caches and embedded releases are installation candidates only.
func Pinned(pin string, src Source) (*Overlay, error) {
	if !ValidPin(pin) {
		return nil, fmt.Errorf("%q is not a valid exact overlay pin", pin)
	}
	if src == nil {
		return nil, fmt.Errorf("%w: %s", ErrPinUnavailable, pin)
	}
	o, err := src.Lookup(pin)
	if err != nil {
		return nil, err
	}
	if o == nil || o.Pin() != pin {
		return nil, fmt.Errorf("%w: %s", ErrPinUnavailable, pin)
	}
	return withSource(o, src), nil
}

// withSource returns o carrying src for replay lookups. Embedded overlays
// are shared, so it copies rather than mutating.
func withSource(o *Overlay, src Source) *Overlay {
	if o == nil || src == nil {
		return o
	}
	c := *o
	c.source = src
	return &c
}

// replayOverlay is the overlay a record made under `recorded` replays
// with: o itself when it is that version, else the published version
// recorded, exclusively from the Book source. ok is false when that version
// cannot be had here (the caller warns; it is never an error).
func (o *Overlay) replayOverlay(recorded string, r *Recipe) (*Overlay, bool) {
	if recorded == o.SourceFor(r) {
		return o, true
	}
	if strings.HasPrefix(recorded, "book:") {
		if o.source == nil {
			return nil, false
		}
		other, err := o.source.Lookup(recorded)
		return other, err == nil && other != nil && "book:"+other.BookSHA == recorded
	}
	other, err := Pinned(recorded, o.source)
	if err != nil {
		return nil, false
	}
	return other, true
}

// ReplayAssetFrom and ReplayFilingFrom resolve recorded provenance without
// enabling its provider or invoking any prospective rules/derivations.
func ReplayAssetFrom(src Source, cfg book.Config, a book.Asset) []book.Issue {
	return NewValidation(nil, cfg, src).ValidateAsset(a)
}
func ReplayFilingFrom(src Source, cfg book.Config, f book.Filing, rel string, journals []book.Journal) []book.Issue {
	return (&Overlay{ID: "inactive", Version: "0", source: src}).ValidateFiling(cfg, f, rel, journals)
}

// Tests runs this published overlay's own golden suites (tests/*.yaml),
// wherever it was loaded from — the embedded FS or a verified bundle.
func (o *Overlay) Tests(rc RunContext) ([]CaseResult, error) {
	if o.fsys == nil {
		return nil, fmt.Errorf("overlay %s: no source tree to run tests from", o.Pin())
	}
	return RunSuites(o.fsys, o.dir, o, rc)
}
