package booksync

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/irisbooks/iris/book"
)

func TestSyncLockRetainsExclusionAndRejectsRedirectedRuntime(t *testing.T) {
	t.Run("normal exclusion", func(t *testing.T) {
		root := t.TempDir()
		unlock, err := Lock(root)
		if err != nil {
			t.Fatal(err)
		}
		if second, err := Lock(root); err == nil {
			second()
			t.Fatal("concurrent writer acquired lock")
		}
		unlock()
		unlock, err = Lock(root)
		if err != nil {
			t.Fatal("released lock cannot be reused", err)
		}
		unlock()
	})
	t.Run("runtime directory link", func(t *testing.T) {
		root, outside := t.TempDir(), t.TempDir()
		if err := os.Symlink(outside, filepath.Join(root, book.DirIris)); err != nil {
			t.Skip(err)
		}
		if unlock, err := Lock(root); err == nil {
			unlock()
			t.Fatal("runtime symlink accepted")
		}
		entries, err := os.ReadDir(outside)
		if err != nil || len(entries) != 0 {
			t.Fatal("lock creation wrote outside Book", entries, err)
		}
	})
	t.Run("lock file link", func(t *testing.T) {
		root, outside := t.TempDir(), t.TempDir()
		if err := os.Mkdir(filepath.Join(root, book.DirIris), 0o700); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(outside, "do-not-create")
		if err := os.Symlink(target, filepath.Join(root, book.DirIris, "sync.lock")); err != nil {
			t.Skip(err)
		}
		if unlock, err := Lock(root); err == nil {
			unlock()
			t.Fatal("lock-file symlink accepted")
		}
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Fatal("lock created a redirected target", err)
		}
	})
}
