package overlays

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Vendored is the vendored tree at dir (this directory in a checkout), seen
// the way FS is: only its <id>@<version> directories, every version vendored
// here. The binary embeds just the starter set (catalog_embed.go); the tests
// read this.
func Vendored(dir string) fs.FS { return pinDirs{os.DirFS(dir)} }

// TestIndex is the signed package index the tests read in place of Catalog
// (dir/testdata, dir this directory in a checkout): a published index whose
// every version is vendored. Catalog follows production and may list versions
// that are released from their upstream tags and never vendored.
func TestIndex(dir string) (data, sig []byte, err error) {
	if data, err = os.ReadFile(filepath.Join(dir, "testdata", "catalog.json")); err != nil {
		return nil, nil, err
	}
	sig, err = os.ReadFile(filepath.Join(dir, "testdata", "catalog.json.minisig"))
	return data, sig, err
}

type pinDirs struct{ fs.FS }

func (p pinDirs) ReadDir(name string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(p.FS, name)
	if err != nil || name != "." {
		return entries, err
	}
	out := entries[:0:0]
	for _, e := range entries {
		if e.IsDir() && strings.Contains(e.Name(), "@") {
			out = append(out, e)
		}
	}
	return out, nil
}

func (p pinDirs) Open(name string) (fs.File, error) {
	if top, _, _ := strings.Cut(name, "/"); name != "." && !strings.Contains(top, "@") {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return p.FS.Open(name)
}
