package creation

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
)

func TestCreationCopiesStaticDefinitionsBeforeSelection(t *testing.T) {
	root := filepath.Join(t.TempDir(), "book")
	cfg, err := InitBook(book.InitOptions{Path: root, Region: "JP", Language: "en", FiscalYear: 2026})
	if err != nil {
		t.Fatal(err)
	}
	files, err := SeedFiles(cfg, "general")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(root, file.Path))
		if err != nil || !bytes.Equal(data, file.Content) {
			t.Fatalf("creation paths differ at %s: %v", file.Path, err)
		}
	}
	source := overlay.BookSource{FS: os.DirFS(root)}
	o, issues, err := overlay.ResolveChecked(cfg, source)
	if err != nil || len(issues) != 0 || o == nil || len(o.Pins()) != len(CommonPins()) {
		t.Fatalf("created Book does not resolve offline: %v %v", issues, err)
	}
	if cfg.Extra["consumption_tax"] != nil {
		t.Fatal("creation invented tax status")
	}
	if _, err := source.Read(overlay.EmbeddedDefaultPin("journal-balance")); err != nil {
		t.Fatal("default completion copy missing", err)
	}
}
