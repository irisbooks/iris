package book

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/idgen"
)

func TestEnsureLocalID_FreshBook(t *testing.T) {
	root := t.TempDir()

	id, err := EnsureLocalID(root)
	if err != nil {
		t.Fatalf("EnsureLocalID: %v", err)
	}
	if !idgen.IsLocalBookID(id) {
		t.Fatalf("expected lb_-prefixed id, got %q", id)
	}

	// File on disk matches what we returned, with the trailing newline.
	stored, err := os.ReadFile(filepath.Join(root, FileLocalID))
	if err != nil {
		t.Fatalf("read local-id: %v", err)
	}
	if got := strings.TrimSpace(string(stored)); got != id {
		t.Errorf("on-disk id = %q, returned %q", got, id)
	}

	// Idempotent — second call returns the same id.
	again, err := EnsureLocalID(root)
	if err != nil {
		t.Fatalf("EnsureLocalID (second): %v", err)
	}
	if again != id {
		t.Errorf("second call returned %q, want %q", again, id)
	}
}

// EnsureLocalID self-heals legacy `bk_<26>` ids in `.iris/local-id`.
// Pre-rename, the file held server-shaped ids; after, it must hold lb_*.
func TestEnsureLocalID_LegacyBkRemints(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, FileLocalID)
	legacy := string(idgen.NewBookID()) // bk_<26>
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(target, []byte(legacy+"\n"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	id, err := EnsureLocalID(root)
	if err != nil {
		t.Fatalf("EnsureLocalID: %v", err)
	}
	if !idgen.IsLocalBookID(id) {
		t.Errorf("expected re-mint to lb_, got %q", id)
	}
	if id == legacy {
		t.Errorf("re-mint returned the legacy id verbatim: %q", id)
	}
}

// EnsureLocalID adopts a valid lb_id from book.yaml when `.iris/local-id`
// is missing — the "user copied a book folder without `.iris/`" case
// (`.iris/` is gitignored, so this path is realistic).
func TestEnsureLocalID_AdoptsFromBookYAML(t *testing.T) {
	root := t.TempDir()
	if err := EnsureStandardDirs(root); err != nil {
		t.Fatalf("dirs: %v", err)
	}
	preMinted := string(idgen.NewLocalBookID())
	cfg := Config{
		SchemaVersion:    SchemaVersion,
		BookID:           preMinted,
		Name:             "Test",
		Region:           "JP",
		Language:         "ja",
		FiscalStartMonth: 4,
		Currency:         "JPY",
	}
	if err := WriteYAML(filepath.Join(root, FileBook), cfg); err != nil {
		t.Fatalf("write book.yaml: %v", err)
	}

	id, err := EnsureLocalID(root)
	if err != nil {
		t.Fatalf("EnsureLocalID: %v", err)
	}
	if id != preMinted {
		t.Errorf("expected adopted id %q, got %q", preMinted, id)
	}

	// `.iris/local-id` now exists with the adopted id.
	stored, err := os.ReadFile(filepath.Join(root, FileLocalID))
	if err != nil {
		t.Fatalf("read local-id: %v", err)
	}
	if got := strings.TrimSpace(string(stored)); got != preMinted {
		t.Errorf("on-disk id = %q, want %q", got, preMinted)
	}
}

// InitBook seeds both `.iris/local-id` and `book.yaml.book_id` with the
// same lb_id when no override is supplied — the common path.
func TestInitBook_SeedsBothFilesWithLocalID(t *testing.T) {
	root := t.TempDir()
	cfg, err := InitBook(InitOptions{
		Path:     filepath.Join(root, "book"),
		Name:     "T",
		Region:   "JP",
		Language: "ja",
	})
	if err != nil {
		t.Fatalf("InitBook: %v", err)
	}
	if !idgen.IsLocalBookID(cfg.BookID) {
		t.Errorf("book.yaml.book_id = %q, want lb_-prefixed", cfg.BookID)
	}

	stored, err := os.ReadFile(filepath.Join(root, "book", FileLocalID))
	if err != nil {
		t.Fatalf("read local-id: %v", err)
	}
	if got := strings.TrimSpace(string(stored)); got != cfg.BookID {
		t.Errorf(".iris/local-id = %q, book.yaml.book_id = %q (must match)", got, cfg.BookID)
	}
}
