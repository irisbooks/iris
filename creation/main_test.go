package creation

import (
	"os"
	"testing"

	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlays"
)

// These tests also use package versions the binary leaves out (it carries
// only the starter set), so they read every vendored version, listed by a
// published index whose every version is vendored.
func TestMain(m *testing.M) {
	data, sig, err := overlays.TestIndex("../overlays")
	if err != nil {
		panic(err)
	}
	restoreIndex := overlay.UseIndexForTests(data, sig)
	restore := overlay.UseCatalogForTests(overlays.Vendored("../overlays"))
	code := m.Run()
	restore()
	restoreIndex()
	os.Exit(code)
}
