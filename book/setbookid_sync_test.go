package book

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetBookIDRetainsOldSyncState(t *testing.T) {
	root := filepath.Join(t.TempDir(), "book")
	cfg, err := InitBook(InitOptions{Path: root, FiscalYear: 2025, Region: "JP"})
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"state.json":                `{"cursor":"old-cursor","closed_fys":[2025],"require_post_approval":true}`,
		"sync-queue.json":           `[{"op":"delete","path":"raw/old.csv","book_id":"old-cloud"}]`,
		"attention.json":            `[{"path":"journals/old.md"}]`,
		"snapshot/notes/old.md":     "Old remote content.\n",
		"snapshot/config/book.yaml": "old cloud configuration\n",
	}
	for rel, content := range files {
		path := filepath.Join(root, ".iris/sync", rel)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	original, _ := os.ReadFile(filepath.Join(root, FileBook))
	newID := "bk_01arz3ndektsv4rrffq69g5fav"
	if err := SetBookID(root, newID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".iris/sync")); !os.IsNotExist(err) {
		t.Fatalf("old state remains active: %v", err)
	}
	backups, err := filepath.Glob(filepath.Join(root, ".iris/sync-before-link-*"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups=%v err=%v", backups, err)
	}
	for rel, content := range files {
		retained, err := os.ReadFile(filepath.Join(backups[0], rel))
		if err != nil || string(retained) != content {
			t.Fatalf("lost old sync state %s: %q, %v", rel, retained, err)
		}
	}
	updated, _ := os.ReadFile(filepath.Join(root, FileBook))
	if !bytes.Equal(updated, bytes.Replace(original, []byte(cfg.BookID), []byte(newID), 1)) {
		t.Fatal("link must change only the identity in config")
	}
	localID, err := EnsureLocalID(root)
	if err != nil || localID != cfg.BookID {
		t.Fatalf("local identity changed: %q %v", localID, err)
	}
	// Same-target linking must preserve the new target's receipts.
	path := filepath.Join(root, ".iris/sync/state.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("new state"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := SetBookID(root, newID); err != nil {
		t.Fatal(err)
	}
	retained, _ := os.ReadFile(path)
	if string(retained) != "new state" {
		t.Fatal("same-target link reset sync state")
	}
}

func TestSetBookIDRestoresStateAfterWriteFailure(t *testing.T) {
	root := filepath.Join(t.TempDir(), "book")
	if _, err := InitBook(InitOptions{Path: root, Region: "JP"}); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(root, ".iris/sync/state.json")
	if err := os.MkdirAll(filepath.Dir(state), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(state, []byte("original receipts"), 0600); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(root, FileBook))
	wantErr := errors.New("fixture disk failure")
	err := setBookID(root, "bk_01arz3ndektsv4rrffq69g5fav", func(string, []byte) error {
		if _, err := os.Stat(state); !os.IsNotExist(err) {
			t.Fatal("old state must be inactive before the new identity can be written")
		}
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(root, FileBook))
	retained, _ := os.ReadFile(state)
	if !bytes.Equal(before, after) || string(retained) != "original receipts" {
		t.Fatal("failed attachment changed the book or lost its receipts")
	}
	backups, _ := filepath.Glob(filepath.Join(root, ".iris/sync-before-link-*"))
	if len(backups) != 0 {
		t.Fatal("successful rollback left a redundant backup")
	}
}

func TestSetBookIDRefusesSymlinkSyncState(t *testing.T) {
	root := filepath.Join(t.TempDir(), "book")
	if _, err := InitBook(InitOptions{Path: root, Region: "JP"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, ".iris/sync")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	before, _ := os.ReadFile(filepath.Join(root, FileBook))
	err := SetBookID(root, "bk_01arz3ndektsv4rrffq69g5fav")
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("err=%v", err)
	}
	after, _ := os.ReadFile(filepath.Join(root, FileBook))
	if !bytes.Equal(before, after) {
		t.Fatal("refused link changed book identity")
	}
}
