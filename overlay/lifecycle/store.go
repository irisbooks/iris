package lifecycle

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booksync"
	"github.com/irisbooks/iris/internal/bykey"
	"github.com/irisbooks/iris/overlay"
)

// The package store is config/overlays/ and config/overlay-packages/: the
// book's own layer and every package copy it keeps. Its limits are book's
// MaxPackageStoreFiles, MaxPackageStoreBytes and MaxPackageStoreFileBytes.

// StoreHashes hashes every file of the store, book-relative path to content
// hash, for previews that bind definitions as well as records. A retained
// package stays data: hashing it never compiles or activates it.
func StoreHashes(root string) (map[string]string, error) {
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
			if info.Size() > book.MaxPackageStoreFileBytes || total > book.MaxPackageStoreBytes || len(out) >= book.MaxPackageStoreFiles {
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

// checkStoreAdditions preflights the whole store with pending added, before
// any of it is written. A pending identity counts once; two pending copies of
// one path with different bytes are refused.
func checkStoreAdditions(root string, pending []book.SeedFile) error {
	existing, err := StoreHashes(root)
	if err != nil {
		return err
	}
	total := int64(0)
	for path := range bykey.All(existing) {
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
		if len(file.Content) > book.MaxPackageStoreFileBytes || total > book.MaxPackageStoreBytes || len(existing)+len(additions) > book.MaxPackageStoreFiles {
			return fmt.Errorf("Package dependency snapshot exceeds file/count/64 MiB budget")
		}
	}
	return nil
}

// storeParent opens each real parent directory of rel with os.Root, so a
// concurrent rename or symlink can't redirect a read or write outside the
// book.
func storeParent(root, rel string, create bool) (*os.Root, string, error) {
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

// ReadStoreFile reads one kept copy, rel under config/overlay-packages/.
func ReadStoreFile(root, rel string) ([]byte, error) {
	dir, name, err := storeParent(root, rel, false)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	info, err := dir.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > book.MaxPackageStoreFileBytes {
		return nil, fmt.Errorf("snapshot %s must be a regular file within 4 MiB", rel)
	}
	f, err := dir.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, book.MaxPackageStoreFileBytes+1))
	if err == nil && len(raw) > book.MaxPackageStoreFileBytes {
		err = fmt.Errorf("snapshot %s exceeds 4 MiB", rel)
	}
	return raw, err
}

// writeStoreFile publishes one copy through a hard link, which refuses to
// replace a file atomically, also when two installers race after their
// preflight. Writing identical bytes again succeeds, so a retry is harmless.
func writeStoreFile(root, rel string, raw []byte) error {
	if len(raw) > book.MaxPackageStoreFileBytes {
		return fmt.Errorf("snapshot %s exceeds 4 MiB", rel)
	}
	dir, name, err := storeParent(root, rel, true)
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
	old, err := ReadStoreFile(root, rel)
	if err != nil {
		return err
	}
	if !bytes.Equal(old, raw) {
		return fmt.Errorf("retained snapshot conflicts at %s; refusing replacement", rel)
	}
	return nil
}

// CopyStore adds the package store of the book at source to the one at
// target, which keeps its own selection, settings and local layer, and every
// snapshot it already holds. It is how a next year's book gets the packages
// earlier records replay with.
func CopyStore(source, target string) error {
	var files []book.SeedFile
	var total int64
	count := 0
	err := filepath.WalkDir(filepath.Join(source, book.DirOverlayPackages), func(p string, d fs.DirEntry, err error) error {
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
			return fmt.Errorf("snapshot source %s is not a regular file", p)
		}
		rel, err := filepath.Rel(source, p)
		if err != nil {
			return err
		}
		count++
		if count > book.MaxPackageStoreFiles {
			return fmt.Errorf("retained snapshot store exceeds 1024 files")
		}
		raw, err := ReadStoreFile(source, filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		total += int64(len(raw))
		if total > book.MaxPackageStoreBytes {
			return fmt.Errorf("retained snapshot store exceeds 64 MiB")
		}
		files = append(files, book.SeedFile{Path: filepath.ToSlash(rel), Content: raw})
		return nil
	})
	if err != nil {
		return err
	}
	return Retain(target, files)
}

// Retain adds files to the package store at root. A file the store already
// holds must have the same bytes, and is left as it is. The whole addition
// is checked against the store limits before the first write, and a
// release's metadata (.json), the mark that its copy is complete, is written
// after its bundle and signature. The caller holds booksync.Lock when root
// is a live book.
func Retain(root string, files []book.SeedFile) error {
	var pending []book.SeedFile
	for _, f := range files {
		if info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(f.Path))); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("snapshot %s is a symbolic link", f.Path)
		}
		old, err := ReadStoreFile(root, f.Path)
		if err == nil {
			if !bytes.Equal(old, f.Content) {
				return fmt.Errorf("retained snapshot conflicts at %s; refusing replacement", f.Path)
			}
			continue
		}
		if !os.IsNotExist(err) {
			return err
		}
		pending = append(pending, f)
	}
	if err := checkStoreAdditions(root, pending); err != nil {
		return err
	}
	sort.SliceStable(pending, func(i, j int) bool {
		return filepath.Ext(pending[i].Path) != ".json" && filepath.Ext(pending[j].Path) == ".json"
	})
	for _, f := range pending {
		if err := writeStoreFile(root, f.Path, f.Content); err != nil {
			return err
		}
	}
	return nil
}

// Install copies releases into the book without selecting them, under the
// book's sync lock, the lock selecting and upgrading take.
func Install(b Book, snapshots []overlay.Snapshot) error {
	if err := book.EnsureWritable(b.Root); err != nil {
		return err
	}
	unlock, err := booksync.Lock(b.Root)
	if err != nil {
		return err
	}
	defer unlock()
	return install(b.Root, snapshots)
}

// install is Install for a caller that holds the lock.
func install(root string, snapshots []overlay.Snapshot) error {
	if err := book.EnsureWritable(root); err != nil {
		return err
	}
	for _, dir := range []string{book.DirConfig, book.DirOverlayPackages} {
		p := filepath.Join(root, dir)
		info, err := os.Lstat(p)
		if os.IsNotExist(err) {
			if err = os.Mkdir(p, 0o755); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("snapshot directory %s must be a real Book directory", dir)
		}
	}
	var files []book.SeedFile
	for _, snap := range snapshots {
		f, err := snap.Files()
		if err != nil {
			return err
		}
		files = append(files, f...)
	}
	return Retain(root, files)
}

// HasLayer says whether the book at root has its own layer.
func HasLayer(root string) bool {
	_, err := os.Stat(filepath.Join(root, filepath.FromSlash(book.DirOverlays), "overlay.yaml"))
	return err == nil
}

// layerParents are overlay.LayerParents for the book at root; nil when
// book.yaml can't be read.
func layerParents(root string) []string {
	cfg, err := book.ParseConfigFile(filepath.Join(root, book.FileBook))
	if err != nil {
		return nil
	}
	return overlay.LayerParents(cfg)
}

// RetainLocal keeps a copy of the book's own layer, as it runs now, before a
// record names it (a recipe's provenance, a completed field). expected is
// the identity the record names, book:<sha>; the layer must still be that
// one. With no layer and nothing expected it does nothing. The caller holds
// booksync.Lock.
func RetainLocal(b Book, expected string) error {
	if err := book.EnsureWritable(b.Root); err != nil {
		return err
	}
	if !HasLayer(b.Root) {
		if expected != "" {
			return fmt.Errorf("the book's own package layer disappeared while calculating; preview again")
		}
		return nil
	}
	sha, files, err := overlay.RetainBookLayer(os.DirFS(b.Root), layerParents(b.Root))
	if err != nil {
		return err
	}
	if expected != "" && expected != "book:"+sha {
		return fmt.Errorf("the book's own package layer changed while calculating; preview again")
	}
	return Retain(b.Root, files)
}

// LayerIdentity is the identity of the book's own layer as it runs now,
// book:<sha>, or "" when the book has none.
func LayerIdentity(root string) (string, error) {
	if !HasLayer(root) {
		return "", nil
	}
	sha, _, err := overlay.RetainBookLayer(os.DirFS(root), layerParents(root))
	if err != nil {
		return "", err
	}
	return "book:" + sha, nil
}
