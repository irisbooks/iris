package overlay

import (
	"os"
	"testing"

	"github.com/irisbooks/iris/overlays"
)

// The binary carries only the starter set; these tests also exercise every
// vendored version (older releases, packages a new Book doesn't start with),
// listed by a published index whose every version is vendored.
// TestBinaryCarriesTheStarterSet checks the real embed.
func TestMain(m *testing.M) {
	data, sig, err := overlays.TestIndex("../overlays")
	if err != nil {
		panic(err)
	}
	restoreIndex := UseIndexForTests(data, sig)
	restore := UseCatalogForTests(overlays.Vendored("../overlays"))
	code := m.Run()
	restore()
	restoreIndex()
	os.Exit(code)
}
