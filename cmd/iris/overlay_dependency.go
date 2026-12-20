package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/irisbooks/iris/book"
)

// Preflight the complete store before publishing any new immutable reference.
// Count pending identities once, and reject conflicting duplicates before IO.
func checkOverlaySnapshotAdditions(root string, pending []book.SeedFile) error {
	existing, err := overlayDependencyHashes(root)
	if err != nil {
		return err
	}
	total := int64(0)
	for path := range existing {
		info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			return err
		}
		total += info.Size()
	}
	additions := map[string][]byte{}
	for _, file := range pending {
		if old, duplicate := additions[file.Path]; duplicate {
			if !bytes.Equal(old, file.Content) {
				return fmt.Errorf("conflicting pending snapshot identity %s", file.Path)
			}
			continue
		}
		if _, present := existing[file.Path]; present {
			continue // The caller already checked exact bytes.
		}
		additions[file.Path] = file.Content
		total += int64(len(file.Content))
		if len(file.Content) > 4<<20 || total > 64<<20 || len(existing)+len(additions) > 1024 {
			return fmt.Errorf("Package dependency snapshot exceeds file/count/64 MiB budget")
		}
	}
	return nil
}

// Context and completion previews bind both definitions and source records.
// A retained package remains data; hashing it never compiles or activates it.
func overlayDependencyHashes(root string) (map[string]string, error) {
	out := map[string]string{}
	total := int64(0)
	for _, dir := range []string{book.DirOverlays, book.DirOverlayPackages} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			if !d.Type().IsRegular() {
				return fmt.Errorf("Package dependency %s is not a regular file", p)
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			total += info.Size()
			if info.Size() > 4<<20 || total > 64<<20 || len(out) >= 1024 {
				return fmt.Errorf("Package dependency snapshot exceeds file/count/64 MiB budget")
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			out[rel] = book.HashBytes(raw)
			if book.IsBinaryPath(rel) {
				out[rel] = book.HashRawBytes(raw)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
