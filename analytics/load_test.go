package analytics

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
)

func TestReadBookCapturesPassiveAssetFieldsAndBindsTheirRevision(t *testing.T) {
	root := filepath.Join(t.TempDir(), "book")
	if _, err := book.InitBook(book.InitOptions{Path: root, Region: "JP", Language: "en", FiscalYear: 2026}); err != nil {
		t.Fatal(err)
	}
	asset := "assets/2026/equipment.md"
	if err := os.MkdirAll(filepath.Join(root, "assets/2026"), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := []byte("---\nschema_version: 1\nname: Equipment\nmethod: expensed\nevidence: {large: 9007199254740993, wide: 123456789012345678901234567890, tiny: 1e-400, huge: 1e400, nothing: null}\nunevaluated: unknown_function(asset)\n---\n")
	if err := os.WriteFile(filepath.Join(root, asset), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	captured, err := ReadBook(root)
	if err != nil || len(captured.Assets) != 1 {
		t.Fatal("asset source not captured", err)
	}
	encoded, err := book.EncodeExtraJSON(captured.Assets[0].Extra)
	if err != nil || !strings.Contains(string(encoded), "9007199254740993") || !strings.Contains(string(encoded), `"nothing":null`) {
		t.Fatal("passive source type or precision changed", err, string(encoded))
	}
	for _, want := range []string{`"wide":123456789012345678901234567890`, `"tiny":1e-400`, `"huge":1e400`} {
		if !strings.Contains(string(encoded), want) {
			t.Fatal("source numeric range/precision changed during capture", want, string(encoded))
		}
	}
	if err := os.WriteFile(filepath.Join(root, asset), append(raw, []byte("Changed evidence.\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	updated, err := ReadBook(root)
	if err != nil || updated.Revision == captured.Revision {
		t.Fatal("asset source not included in captured revision", err)
	}
	if err := os.RemoveAll(filepath.Join(root, book.DirAssets)); err != nil {
		t.Fatal(err)
	}
	without, err := ReadBook(root)
	if err != nil || len(without.Assets) != 0 || without.Revision == updated.Revision {
		t.Fatal("optional asset subtree deletion not reflected", err)
	}
}

// A book with no entries yet, such as a fresh clone of an empty cloud book, has
// no journals folder: empty directories don't sync.
func TestReadBookTakesABookWithNoJournalsFolder(t *testing.T) {
	root := filepath.Join(t.TempDir(), "book")
	if _, err := book.InitBook(book.InitOptions{Path: root, Region: "JP", Language: "en", FiscalYear: 2026}); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(root, book.DirJournals)); err != nil {
		t.Fatal(err)
	}
	captured, err := ReadBook(root)
	if err != nil || len(captured.Journals) != 0 {
		t.Fatal("a book with no journals folder is a book with no entries", err)
	}
}
