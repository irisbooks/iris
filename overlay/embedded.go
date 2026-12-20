package overlay

import (
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/irisbooks/iris/overlays"
)

// Embedded packages supply explicit offline installation and starter presets.
// The newest version of each embedded ID compiles on first use; older embedded
// versions compile on demand. Runtime execution never falls back to this set:
// it resolves exact package copies retained inside the Book.

type embeddedSet struct {
	fsys     fs.FS
	dirs     map[string]string   // pin → directory
	defaults map[string]*Overlay // id → newest version

	mu     sync.Mutex
	loaded map[string]*Overlay // pin → compiled
}

func newEmbeddedSet(fsys fs.FS) (*embeddedSet, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, err
	}
	s := &embeddedSet{fsys: fsys, dirs: map[string]string{}, defaults: map[string]*Overlay{}, loaded: map[string]*Overlay{}}
	newest := map[string]string{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		id, version := ParsePin(e.Name())
		if id == "" || version == "" {
			return nil, fmt.Errorf("directory %q is not <id>@<version>", e.Name())
		}
		s.dirs[e.Name()] = e.Name()
		if v, ok := newest[id]; !ok || CompareVersions(version, v) > 0 {
			newest[id] = version
		}
	}
	for id, v := range newest {
		o, err := s.version(id + "@" + v)
		if err != nil {
			return nil, err
		}
		s.defaults[id] = o
	}
	return s, nil
}

// version compiles the embedded pin once; (nil, nil) when not embedded.
func (s *embeddedSet) version(pin string) (*Overlay, error) {
	dir, ok := s.dirs[pin]
	if !ok {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if o := s.loaded[pin]; o != nil {
		return o, nil
	}
	o, err := Load(s.fsys, dir)
	if err != nil {
		return nil, err
	}
	if o.Pin() != pin {
		return nil, fmt.Errorf("directory %s holds %s", dir, o.Pin())
	}
	s.loaded[pin] = o
	return o, nil
}

var (
	embedMu   sync.Mutex
	catalogFS fs.FS = overlays.FS
	embedSet  *embeddedSet
)

// embedded is the binary's set. The data is verified by this package's
// tests, so a set that does not load is a build defect: it panics rather
// than silently validating nothing.
func embedded() *embeddedSet {
	embedMu.Lock()
	defer embedMu.Unlock()
	if embedSet == nil {
		s, err := newEmbeddedSet(catalogFS)
		if err != nil {
			panic("overlay: embedded: " + err.Error())
		}
		embedSet = s
	}
	return embedSet
}

// CatalogFS is the tree of package versions this binary carries, one
// directory per pin (overlays.FS, or what UseCatalogForTests set).
func CatalogFS() fs.FS {
	embedMu.Lock()
	defer embedMu.Unlock()
	return catalogFS
}

// UseCatalogForTests makes the package versions in fsys (one <id>@<version>
// directory per pin) what this binary carries, and returns the call that
// restores the previous set. For tests only: the binary carries the
// every-region starter packages (overlays/starter.txt), while tests also
// exercise every vendored version (TestMain with overlays.Vendored).
func UseCatalogForTests(fsys fs.FS) (restore func()) {
	embedMu.Lock()
	previous := catalogFS
	catalogFS, embedSet = fsys, nil
	embedMu.Unlock()
	return func() {
		embedMu.Lock()
		catalogFS, embedSet = previous, nil
		embedMu.Unlock()
	}
}

// Embedded returns the newest embedded version of each function, keyed by ID,
// for explicit installation and creation presets. Runtime and replay use Book
// copies exclusively. Other embedded versions are reached with EmbeddedVersion.
func Embedded() map[string]*Overlay { return embedded().defaults }

// EmbeddedVersion returns the embedded overlay pin names, compiling it on
// first use; (nil, nil) when this binary does not embed that version.
func EmbeddedVersion(pin string) (*Overlay, error) {
	o, err := embedded().version(pin)
	if err != nil {
		return nil, fmt.Errorf("overlay: embedded %s: %w", pin, err)
	}
	return o, nil
}

// EmbeddedPins lists every version compiled into this binary, sorted.
func EmbeddedPins() []string {
	s := embedded()
	out := make([]string, 0, len(s.dirs))
	for pin := range s.dirs {
		out = append(out, pin)
	}
	sort.Slice(out, func(i, j int) bool {
		a, av := ParsePin(out[i])
		b, bv := ParsePin(out[j])
		if a != b {
			return a < b
		}
		return CompareVersions(av, bv) < 0
	})
	return out
}

// CompareVersions orders overlay versions (YYYY.MM.N) numerically, field
// by field; a non-numeric field compares as text.
func CompareVersions(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var x, y string
		if i < len(as) {
			x = as[i]
		}
		if i < len(bs) {
			y = bs[i]
		}
		xi, xerr := strconv.Atoi(x)
		yi, yerr := strconv.Atoi(y)
		switch {
		case xerr == nil && yerr == nil && xi != yi:
			if xi < yi {
				return -1
			}
			return 1
		case (xerr != nil || yerr != nil) && x != y:
			return strings.Compare(x, y)
		}
	}
	return 0
}
