package book

import (
	"fmt"
	"path/filepath"
)

// SafeJoin resolves a book-relative, slash-separated relPath under
// bookRoot, rejecting empty paths and anything that is not local to the
// book: absolute paths, `..` traversal, and on Windows volume-relative
// (`C:x`) and reserved (`NUL`, `COM1`) names. Use it for every path that
// comes from outside the folder: a sync server, a book file's own reference.
func SafeJoin(bookRoot, relPath string) (string, error) {
	if bookRoot == "" {
		return "", fmt.Errorf("no book root")
	}
	if relPath == "" {
		return "", fmt.Errorf("empty path")
	}
	local := filepath.Clean(filepath.FromSlash(relPath))
	// IsLocal accepts "." (and "a/.."): inside the root because it IS the
	// root. A file path never names the book directory itself.
	if !filepath.IsLocal(local) || local == "." {
		return "", fmt.Errorf("unsafe path %q", relPath)
	}
	return filepath.Join(bookRoot, local), nil
}
