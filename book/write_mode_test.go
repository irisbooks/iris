//go:build !windows

package book

import (
	"os"
	"path/filepath"
	"testing"
)

// Rewriting a file must not change its mode (git would show mode churn after
// posting), and a new file must get what os.WriteFile gives it.
func TestWriteFileAtomicMode(t *testing.T) {
	dir := t.TempDir()
	reference := filepath.Join(dir, "reference.md")
	if err := os.WriteFile(reference, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := mode(t, reference)

	created := filepath.Join(dir, "journals", "new.md")
	if err := WriteFileAtomic(created, []byte("a")); err != nil {
		t.Fatal(err)
	}
	if got := mode(t, created); got != want {
		t.Errorf("new file mode = %v; want %v like os.WriteFile", got, want)
	}

	for _, keep := range []os.FileMode{0o600, 0o664} {
		if err := os.Chmod(created, keep); err != nil {
			t.Fatal(err)
		}
		if err := WriteFileAtomic(created, []byte("b")); err != nil {
			t.Fatal(err)
		}
		if got := mode(t, created); got != keep {
			t.Errorf("rewrite changed mode %v to %v", keep, got)
		}
	}
	entries, err := os.ReadDir(filepath.Dir(created))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("temp files left behind: %v", entries)
	}
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}
