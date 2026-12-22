package booksync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
)

func TestTransportConfigPreservesNamedSourceAndBinding(t *testing.T) {
	raw := []byte("schema_version: 1\nbook_id: source\nname: Shared\nlanguage: ja\nregion: JP\ncurrency: JPY\nfiscal_year: 2026\nviews:\n- view: management\n  default: true\n  overlays: [missing@999]\n- view: tax\n  overlay_settings: {trap: 'unknown_function()'}\n")
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "config"), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, book.FileBook)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := book.ReadTransportConfig(root)
	if err != nil || info.BookID != "source" || info.Language != "ja" || info.Archived {
		t.Fatal(info, err)
	}
	if _, err := book.ParseConfigBytes(raw); err == nil {
		t.Fatal("transport support must not enable reduced config replacement")
	}
	unlock, err := Lock(root)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := PrepareBinding(root, "https://example.test", "source"); err != nil {
		t.Fatal(err)
	}
	if err := CheckBinding(root, "https://example.test", "source"); err != nil {
		t.Fatal(err)
	}
	if _, err := book.InstallGuides(root, "ja"); err != nil {
		t.Fatal("source-preserving setup refused view-bearing Book", err)
	}
	if err := CheckBinding(root, "https://example.test", "different"); err == nil {
		t.Fatal("view source changed the bound identity")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != string(raw) {
		t.Fatal("transport rewrote the source", err)
	}
	archived := strings.Replace(string(raw), "- view: tax", "- view: tax\n  archive: {locked: true}", 1)
	if err := os.WriteFile(path, []byte(archived), 0600); err != nil {
		t.Fatal(err)
	}
	if info, err := book.ReadTransportConfig(root); err != nil || !info.Archived {
		t.Fatal("unselected archive lock was ignored", info, err)
	}
	if err := PrepareBinding(root, "https://example.test", "source"); err == nil {
		t.Fatal("archive source acquired writable sync state")
	}
	changed := strings.Replace(string(raw), "- view: tax", "- view: tax\n  book_id: different", 1)
	if _, err := book.ParseTransportConfigBytes([]byte(changed)); err == nil {
		t.Fatal("unselected variant changed the transport identity")
	}
}

func TestTransportConfigBounds(t *testing.T) {
	if _, err := book.ParseTransportConfigBytes([]byte(strings.Repeat(" ", booktext.MaxConfigBytes+1))); err == nil {
		t.Fatal("oversized transport config was accepted")
	}
	raw := "schema_version: 1\nbook_id: source\nviews:\n"
	for i := 0; i <= book.MaxSourceViews; i++ {
		raw += "- view: v" + strings.Repeat("a", i+1) + "\n"
		if i == 0 {
			raw += "  default: true\n"
		}
	}
	if _, err := book.ParseTransportConfigBytes([]byte(raw)); err == nil {
		t.Fatal("too many source variants were accepted")
	}
}
