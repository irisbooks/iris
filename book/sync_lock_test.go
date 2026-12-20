package book

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSyncLockRetainsExclusionAndRejectsRedirectedRuntime(t *testing.T) {
	t.Run("normal exclusion", func(t *testing.T) {
		root := t.TempDir()
		unlock, err := LockSync(root)
		if err != nil {
			t.Fatal(err)
		}
		if second, err := LockSync(root); err == nil {
			second()
			t.Fatal("concurrent writer acquired lock")
		}
		unlock()
		unlock, err = LockSync(root)
		if err != nil {
			t.Fatal("released lock cannot be reused", err)
		}
		unlock()
	})
	t.Run("runtime directory link", func(t *testing.T) {
		root, outside := t.TempDir(), t.TempDir()
		if err := os.Symlink(outside, filepath.Join(root, DirIris)); err != nil {
			t.Skip(err)
		}
		if unlock, err := LockSync(root); err == nil {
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
		if err := os.Mkdir(filepath.Join(root, DirIris), 0o700); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(outside, "do-not-create")
		if err := os.Symlink(target, filepath.Join(root, DirIris, "sync.lock")); err != nil {
			t.Skip(err)
		}
		if unlock, err := LockSync(root); err == nil {
			unlock()
			t.Fatal("lock-file symlink accepted")
		}
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Fatal("lock created a redirected target", err)
		}
	})
}
