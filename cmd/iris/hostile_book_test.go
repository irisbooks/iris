package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
)

// A book can come from someone else: cloned, unpacked from an archive, or in
// a shared folder. These tests plant in one what its author could, and check
// that a command's writes stay in the book and what it prints is only text.

// hostileBook is a book with one posted entry on account, and a folder outside
// it that holds a file nothing may change.
func hostileBook(t *testing.T) (root, outside, victim string) {
	t.Helper()
	dir := t.TempDir()
	root, outside = filepath.Join(dir, "acme-2026"), filepath.Join(dir, "outside")
	if _, err := book.InitBook(book.InitOptions{Path: root, Region: "JP", Language: "en", FiscalYear: 2026}); err != nil {
		t.Fatal(err)
	}
	plant(t, root, "journals/2026-01/2026-01-05-a.md", "---\nschema_version: 1\ndate: 2026-01-05\nstatus: posted\nlines:\n  - account: Assets:Cash\n    debit: 100\n  - account: Income:Sales\n    credit: 100\n---\n")
	victim = plant(t, outside, "victim", "keep")
	return root, outside, victim
}

func plant(t *testing.T, root, rel, content string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func plantLink(t *testing.T, root, rel, target string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skip(err) // Windows without the right to make links
	}
}

// untouched checks that outside holds the victim file, as it was, and nothing
// else.
func untouched(t *testing.T, outside string) {
	t.Helper()
	if got := readFileText(t, outside, "victim"); got != "keep" {
		t.Errorf("the file outside the book now holds %q", got)
	}
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 1 {
		t.Errorf("the folder outside the book holds %v, %v", entries, err)
	}
}

func irisIn(t *testing.T, args ...string) (code int, out, errs string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code = realMain(captured(&stdout, &stderr), args)
	return code, stdout.String(), stderr.String()
}

func TestExportStaysInTheBook(t *testing.T) {
	root, outside, victim := hostileBook(t)
	cfg, err := book.ParseConfigFile(filepath.Join(root, book.FileBook))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	today := book.Today(cfg.Region).Format("2006-01-02")
	folder, file := cfg.BookID+"-export-"+today, cfg.BookID+"-assets-"+today+".csv"

	// What stands where the export would go by default is refused.
	for _, name := range []string{"journals.csv", "trial-balance.csv", "ledger-assets-cash.csv"} {
		plantLink(t, root, folder+"/"+name, victim)
	}
	plantLink(t, root, file, filepath.Join(outside, "new.csv"))
	for _, args := range [][]string{{"export"}, {"export", "assets"}} {
		if code, _, errs := irisIn(t, args...); code != 1 || !strings.Contains(errs, "already exists") {
			t.Errorf("%v: exit %d, %q", args, code, errs)
		}
	}
	untouched(t, outside)

	// Named with --out, a planted file is replaced and a linked folder refused.
	if code, _, errs := irisIn(t, "export", "--out", folder); code != 0 {
		t.Errorf("exit %d, %q", code, errs)
	}
	plantLink(t, root, "raw", outside)
	for _, args := range [][]string{{"export", "--out", "raw/csv"}, {"export", "assets", "--out", "raw/assets.csv"}} {
		if code, _, errs := irisIn(t, args...); code != 1 || !strings.Contains(errs, "raw must be a real folder") {
			t.Errorf("%v: exit %d, %q", args, code, errs)
		}
	}
	untouched(t, outside)
}

func TestExportNamesItsFolderAfterAPlainID(t *testing.T) {
	root, outside, _ := hostileBook(t)
	config := readFileText(t, root, book.FileBook)
	cfg, err := book.ParseConfigBytes([]byte(config))
	if err != nil {
		t.Fatal(err)
	}
	today := book.Today(cfg.Region).Format("2006-01-02")
	for _, id := range []string{"../outside/drop", `..\outside\drop`, "/drop", `"\x1b[2J"`, `""`} {
		plant(t, root, book.FileBook, strings.Replace(config, cfg.BookID, id, 1))
		here := t.TempDir()
		t.Chdir(here)
		for _, args := range [][]string{{"export", root}, {"export", "assets", root}} {
			if code, _, errs := irisIn(t, args...); code != 0 {
				t.Errorf("%s: %v: exit %d, %q", id, args, code, errs)
			}
		}
		for _, name := range []string{"book-export-" + today, "book-assets-" + today + ".csv"} {
			if _, err := os.Stat(filepath.Join(here, name)); err != nil {
				t.Errorf("%s: %v", id, err)
			}
		}
	}
	untouched(t, outside)
}

func TestExportWritesWhereThePersonSays(t *testing.T) {
	root, _, victim := hostileBook(t)
	link := filepath.Join(t.TempDir(), "link.csv")
	if err := os.Symlink(victim, link); err != nil {
		t.Skip(err)
	}
	if code, _, errs := irisIn(t, "export", "assets", "--out", link, root); code != 0 {
		t.Fatalf("exit %d, %q", code, errs)
	}
	if raw, _ := os.ReadFile(victim); string(raw) == "keep" {
		t.Error("a link outside the book, named by the person, was not followed")
	}
}
