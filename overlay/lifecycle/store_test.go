package lifecycle

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booksync"
	"github.com/irisbooks/iris/overlay"
)

// fillStore adds empty files to the store at root until it holds n.
func fillStore(t *testing.T, root string, n int) {
	t.Helper()
	existing, err := StoreHashes(root)
	if err != nil {
		t.Fatal(err)
	}
	var files []book.SeedFile
	for i := len(existing); i < n; i++ {
		files = append(files, book.SeedFile{Path: fmt.Sprintf("%s/limit/%04d.bin", book.DirOverlayPackages, i)})
	}
	if err := Retain(root, files); err != nil {
		t.Fatal(err)
	}
}

func TestInstallAndLocalRetentionPreflightCompleteStoreBudget(t *testing.T) {
	b, d, _ := reviewBook(t, true, true)
	fillStore(t, b.Root, book.MaxPackageStoreFiles)
	if err := RetainLocal(b, ""); err == nil || !strings.Contains(err.Error(), "budget") {
		t.Fatal("retention published an unusable over-budget store", err)
	}
	if _, err := os.Stat(filepath.Join(b.Root, book.DirOverlayPackages, "local")); !os.IsNotExist(err) {
		t.Fatal("retention wrote files before budget preflight", err)
	}
	if err := Install(b, []overlay.Snapshot{d.snapshots["review@2"]}); err == nil || !strings.Contains(err.Error(), "budget") {
		t.Fatal("installation exceeded the complete store count limit", err)
	}
	if _, err := os.Stat(filepath.Join(b.Root, book.DirOverlayPackages, "review@2.tar.gz")); !os.IsNotExist(err) {
		t.Fatal("installation wrote files before budget preflight", err)
	}
	if err := checkStoreAdditions(t.TempDir(), []book.SeedFile{{Path: "same", Content: []byte("one")}, {Path: "same", Content: []byte("two")}}); err == nil {
		t.Fatal("conflicting pending identities passed preflight")
	}
}

func TestStorePublicationNeverReplacesConcurrentIdentity(t *testing.T) {
	root := t.TempDir()
	rel := book.DirOverlayPackages + "/example@1.tar.gz"
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, data := range [][]byte{[]byte("first identity"), []byte("second identity")} {
		go func() { <-start; results <- writeStoreFile(root, rel, data) }()
	}
	close(start)
	wins := 0
	for range 2 {
		if err := <-results; err == nil {
			wins++
		}
	}
	if wins != 1 {
		t.Fatal("conflicting concurrent identities both published", wins)
	}
	raw, err := ReadStoreFile(root, rel)
	if err != nil || !bytes.Equal(raw, []byte("first identity")) && !bytes.Equal(raw, []byte("second identity")) {
		t.Fatalf("partial snapshot bytes: %q %v", raw, err)
	}
	if err := Retain(root, []book.SeedFile{{Path: rel, Content: raw}}); err != nil {
		t.Fatal("identical retry refused", err)
	}
	if err := Retain(root, []book.SeedFile{{Path: rel, Content: []byte("replacement")}}); err == nil {
		t.Fatal("retained identity replaced")
	}
}

func TestStorePublicationRejectsSymlinkParentsAndOversizedFiles(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, book.DirConfig)); err != nil {
		t.Skip(err)
	}
	if err := Retain(root, []book.SeedFile{{Path: book.DirOverlayPackages + "/example@1.json", Content: []byte("{}")}}); err == nil {
		t.Fatal("snapshot escaped through symlinked config")
	}
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 0 {
		t.Fatal("publication changed the external directory", entries, err)
	}
	if err := Retain(t.TempDir(), []book.SeedFile{{Path: book.DirOverlayPackages + "/big.bin", Content: make([]byte, book.MaxPackageStoreFileBytes+1)}}); err == nil {
		t.Fatal("oversized copy kept")
	}
}

// Install, select and upgrade write the book only under its sync lock, so
// none of them runs beside another, or beside a sync.
func TestChangesTakeTheBooksSyncLock(t *testing.T) {
	b, d, _ := reviewBook(t, false, true)
	plan, err := PrepareUpgrade(b, d.dist(), "review@2")
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := booksync.Lock(b.Root)
	if err != nil {
		t.Fatal(err)
	}
	before := sources(t, b.Root)
	changes := map[string]func() error{
		"install": func() error { return Install(b, []overlay.Snapshot{d.snapshots["review@2"]}) },
		"select":  func() error { _, err := ApplySelect(b, nil, ""); return err },
		"upgrade": func() error { _, err := ApplyPlan(b, d.dist(), plan); return err },
	}
	for name, change := range changes {
		if err := change(); err == nil {
			t.Fatal(name, "ran beside the lock's holder")
		}
	}
	if !equalSources(before, sources(t, b.Root)) {
		t.Fatal("a change wrote the book while another held its lock")
	}
	unlock()
	for _, name := range []string{"install", "select"} {
		if err := changes[name](); err != nil {
			t.Fatal(name, err)
		}
	}
}

func equalSources(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
