package book

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A file is read only when it is a regular one within its size, so a planted
// link to a device or an enormous file can't use up the memory.
func TestFilesAreReadWithinTheirLimit(t *testing.T) {
	dir := t.TempDir()
	big, small := filepath.Join(dir, "big"), filepath.Join(dir, "small")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	// Past every limit, and small enough for a disk without sparse files.
	err = f.Truncate(64 << 20)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(small, []byte("schema_version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := func(target string) string {
		path := filepath.Join(t.TempDir(), "chart-of-accounts.yaml")
		if err := os.Symlink(target, path); err != nil {
			t.Skip(err)
		}
		return path
	}
	readers := map[string]func(string) error{
		"config":  func(p string) error { _, err := ParseConfigFile(p); return err },
		"chart":   func(p string) error { _, err := ParseChartFile(p); return err },
		"rules":   func(p string) error { _, err := ParseRulesFile(p); return err },
		"filing":  func(p string) error { _, err := ParseFilingFile(p); return err },
		"journal": func(p string) error { _, err := ParseJournalFile(p, 0, Units{}); return err },
	}
	for name, read := range readers {
		want := ErrConfigTooLarge
		if name == "journal" {
			want = ErrJournalTooLarge
		}
		if err := read(link(big)); !errors.Is(err, want) {
			t.Errorf("%s: a huge file: %v; want %v", name, err, want)
		}
		if _, err := os.Stat("/dev/zero"); err == nil {
			if err := read(link("/dev/zero")); err == nil || !strings.Contains(err.Error(), "must be a regular file") {
				t.Errorf("%s: /dev/zero: %v", name, err)
			}
		}
	}
	// Someone may keep a config file elsewhere and link to it.
	if _, err := ParseChartFile(link(small)); err != nil {
		t.Errorf("a linked chart: %v", err)
	}
	if raw, err := ReadFileUpTo(small, 18); err != nil || len(raw) != 18 {
		t.Errorf("a file of exactly the limit: %q, %v", raw, err)
	}
	if _, err := ReadFileUpTo(small, 17); !errors.Is(err, errFileTooLarge) {
		t.Errorf("a file over the limit: %v", err)
	}
	if _, err := ParseConfigFile(filepath.Join(dir, "gone")); !os.IsNotExist(err) {
		t.Errorf("a missing file: %v", err)
	}
}

// `iris init` in a folder someone else prepared writes only in that folder.
func TestInitFollowsNoLinks(t *testing.T) {
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	prepare := func(rel, target string) string {
		t.Helper()
		root := t.TempDir()
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, path); err != nil {
			t.Skip(err)
		}
		return root
	}
	opts := InitOptions{Region: "JP", Language: "en", FiscalYear: 2026}
	for _, rel := range []string{FileLocalID, FileAgents, FileClaude, "README.md", FileDecisions, FileChart, FileBook} {
		target := victim
		if rel == FileBook {
			target = filepath.Join(outside, "missing") // or the folder is a book already
		}
		opts.Path = prepare(rel, target)
		if _, err := InitBook(opts); err != nil {
			t.Errorf("%s: %v", rel, err)
		}
		if info, err := os.Lstat(filepath.Join(opts.Path, filepath.FromSlash(rel))); err != nil || !info.Mode().IsRegular() {
			t.Errorf("%s is not a file of the new book: %v", rel, err)
		}
	}
	for _, rel := range append(AllStandardDirs(), DirIris) {
		opts.Path = prepare(rel, outside)
		if _, err := InitBook(opts); err == nil || !strings.Contains(err.Error(), "must be a real folder") {
			t.Errorf("%s: %v; want the linked folder refused", rel, err)
		}
		if entries, _ := os.ReadDir(opts.Path); len(entries) != 1 {
			t.Errorf("%s: a book was begun: %v", rel, entries)
		}
	}
	entries, _ := os.ReadDir(outside)
	if raw, _ := os.ReadFile(victim); string(raw) != "keep" || len(entries) != 1 {
		t.Errorf("outside now holds %v, %q", entries, raw)
	}
}
