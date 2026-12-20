package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Spelled with escapes so an editor can't quietly normalize them.
const (
	composedName   = "\u30b5\u30f3\u30d7\u30eb"       // プ as one code point (NFC)
	decomposedName = "\u30b5\u30f3\u30d5\u309a\u30eb" // フ plus a combining ゜ (NFD)
)

func resolvedTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// The test asks the file system how it treats each spelling, so it checks the
// right thing on macOS, which merges them, and on Linux, which keeps them apart.
func TestStoredFolderPathFollowsTheFileSystem(t *testing.T) {
	dir := resolvedTempDir(t)
	for _, c := range []struct{ stored, other string }{
		{composedName, decomposedName},
		{"Books", "books"},
	} {
		stored, other := filepath.Join(dir, c.stored), filepath.Join(dir, c.other)
		if err := os.Mkdir(stored, 0o755); err != nil {
			t.Fatal(err)
		}
		if got := storedFolderPath(stored); got != stored {
			t.Fatalf("%q became %q", stored, got)
		}
		if _, err := os.Stat(other); err == nil {
			if got := storedFolderPath(other); got != stored {
				t.Fatalf("one folder, two spellings: %q gave %q, want %q", other, got, stored)
			}
			continue
		}
		// A folder of its own here: it must not be taken for the first one.
		if err := os.Mkdir(other, 0o755); err != nil {
			t.Fatal(err)
		}
		if got := storedFolderPath(other); got != other {
			t.Fatalf("two folders: %q became %q", other, got)
		}
	}
	missing := filepath.Join(dir, "missing", "deeper")
	if got := storedFolderPath(missing); got != missing {
		t.Fatal(got)
	}
}

func TestBookFolderNamesKeepEveryScript(t *testing.T) {
	for name, want := range map[string]string{
		"Acme Design":       "acme-design",
		"Acme & Co.":        "acme-co",
		"  __Shop--2026__ ": "shop-2026",
		"サンプル商店":            "サンプル商店",
		"サンプル　商店":           "サンプル-商店",
		"Café Été":          "café-été",
		"Cafe\u0301":        "cafe\u0301",
		decomposedName:      decomposedName,
		"!!!":               "book",
		"":                  "book",
		"株式会社サンプル（本店）":      "株式会社サンプル本店",
	} {
		if got := slugForBookName(name); got != want {
			t.Errorf("%q: got %q, want %q", name, got, want)
		}
	}
	long := slugForBookName(string(make([]rune, 0)) + repeatRune('帳', 100))
	if n := len([]rune(long)); n != slugMaxRunes || len(long) > 255-len("-999") {
		t.Fatal(n, len(long))
	}
}

func repeatRune(r rune, n int) string {
	out := make([]rune, n)
	for i := range out {
		out[i] = r
	}
	return string(out)
}
