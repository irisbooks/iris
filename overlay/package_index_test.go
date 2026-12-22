package overlay_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/overlaytest"
	"github.com/irisbooks/iris/overlay/release"
)

func indexEntry(t *testing.T, id, version string) (overlay.CatalogEntry, []byte) {
	t.Helper()
	tarGz, err := overlaytest.Bundle(id, version)
	if err != nil {
		t.Fatal(err)
	}
	e, err := overlay.CatalogEntryFor(tarGz, id+"@"+version)
	if err != nil {
		t.Fatal(err)
	}
	return e, tarGz
}

func TestPackageIndexEntryReadsTheBundle(t *testing.T) {
	e, tarGz := indexEntry(t, "jp-tax-amount", "2099.01.1")
	if e.Region != "JP" || e.RequiresBindings < 1 || len(e.RequiresOverlays["jp-tax-classification"]) == 0 || e.BundleBytes != len(tarGz) {
		t.Fatalf("%+v", e)
	}
	if e.Title["en"] != "Propose a missing consumption-tax amount" || e.Title["ja"] == "" || e.Summary["en"] == "" || e.Summary["ja"] == "" {
		t.Fatalf("README head not carried: %+v %+v", e.Title, e.Summary)
	}
	if err := e.Matches(tarGz); err != nil {
		t.Fatal(err)
	}
	if err := e.Matches(append(tarGz[:len(tarGz):len(tarGz)], 0)); err == nil {
		t.Fatal("a different bundle matched")
	}
}

func TestPackageIndexSignedRoundTrip(t *testing.T) {
	key := overlaytest.NewKey()
	older, _ := indexEntry(t, "journal-balance", "2099.01.1")
	newer, _ := indexEntry(t, "journal-balance", "2099.02.1")
	withdrawn, _ := indexEntry(t, "journal-balance", "2099.03.1")
	withdrawn.Withdrawn = true
	other, _ := indexEntry(t, "inventory-disposal", "2099.01.1")
	first, err := overlay.Catalog{}.Next(time.Date(2026, 12, 3, 1, 0, 0, 0, time.UTC), newer, other, older, withdrawn)
	if err != nil || first.Serial != 1 || first.Packages[0].Pin != "inventory-disposal@2099.01.1" {
		t.Fatal("first index", first, err)
	}
	data, err := first.Encode()
	if err != nil {
		t.Fatal(err)
	}
	c, err := overlay.LoadCatalog(data, key.Sign(data, overlay.CatalogComment(1)), key.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Newest("journal-balance", release.Filter{}); got != "journal-balance@2099.02.1" {
		t.Fatal("withdrawn or older version chosen", got)
	}
	if c.Newest("absent", release.Filter{}) != "" {
		t.Fatal("an unlisted package has a latest version")
	}
	if _, err := overlay.LoadCatalog(data, key.Sign(data, overlay.CatalogComment(2)), key.PublicKey()); !errors.Is(err, overlay.ErrBadSignature) {
		t.Fatal("an index presented under another serial", err)
	}
	if _, err := overlay.LoadCatalog(data, overlaytest.NewKey().Sign(data, overlay.CatalogComment(1)), key.PublicKey()); err == nil {
		t.Fatal("another key's signature verified")
	}
	tampered := []byte(strings.Replace(string(data), `"withdrawn": true`, `"withdrawn": false`, 1))
	if _, err := overlay.LoadCatalog(tampered, key.Sign(data, overlay.CatalogComment(1)), key.PublicKey()); err == nil {
		t.Fatal("a changed index verified")
	}
}

func TestPackageIndexNextNeverChangesAReleasedBundle(t *testing.T) {
	e, _ := indexEntry(t, "journal-balance", "2099.01.1")
	first, err := overlay.Catalog{}.Next(time.Now(), e)
	if err != nil {
		t.Fatal(err)
	}
	again, err := first.Next(time.Now(), e)
	if err != nil || again.Serial != 2 || len(again.Packages) != 1 {
		t.Fatal("re-listing the same bundle", again, err)
	}
	changed := e
	changed.BundleSHA256 = strings.Repeat("0", 64)
	if _, err := first.Next(time.Now(), changed); err == nil || !strings.Contains(err.Error(), "never changes") {
		t.Fatal("a released version's bundle changed", err)
	}
}

func TestPackageIndexRefusesMalformedContent(t *testing.T) {
	e, _ := indexEntry(t, "journal-balance", "2099.01.1")
	good, err := overlay.Catalog{}.Next(time.Now(), e)
	if err != nil {
		t.Fatal(err)
	}
	data, err := good.Encode()
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string][2]string{
		"schema":    {`"schema": 1`, `"schema": 2`},
		"serial":    {`"serial": 1`, `"serial": 0`},
		"sha256":    {e.BundleSHA256, "ABC"},
		"pin":       {`"pin": "journal-balance@2099.01.1"`, `"pin": "journal balance"`},
		"bytes":     {`"bundle_bytes": `, `"bundle_bytes": -`},
		"duplicate": {`"packages": [`, `"packages": [{"pin": "journal-balance@2099.01.1", "requires_bindings": 1, "bundle_sha256": "` + e.BundleSHA256 + `", "bundle_bytes": 1},`},
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(string(data), edit[0]) {
				t.Fatal("fixture lacks", edit[0])
			}
			if _, err := overlay.ParseCatalog([]byte(strings.Replace(string(data), edit[0], edit[1], 1))); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

// The binary carries the published index it was built with, and it must
// verify against the release key. It may lag the packages vendored for the
// release being built: their own release publishes the next index.
func TestEmbeddedPackageIndexVerifies(t *testing.T) {
	if c, err := overlay.EmbeddedCatalog(); err != nil || c.Serial < 1 {
		t.Fatal(c, err)
	}
}
