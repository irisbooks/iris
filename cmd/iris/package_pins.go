package main

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/release"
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
	for _, pin := range b.config.SelectedPins() {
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
// step as adding a package (lifecycle.PrepareSelect builds the plan
// `iris overlay upgrade --to` builds: copies, recorded results, package
// fixtures). Reads no network.
func packageUpdate(pin string, index *overlay.Catalog) string {
	id, current := overlay.ParsePin(pin)
	newest := index.Newest(id, packageOffer())
	if _, version := overlay.ParsePin(newest); newest != "" && overlay.CompareVersions(version, current) > 0 {
		return newest
	}
	return ""
}

// availablePackages are the newest released version of each package the book
// neither keeps nor selects: carried by this iris, or listed by the package
// index this computer knows (never in the web demo, which can't download
// them). Withdrawn versions and releases for a newer iris are never offered.
// A newer version of a package the book already has is its update
// (packageUpdate), not an addition. Reads no network.
func availablePackages(bookPins []string, index *overlay.Catalog) []string {
	has := map[string]bool{}
	for _, pin := range bookPins {
		id, _ := overlay.ParsePin(pin)
		has[id] = true
	}
	var pins []string
	for _, id := range index.PackageIDs() {
		if newest := index.Newest(id, packageOffer()); !has[id] && newest != "" {
			pins = append(pins, newest)
		}
	}
	return pins
}

// packageOffer is which versions this iris offers to install: the ones it
// carries, and where it can download, the ones the index lists.
func packageOffer() release.Filter {
	return release.Filter{CarriedOnly: !packageDownloads}
}

// packageDownloads is whether this iris can download a package. The web demo
// runs iris as WebAssembly in the browser, where github.com's release
// downloads are cross-origin and refused, so it offers only what it carries.
var packageDownloads = runtime.GOOS != "js"
