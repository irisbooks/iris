package overlay

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/irisbooks/iris/overlays"
)

// The tests' package index stands in for the built-in one, which follows
// production: it must be a published, signed index whose every version is
// vendored, or tests that start a Book on its newest versions find no body.
func TestTestIndexIsPublishedAndVendored(t *testing.T) {
	data, sig, err := overlays.TestIndex("../overlays")
	if err != nil {
		t.Fatal(err)
	}
	index, err := LoadCatalog(data, sig, ReleasePublicKey)
	if err != nil {
		t.Fatal("the test index is not a published one:", err)
	}
	for _, e := range index.Packages {
		if _, err := os.Stat(filepath.Join("..", "overlays", e.Pin, "overlay.yaml")); err != nil {
			t.Errorf("the test index lists %s, which isn't vendored", e.Pin)
		}
	}
}
