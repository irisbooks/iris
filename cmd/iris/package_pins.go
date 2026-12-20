package main

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
)

type viewBook struct {
	id     string
	path   string
	config book.Config
}

// viewPackagePins are the packages the book selects, then those it keeps a
// copy of, each once.
func viewPackagePins(b viewBook) ([]string, map[string]bool, error) {
	selected := map[string]bool{}
	pins := []string{}
	for _, pin := range selectedPins(b.config) {
		if !selected[pin] {
			selected[pin] = true
			pins = append(pins, pin)
		}
	}
	entries, err := os.ReadDir(filepath.Join(b.path, filepath.FromSlash(book.DirOverlayPackages)))
	if err != nil && !os.IsNotExist(err) {
		return nil, nil, err
	}
	var kept []string
	for _, entry := range entries {
		pin, ok := strings.CutSuffix(entry.Name(), ".json")
		if ok && entry.Type().IsRegular() && overlay.ValidPin(pin) && !selected[pin] {
			kept = append(kept, pin)
		}
	}
	sort.Strings(kept)
	return append(pins, kept...), selected, nil
}

// packageUpdate is the newest version of pin's package that this iris can run
// and that is newer than pin: one it carries, or one the package index lists,
// which the update's preview downloads unless this computer already has it.
// Withdrawn versions and releases for a newer iris are never offered, nor
// uncarried ones where iris can't download. Choosing it is the same reviewed
// step as adding a package (prepareOverlayAddition builds the plan
// `iris overlay upgrade --to` builds: copies, recorded results, package
// fixtures). Reads no network.
func packageUpdate(pin string, index *overlay.Catalog) string {
	id, current := overlay.ParsePin(pin)
	best, update := current, ""
	consider := func(candidate string) {
		if _, v := overlay.ParsePin(candidate); candidate != "" && overlay.CompareVersions(v, best) > 0 {
			best, update = v, candidate
		}
	}
	carried := overlay.EmbeddedDefaultPin(id)
	if index == nil {
		consider(carried)
		return update
	}
	if e, listed := index.Entry(carried); !listed || !e.Withdrawn {
		consider(carried)
	}
	for _, e := range index.Packages {
		if eid, _ := overlay.ParsePin(e.Pin); eid != id || e.Withdrawn || e.RequiresBindings > overlay.BindingsVersion {
			continue
		}
		if o, _ := overlay.EmbeddedVersion(e.Pin); o == nil && !packageDownloads {
			continue
		}
		consider(e.Pin)
	}
	return update
}

// availablePackages are the newest released version of each package the book
// neither keeps nor selects: carried by this iris, or listed by the package
// index this computer knows (never in the web demo, which can't download
// them). Withdrawn versions are never offered. A newer version of a package
// the book already has is its update (packageUpdate), not an addition. Reads
// no network.
func availablePackages(bookPins []string, index *overlay.Catalog) []string {
	has := map[string]bool{}
	for _, pin := range bookPins {
		id, _ := overlay.ParsePin(pin)
		has[id] = true
	}
	newest := map[string]string{}
	for id, o := range overlay.Embedded() {
		if !has[id] {
			newest[id] = o.Pin()
		}
	}
	if index != nil {
		for _, e := range index.Packages {
			id, version := overlay.ParsePin(e.Pin)
			if has[id] {
				continue
			}
			if e.Withdrawn {
				if newest[id] == e.Pin {
					delete(newest, id)
				}
				continue
			}
			if _, current := overlay.ParsePin(newest[id]); newest[id] != "" && overlay.CompareVersions(version, current) <= 0 {
				continue
			}
			if o, _ := overlay.EmbeddedVersion(e.Pin); o == nil && !packageDownloads {
				continue
			}
			newest[id] = e.Pin
		}
	}
	pins := make([]string, 0, len(newest))
	for _, pin := range newest {
		pins = append(pins, pin)
	}
	sort.Strings(pins)
	return pins
}

// packageDownloads is whether this iris can download a package. The web demo
// runs iris as WebAssembly in the browser, where github.com's release
// downloads are cross-origin and refused, so it offers only what it carries.
var packageDownloads = runtime.GOOS != "js"
