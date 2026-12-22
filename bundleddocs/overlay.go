package bundleddocs

import (
	jsonv2 "encoding/json/v2"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"

	"github.com/irisbooks/iris/bundleddocs/source"
	"github.com/irisbooks/iris/overlay/release"
	"github.com/irisbooks/iris/overlays"
)

// Packages document themselves in the overlays repository, not here: the
// manual stays region-agnostic, and iris docs adds one topic beside it, the
// list of packages in the package index this executable embeds. A book runs
// the versions it pins, whose guides `iris overlay guide` reads.
const PackageListTopic = source.PackageListTopic

const (
	KindManual  = "manual"
	KindOverlay = "overlay"
)

type overlayDoc struct {
	topic    Topic
	markdown string
}

var (
	overlayOnce sync.Once
	overlayList []overlayDoc
	overlayIDs  []string
	overlayErr  error
)

// overlayDocs is the package list, composed once from the embedded package
// index, and the package IDs it lists. Only the binary is read: no book, no
// network, no cache.
func overlayDocs() ([]overlayDoc, []string, error) {
	overlayOnce.Do(func() {
		var doc overlayDoc
		doc, overlayIDs, overlayErr = packageList(overlays.Catalog, overlays.FS)
		overlayList = []overlayDoc{doc}
	})
	return overlayList, overlayIDs, overlayErr
}

// packageList lists the newest version of each package the index doesn't
// mark withdrawn: common packages first, then each region's, with what each
// does and where its documentation is. carried holds the packages this
// binary comes with, which need no download.
func packageList(index []byte, carried fs.FS) (overlayDoc, []string, error) {
	var catalog struct {
		Issued   string `json:"issued"`
		Packages []struct {
			Pin              string            `json:"pin"`
			RequiresBindings int               `json:"requires_bindings"`
			Title            map[string]string `json:"title"`
			Summary          map[string]string `json:"summary"`
			Withdrawn        bool              `json:"withdrawn"`
		} `json:"packages"`
	}
	if err := jsonv2.Unmarshal(index, &catalog); err != nil {
		return overlayDoc{}, nil, fmt.Errorf("package index: %w", err)
	}
	// The newest version the index offers this iris, as iris offers it
	// everywhere else (release.Newest).
	versions := make([]release.Version, len(catalog.Packages))
	at := map[string]int{}
	for i, e := range catalog.Packages {
		versions[i] = release.Version{Pin: e.Pin, RequiresBindings: e.RequiresBindings, Withdrawn: e.Withdrawn}
		at[e.Pin] = i
	}
	newest := map[string]int{}
	for _, e := range catalog.Packages {
		id, _, _ := strings.Cut(e.Pin, "@")
		if pin := release.Newest(id, versions, release.Filter{}); pin != "" {
			newest[id] = at[pin]
		}
	}
	ids := make([]string, 0, len(newest))
	for id := range newest {
		ids = append(ids, id)
	}
	group := source.PackageRegion
	slices.SortFunc(ids, func(a, b string) int {
		if c := strings.Compare(group(a), group(b)); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	issued, _, _ := strings.Cut(catalog.Issued, "T")
	var b strings.Builder
	b.WriteString("# Available packages\n\n")
	fmt.Fprintf(&b, "> **From the package index this iris embeds** (published %s), not part of the manual. A package is versioned separately from iris, and a book runs the versions it pins (`iris status`). The complete and latest list, with each package's documentation, is in the overlays repository: %s\n", issued, source.OverlayURL("en", ""))
	heading := "-"
	for _, id := range ids {
		if g := group(id); g != heading {
			heading = g
			if g == "" {
				b.WriteString("\n## Every region\n\n")
			} else {
				fmt.Fprintf(&b, "\n## Region %s\n\nRegion guide: %s\n\n", g, source.OverlayURL("en", "region/"+strings.ToLower(g)))
			}
		}
		e := catalog.Packages[newest[id]]
		title := localized(e.Title, id)
		how := "downloads when added"
		if version := carriedVersion(carried, id); version == strings.SplitN(e.Pin, "@", 2)[1] {
			how = "comes with this iris"
		} else if version != "" {
			// The index can list a newer version than this iris carries
			// (published before this build vendored it).
			how = "comes with this iris at " + version + "; newer versions download"
		}
		fmt.Fprintf(&b, "- **%s** `%s` (%s)", title, e.Pin, how)
		if summary := strings.TrimSpace(localized(e.Summary, "")); summary != "" {
			b.WriteString(": " + summary)
		}
		fmt.Fprintf(&b, "\n  Docs: %s\n", source.OverlayURL("en", id))
	}
	b.WriteString("\n## Use a package in a book\n\n" +
		"`iris overlay install --pin <id>@<version> <book>` copies a package into the book, downloading and checking the signature of one this iris doesn't carry; `iris overlay select` turns on the complete set. The Packages screen of `iris view` does both, with a review first. In a book, `iris status` and `iris overlay guide` read the guides of the versions it pins.\n")
	text := b.String()
	return overlayDoc{
		topic:    Topic{ID: PackageListTopic, Title: "Available packages", Kind: KindOverlay, Words: len(strings.Fields(text))},
		markdown: text,
	}, ids, nil
}

// carriedVersion is the newest version of package id that carried holds
// (one <id>@<version> directory per carried version), or "".
func carriedVersion(carried fs.FS, id string) string {
	entries, _ := fs.ReadDir(carried, ".")
	newest := ""
	for _, entry := range entries {
		pid, version, ok := strings.Cut(entry.Name(), "@")
		if ok && entry.IsDir() && pid == id && (newest == "" || release.Compare(version, newest) > 0) {
			newest = version
		}
	}
	return newest
}

// localized is the English text of an index field, or another language's
// when English is missing.
func localized(text map[string]string, fallback string) string {
	if s := text["en"]; s != "" {
		return s
	}
	keys := make([]string, 0, len(text))
	for k := range text {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if text[k] != "" {
			return text[k]
		}
	}
	return fallback
}
