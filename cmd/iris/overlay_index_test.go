package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/overlaytest"
)

type indexFixture struct {
	t       *testing.T
	key     *overlaytest.Key
	data    []byte // served index; nil answers 404
	sig     []byte
	bundles map[string][]byte
	listed  int // releases-API requests
}

func newIndexFixture(t *testing.T) *indexFixture {
	t.Helper()
	f := &indexFixture{t: t, key: overlaytest.NewKey(), bundles: map[string][]byte{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/latest/download/"+overlay.CatalogName && f.data != nil:
			_, _ = w.Write(f.data)
		case r.URL.Path == "/latest/download/"+overlay.CatalogName+".minisig" && f.data != nil:
			_, _ = w.Write(f.sig)
		case r.URL.Path == "/releases":
			f.listed++
			_ = jsonx.Write(w, []map[string]any{{"tag_name": "journal-balance@2099.01.1"}})
		default:
			if b, ok := f.bundles[r.URL.Path]; ok {
				_, _ = w.Write(b)
				return
			}
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv(overlaysDirEnv, t.TempDir())
	t.Setenv(overlaysURLEnv, srv.URL+"/download")
	t.Setenv(overlaysAPIEnv, srv.URL+"/releases")
	t.Setenv(overlaysCatalogEnv, srv.URL+"/latest/download/"+overlay.CatalogName)
	prev := overlayReleaseKey
	overlayReleaseKey = f.key.PublicKey()
	t.Cleanup(func() { overlayReleaseKey = prev })
	return f
}

// entry describes a bundle of id at version; withdrawn marks it so.
func (f *indexFixture) entry(id, version string, withdrawn bool) overlay.CatalogEntry {
	f.t.Helper()
	tarGz, err := overlaytest.Bundle(id, version)
	if err != nil {
		f.t.Fatal(err)
	}
	pin := id + "@" + version
	f.bundles["/download/"+pin+"/"+overlay.BundleName(pin)] = tarGz
	f.bundles["/download/"+pin+"/"+overlay.BundleName(pin)+".minisig"] = f.key.SignBundle(tarGz, pin)
	e, err := overlay.CatalogEntryFor(tarGz, pin)
	if err != nil {
		f.t.Fatal(err)
	}
	e.Withdrawn = withdrawn
	return e
}

// publish serves an index of serial listing entries.
func (f *indexFixture) publish(serial int64, entries ...overlay.CatalogEntry) {
	f.t.Helper()
	c, err := overlay.Catalog{Serial: serial - 1}.Next(time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), entries...)
	if err != nil {
		f.t.Fatal(err)
	}
	if f.data, err = c.Encode(); err != nil {
		f.t.Fatal(err)
	}
	f.sig = f.key.Sign(f.data, overlay.CatalogComment(serial))
}

// nextSerial is the first serial a fixture index may use: the binary's own
// index counts as verified, so a download must come after it.
func nextSerial(t *testing.T) int64 {
	t.Helper()
	embedded, err := overlay.EmbeddedCatalog()
	if err != nil {
		t.Fatal(err)
	}
	return embedded.Serial + 1
}

func TestDiscoveryReadsThePackageIndexFirst(t *testing.T) {
	f := newIndexFixture(t)
	tooNew := f.entry("journal-balance", "2099.04.1", false)
	tooNew.RequiresBindings = overlay.BindingsVersion + 1
	f.publish(nextSerial(t), f.entry("journal-balance", "2099.02.1", false), f.entry("journal-balance", "2099.03.1", true), tooNew)
	var releases releaseListing
	if got, err := releases.newest("journal-balance"); err != nil || got != "journal-balance@2099.02.1" {
		t.Fatal("index not used, or a withdrawn version or one for a newer iris offered", got, err)
	}
	if got, err := releases.newest("inventory-disposal"); err != nil || got != overlay.EmbeddedDefaultPin("inventory-disposal") {
		t.Fatal("a carried package the index doesn't list", got, err)
	}
	if got, err := releases.newest("absent"); err != nil || got != "" {
		t.Fatal("a package neither listed nor carried was found", got, err)
	}
	if f.listed != 0 {
		t.Fatal("the releases API was listed although an index is published", f.listed)
	}
	if c, err := cachedPackageIndex(); err != nil || c == nil || c.Serial != nextSerial(t) {
		t.Fatal("verified index not cached", c, err)
	}
}

func TestDiscoveryFallsBackToTheListingWithoutAnIndex(t *testing.T) {
	f := newIndexFixture(t)
	var releases releaseListing
	if got, err := releases.newest("journal-balance"); err != nil || got != "journal-balance@2099.01.1" || f.listed != 1 {
		t.Fatal("no fallback to the releases listing", got, err, f.listed)
	}
}

func TestPackageIndexRefusesAnOlderSerialAndABadSignature(t *testing.T) {
	f := newIndexFixture(t)
	e := f.entry("journal-balance", "2099.02.1", false)
	base := nextSerial(t) + 1
	f.publish(base, e)
	if _, err := fetchPackageIndex(); err != nil {
		t.Fatal(err)
	}
	f.publish(base-1, e)
	if _, err := (&releaseListing{}).newest("journal-balance"); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("older than serial %d", base)) {
		t.Fatal("an older index was accepted", err)
	}
	f.publish(base+1, e)
	f.sig = overlaytest.NewKey().Sign(f.data, overlay.CatalogComment(base+1))
	if _, err := (&releaseListing{}).newest("journal-balance"); err == nil {
		t.Fatal("an index signed by another key was accepted")
	}
	if f.listed != 0 {
		t.Fatal("a refused index fell back to the releases listing")
	}
	if c, _ := cachedPackageIndex(); c == nil || c.Serial != base {
		t.Fatal("the cached index was replaced by a refused one", c)
	}
}

func TestDownloadMustMatchTheCachedIndex(t *testing.T) {
	f := newIndexFixture(t)
	e := f.entry("journal-balance", "2099.02.1", false)
	e.BundleSHA256 = strings.Repeat("0", 64)
	f.publish(nextSerial(t), e)
	if _, err := fetchPackageIndex(); err != nil {
		t.Fatal(err)
	}
	if _, err := fetchOverlay("journal-balance@2099.02.1"); err == nil || !strings.Contains(err.Error(), "differs from the package index") {
		t.Fatal("a bundle the index doesn't describe was accepted", err)
	}
	dir, _ := overlayCacheDir()
	if _, err := os.Stat(filepath.Join(dir, overlay.BundleName("journal-balance@2099.02.1"))); !os.IsNotExist(err) {
		t.Fatal("the refused bundle was cached", err)
	}
}

func TestPackageIndexIsNotReadFromAnotherReleaseHost(t *testing.T) {
	t.Setenv(overlaysCatalogEnv, "")
	t.Setenv(overlaysURLEnv, "https://mirror.example/download")
	if got := packageIndexURL(); got != "" {
		t.Fatal("an index was read for a release host that names none", got)
	}
	t.Setenv(overlaysURLEnv, "")
	t.Setenv(overlaysAPIEnv, "")
	if got := packageIndexURL(); got != defaultOverlaysCatalog {
		t.Fatal(got)
	}
}

// Offline, the index this machine knows is the binary's own until a newer one
// is downloaded, and a download older than the binary's is refused.
func TestKnownIndexFallsBackToTheBinarysOwn(t *testing.T) {
	embedded, err := overlay.EmbeddedCatalog()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(overlaysDirEnv, t.TempDir())
	if c, err := knownPackageIndex(); err != nil || c.Serial != embedded.Serial {
		t.Fatal("no download: the binary's index", c, err)
	}
	f := newIndexFixture(t)
	f.publish(embedded.Serial+1, f.entry("journal-balance", "2099.02.1", false))
	if _, err := fetchPackageIndex(); err != nil {
		t.Fatal(err)
	}
	if c, _ := knownPackageIndex(); c.Serial != embedded.Serial+1 {
		t.Fatal("a newer download is what this machine knows", c)
	}
	if embedded.Serial > 1 {
		t.Setenv(overlaysDirEnv, t.TempDir())
		f.publish(embedded.Serial-1, f.entry("journal-balance", "2099.02.1", false))
		if _, err := fetchPackageIndex(); err == nil {
			t.Fatal("a download older than the binary's index was accepted")
		}
	}
}

// B5: upgrade, the update status offers and the packages it lists to add
// agree on the newest version, and none of them is a release that needs a
// newer iris: the upgrade moves to the newest one this iris runs.
func TestEveryOfferSkipsAReleaseForANewerIris(t *testing.T) {
	f := newIndexFixture(t)
	tooNew := f.entry("journal-balance", "2099.04.1", false)
	tooNew.RequiresBindings = overlay.BindingsVersion + 1
	f.publish(nextSerial(t), f.entry("journal-balance", "2099.02.1", false), f.entry("journal-balance", "2099.03.1", true), tooNew)
	const want = "journal-balance@2099.02.1"
	carried := overlay.EmbeddedDefaultPin("journal-balance")
	pins, err := upgradePins(book.Config{Overlays: []string{carried}}, "")
	if err != nil || len(pins) != 1 || pins[0] != want {
		t.Fatal("upgrade", pins, err)
	}
	index, err := fetchPackageIndex()
	if err != nil {
		t.Fatal(err)
	}
	if got := packageUpdate(carried, index); got != want {
		t.Fatal("update", got)
	}
	if got := availablePackages(nil, index); !slices.Contains(got, want) || slices.Contains(got, tooNew.Pin) {
		t.Fatal("addition", got)
	}
	if got := packageUpdate(want, index); got != "" {
		t.Fatal("an update past the newest runnable version", got)
	}
}

// B11: a cache entry that was never finished (its signature missing) or that
// doesn't verify counts as not downloaded, and the next fetch replaces it.
func TestFetchReplacesAnUnfinishedOrBadCacheEntry(t *testing.T) {
	f := newIndexFixture(t)
	e := f.entry("journal-balance", "2099.02.1", false)
	f.publish(nextSerial(t), e)
	name := overlay.BundleName(e.Pin)
	bundle := f.bundles["/download/"+e.Pin+"/"+name]
	dir, err := overlayCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		sig  []byte
	}{
		{"no signature", nil},
		{"a truncated signature", []byte("untrusted comment: cut\n")},
		{"another key's signature", overlaytest.NewKey().SignBundle(bundle, e.Pin)},
	} {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		mustMkdir(t, dir)
		mustWrite(t, filepath.Join(dir, name), string(bundle))
		if c.sig != nil {
			mustWrite(t, filepath.Join(dir, name+".minisig"), string(c.sig))
		}
		if _, err := overlaySource().Lookup(e.Pin); !errors.Is(err, overlay.ErrPinUnavailable) {
			t.Fatalf("%s: counts as downloaded: %v", c.name, err)
		}
		if _, err := cachedSnapshot(e.Pin); !errors.Is(err, overlay.ErrPinUnavailable) {
			t.Fatalf("%s: snapshot counts as downloaded: %v", c.name, err)
		}
		if _, err := fetchOverlay(e.Pin); err != nil {
			t.Fatalf("%s: not fetched again: %v", c.name, err)
		}
		if _, err := overlaySource().Lookup(e.Pin); err != nil {
			t.Fatalf("%s: the fetched copy: %v", c.name, err)
		}
	}
}
