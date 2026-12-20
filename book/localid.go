package book

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/irisbooks/iris/idgen"
)

// FileLocalID names the local-only identifier file that lives inside a
// book at `.iris/local-id`. It is NOT the book's server-side book_id
// (that one lives in config/book.yaml and is assigned by the server on
// link). This file is purely a machine-stable key for per-book local
// state — the SQLite index DB filename, the per-book sync queue dir,
// and any other on-machine state that has to survive folder renames
// and link/unlink cycles.
//
// Why separate: the book may exist without a server identity (fully
// offline use, unlinked state). Keying local state on the server ID
// fails in that case. Keying on the book folder path fails when the
// user renames the folder. The `.iris/local-id` file travels with the
// book folder and survives both.
//
// `.iris/` carries its own `.gitignore` (EnsureRuntimeDir) and never
// syncs, so this file stays out of git history and the IrisBooks sync
// protocol.
const FileLocalID = ".iris/local-id"

// EnsureLocalID returns the book's local ID, creating or self-healing
// the file as needed. The returned ID is always `lb_<26 Crockford>` —
// disjoint by prefix from server-minted `bk_*` ids, so a caller can
// tell the two apart without consulting any other state.
//
// Callers: desktop opens and any other local tooling that needs a
// stable per-book key (primarily index.Open for the SQLite filename
// and cmd/desktop/sync.go for the sync queue dir).
//
// Self-heal cases (in priority order):
//
//  1. File exists and contains a valid `lb_<26>` → return it.
//  2. File missing but `book.yaml.book_id` is `lb_<26>` → adopt that
//     id (the user copied a book folder without `.iris/`, which git and
//     sync leave behind — book.yaml is the next-best authority).
//  3. File holds anything else (legacy `bk_<26>`, the old "local"
//     sentinel, blank, malformed): mint fresh `lb_<26>`, rewrite the
//     file. SQLite index keyed off the prior id is no longer reachable;
//     next access rebuilds.
//
// If both files hold `lb_<26>` ids that disagree, prefer `.iris/local-id`
// (the authoritative local handle) and log a warning. This shouldn't
// happen in normal flows.
func EnsureLocalID(bookRoot string) (string, error) {
	target := filepath.Join(bookRoot, FileLocalID)
	stored, fileErr := readTrimmedFile(target)
	if fileErr != nil && !os.IsNotExist(fileErr) {
		return "", fmt.Errorf("read local-id: %w", fileErr)
	}

	if stored != "" && isLocalBookID(stored) {
		// Cross-check book.yaml; warn (don't block) on disagreement.
		if cfgID, _ := readBookIDFromYAML(bookRoot); cfgID != "" && isLocalBookID(cfgID) && cfgID != stored {
			log.Printf("book: lb_id mismatch (book.yaml=%s, .iris/local-id=%s); preferring .iris/local-id", cfgID, stored)
		}
		// Most commands read the id first, so this is where a .iris/
		// without its .gitignore gets one. Best effort: an existing id
		// must stay readable from a read-only folder.
		_ = EnsureRuntimeDir(bookRoot)
		return stored, nil
	}

	// File missing or holds a legacy/malformed value. If book.yaml
	// already carries a valid lb_id we adopt it — covers the
	// "user copied the folder without .iris/" case.
	if cfgID, _ := readBookIDFromYAML(bookRoot); isLocalBookID(cfgID) {
		if err := writeLocalIDFile(bookRoot, cfgID); err != nil {
			return "", err
		}
		return cfgID, nil
	}

	id := string(idgen.NewLocalBookID())
	if err := writeLocalIDFile(bookRoot, id); err != nil {
		return "", err
	}
	return id, nil
}

func readTrimmedFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

func writeLocalIDFile(bookRoot, id string) error {
	if err := EnsureRuntimeDir(bookRoot); err != nil {
		return fmt.Errorf("create .iris dir: %w", err)
	}
	if err := os.WriteFile(filepath.Join(bookRoot, FileLocalID), []byte(id+"\n"), 0o644); err != nil {
		return fmt.Errorf("write local-id: %w", err)
	}
	return nil
}

// readBookIDFromYAML returns book.yaml's book_id field if present, or
// the empty string on any error. Used by EnsureLocalID for self-heal
// fallback; callers don't need to distinguish "missing" from "broken"
// because every recovery path is the same (mint fresh).
func readBookIDFromYAML(bookRoot string) (string, error) {
	cfg, err := ParseConfigFile(filepath.Join(bookRoot, FileBook))
	if err != nil {
		return "", err
	}
	return cfg.BookID, nil
}

// isLocalBookID is a thin wrapper over idgen.IsLocalBookID, kept under
// the book package's own name so callers in this package read naturally.
func isLocalBookID(s string) bool { return idgen.IsLocalBookID(s) }
