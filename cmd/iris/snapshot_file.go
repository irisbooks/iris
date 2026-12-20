package main

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/irisbooks/iris/book"
)

const maxSnapshotFileBytes = 4 << 20

// Pin each real parent directory with os.Root, so a concurrent rename or
// symlink cannot redirect publication outside the Book.
func snapshotParent(root, rel string, create bool) (*os.Root, string, error) {
	rel = filepath.ToSlash(rel)
	if !fs.ValidPath(rel) || !strings.HasPrefix(rel, book.DirOverlayPackages+"/") {
		return nil, "", fmt.Errorf("invalid retained snapshot path %q", rel)
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, "", err
	}
	parts := strings.Split(rel, "/")
	for _, part := range parts[:len(parts)-1] {
		info, err := dir.Lstat(part)
		if os.IsNotExist(err) && create {
			if err = dir.Mkdir(part, 0o755); err == nil || os.IsExist(err) {
				info, err = dir.Lstat(part)
			}
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			dir.Close()
			if err != nil {
				return nil, "", err
			}
			return nil, "", fmt.Errorf("snapshot parent %s must be a real directory", part)
		}
		next, err := dir.OpenRoot(part)
		dir.Close()
		if err != nil {
			return nil, "", err
		}
		dir = next
	}
	return dir, parts[len(parts)-1], nil
}

func readSnapshotFile(root, rel string) ([]byte, error) {
	dir, name, err := snapshotParent(root, rel, false)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	info, err := dir.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSnapshotFileBytes {
		return nil, fmt.Errorf("snapshot %s must be a regular file within 4 MiB", rel)
	}
	f, err := dir.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxSnapshotFileBytes+1))
	if err == nil && len(raw) > maxSnapshotFileBytes {
		err = fmt.Errorf("snapshot %s exceeds 4 MiB", rel)
	}
	return raw, err
}

// A hard-link publication refuses replacement atomically, including when two
// installers race after preflight. Identical copies make retries idempotent.
func writeImmutableSnapshot(root, rel string, raw []byte) error {
	if len(raw) > maxSnapshotFileBytes {
		return fmt.Errorf("snapshot %s exceeds 4 MiB", rel)
	}
	dir, name, err := snapshotParent(root, rel, true)
	if err != nil {
		return err
	}
	defer dir.Close()
	tmp := ".snapshot-" + rand.Text()
	f, err := dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer dir.Remove(tmp)
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = dir.Link(tmp, name); !os.IsExist(err) {
		return err
	}
	old, err := readSnapshotFile(root, rel)
	if err != nil {
		return err
	}
	if !bytes.Equal(old, raw) {
		return fmt.Errorf("retained snapshot conflicts at %s; refusing replacement", rel)
	}
	return nil
}
