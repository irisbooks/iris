package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/irisbooks/iris/book"
)

// Write conflicts are file-native. When `iris sync` hits one it materializes
// it into the working tree: the WINNING (server) version takes the canonical
// path, and YOUR version is set aside as a non-syncable <path>.conflicted
// sidecar (see book.ConflictSuffix). The sidecar never syncs, never projects,
// and is never parsed as a journal: it's scratch for the merge. `iris sync`
// refuses the whole pass while ANY sidecar exists, so you can't half-sync or
// re-conflict a mid-merge file.
//
// Resolving needs no command: edit the canonical file into the merged result
// (or copy the sidecar over it to keep yours), delete the sidecar, and run
// `iris sync`. `iris diff` lists the open ones; iris view offers keep mine /
// keep the cloud's for each.

// conflictRecordCount returns how many conflict sidecars are outstanding in
// the working tree. Silent on any error so callers (e.g. the validate
// footer) can fold it in without affecting their exit semantics.
func conflictRecordCount(bookRoot string) int {
	sidecars, err := book.FindConflictSidecars(bookRoot)
	if err != nil {
		return 0
	}
	return len(sidecars)
}

// errNoConflict says a path has no set-aside copy to resolve.
var errNoConflict = errors.New("no conflict sidecar")

// resolveConflictFiles applies a resolution on disk, for the page `iris view`
// serves. Keeping the cloud's drops this computer's set-aside copy: the
// canonical path already holds the server version, materialized at conflict
// time. Keeping mine puts the set-aside copy back on the canonical path for
// the next sync to push, rebased on the server sha the engine recorded when
// it materialized the conflict.
func resolveConflictFiles(bookPath, canonical, keep string) error {
	sidecarRel := book.ConflictSidecarPath(canonical)
	sidecarAbs := filepath.Join(bookPath, filepath.FromSlash(sidecarRel))
	canonicalAbs := filepath.Join(bookPath, filepath.FromSlash(canonical))
	if _, err := os.Stat(sidecarAbs); err != nil {
		return fmt.Errorf("%w for %s (looked for %s)", errNoConflict, canonical, sidecarRel)
	}
	if keep == "mine" {
		mine, err := os.ReadFile(sidecarAbs)
		if err != nil {
			return fmt.Errorf("read sidecar: %w", err)
		}
		if err := book.WriteFileAtomic(canonicalAbs, mine); err != nil {
			return fmt.Errorf("write canonical: %w", err)
		}
	}
	if err := os.Remove(sidecarAbs); err != nil {
		return fmt.Errorf("remove sidecar: %w", err)
	}
	return nil
}
