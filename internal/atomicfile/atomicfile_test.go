package atomicfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func check(t *testing.T, path, content string, mode fs.FileMode) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != content {
		t.Fatalf("%s holds %q, %v; want %q", path, raw, err, content)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != mode {
		t.Errorf("%s has mode %v; want %v", path, info.Mode().Perm(), mode)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Errorf("the folder holds %v, %v; want only the file", entries, err)
	}
}

func TestWriteKeepsTheModeOfTheFileItReplaces(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "folder", "file.yaml")
	if err := Write(path, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	check(t, path, "one", 0o600)
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := Write(path, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	check(t, path, "two", 0o640)
}

func TestWriteModeSetsTheMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "program")
	for _, mode := range []fs.FileMode{0o600, 0o777} {
		if err := WriteMode(path, []byte("x"), mode); err != nil {
			t.Fatal(err)
		}
		check(t, path, "x", mode)
	}
}

func TestWriteInReplacesOnlyAnExistingFile(t *testing.T) {
	folder := t.TempDir()
	dir, err := os.OpenRoot(folder)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := WriteIn(dir, "book.yaml", []byte("x")); !os.IsNotExist(err) {
		t.Fatalf("wrote a file that wasn't there: %v", err)
	}
	path := filepath.Join(folder, "book.yaml")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteIn(dir, "book.yaml", []byte("new")); err != nil {
		t.Fatal(err)
	}
	check(t, path, "new", 0o600)
}

// A write that fails leaves the old file and nothing beside it.
func TestAFailedWriteLeavesTheOldFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.MkdirAll(filepath.Join(path, "in the way"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Write(path, []byte("x"), 0o644); err == nil {
		t.Fatal("replaced a folder that isn't empty")
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Errorf("left behind: %v, %v", entries, err)
	}
}

func TestWriteUnderStaysInsideTheRoot(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	victim := filepath.Join(outside, "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{"folder": outside, "file.md": victim, "dangling.md": filepath.Join(outside, "new")} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Skip(err)
		}
	}
	var linked *LinkedFolderError
	for _, rel := range []string{"folder/a.md", "folder/deeper/a.md", "folder/victim"} {
		if err := WriteUnder(root, rel, []byte("x"), 0o644); !errors.As(err, &linked) || linked.Path != "folder" {
			t.Errorf("%s: %v; want the linked folder refused", rel, err)
		}
	}
	for _, rel := range []string{"../a.md", "/a.md", "a/../../b.md", "", "."} {
		if err := WriteUnder(root, rel, []byte("x"), 0o644); err == nil {
			t.Errorf("%q was accepted", rel)
		}
	}
	// A link in the file's own place is replaced.
	for _, rel := range []string{"file.md", "dangling.md", "new/folder/a.md"} {
		if err := WriteUnder(root, rel, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, filepath.FromSlash(rel))
		if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
			t.Errorf("%s is not a regular file: %v, %v", rel, info, err)
		}
	}
	check(t, victim, "keep", 0o600)
}
