package overlay

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"
	"testing/fstest"
	"time"

	"github.com/irisbooks/iris/minisign"
)

// A released overlay version travels as a bundle: `<id>@<version>.tar.gz`
// (the `<id>/` tree) plus `<id>@<version>.tar.gz.minisig`, attached to the
// `<id>@<version>` release of github.com/irisbooks/overlays and signed with
// the same minisign key as the iris binaries. The CLI and the server load
// a bundle through LoadBundle only, so both accept exactly the same bytes.
//
// The signature's trusted comment must carry `overlay:<id>@<version>`: a
// validly signed bundle of one version cannot be served under another
// version's name. The extracted overlay.yaml must agree as well.

// ReleasePublicKey is the IrisBooks release key (minisign, key id
// 11D9CC26444B9F65) — the one install.sh verifies binaries with.
const ReleasePublicKey = minisign.ReleasePublicKey

// Bundle caps. The published jp overlay is ~20 KiB compressed; these leave
// room for growth while keeping a hostile bundle from exhausting memory.
const (
	maxBundleBytes    = 4 << 20 // compressed
	maxBundleExpanded = 8 << 20
	maxBundleFileSize = 512 << 10
	maxBundleFiles    = 512
)

// ErrBadSignature is returned when a bundle's signature does not verify
// against the key, or names another version.
var ErrBadSignature = minisign.ErrBadSignature

// BundleName is the release-asset file name of pin's bundle.
func BundleName(pin string) string { return pin + ".tar.gz" }

// LoadBundle verifies sig over tarGz with pubkey (a minisign public key
// line), extracts the tree and loads it. It returns the overlay and the
// extracted FS (rooted so that `<id>/` is the overlay directory, for
// RunSuites). pin must be `<id>@<version>`.
func LoadBundle(tarGz, sig []byte, pin, pubkey string) (*Overlay, fs.FS, error) {
	id, _ := ParsePin(pin)
	if !ValidPin(pin) {
		return nil, nil, fmt.Errorf("overlay bundle: %q is not <id>@<version>", pin)
	}
	if len(tarGz) > maxBundleBytes {
		return nil, nil, fmt.Errorf("overlay bundle %s: %d bytes, at most %d", pin, len(tarGz), maxBundleBytes)
	}
	comment, err := minisign.Verify(tarGz, sig, pubkey)
	if err != nil {
		return nil, nil, fmt.Errorf("overlay bundle %s: %w", pin, err)
	}
	if !trustedCommentNames(comment, pin) {
		return nil, nil, fmt.Errorf("overlay bundle %s: %w (trusted comment %q)", pin, ErrBadSignature, comment)
	}
	fsys, err := extractBundle(tarGz, id)
	if err != nil {
		return nil, nil, fmt.Errorf("overlay bundle %s: %w", pin, err)
	}
	o, err := Load(fsys, id)
	if err != nil {
		return nil, nil, err
	}
	if o.Pin() != pin {
		return nil, nil, fmt.Errorf("overlay bundle %s: overlay.yaml says %s", pin, o.Pin())
	}
	return o, fsys, nil
}

// trustedCommentNames reports whether one tab-separated field of the
// trusted comment is exactly `overlay:<pin>`.
func trustedCommentNames(comment, pin string) bool {
	for _, f := range strings.Split(comment, "\t") {
		if f == "overlay:"+pin {
			return true
		}
	}
	return false
}

// extractBundle reads a gzipped tar into memory. Only regular files under
// `<id>/` are accepted — no links, devices, absolute or `..` paths — and
// the caps above bound what a hostile bundle can make us hold.
func extractBundle(tarGz []byte, id string) (fstest.MapFS, error) {
	zr, err := gzip.NewReader(bytes.NewReader(tarGz))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(io.LimitReader(zr, maxBundleExpanded+1))
	out := fstest.MapFS{}
	var total int64
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		name := strings.TrimPrefix(h.Name, "./")
		clean := path.Clean(name)
		if clean != strings.TrimSuffix(name, "/") || !fs.ValidPath(clean) || (clean != id && !strings.HasPrefix(clean, id+"/")) {
			return nil, fmt.Errorf("entry %q is outside %s/", h.Name, id)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeReg:
		default:
			return nil, fmt.Errorf("entry %q is not a regular file", h.Name)
		}
		if h.Size > maxBundleFileSize {
			return nil, fmt.Errorf("entry %q is %d bytes, at most %d", h.Name, h.Size, maxBundleFileSize)
		}
		if total += h.Size; total > maxBundleExpanded {
			return nil, fmt.Errorf("expands past %d bytes", maxBundleExpanded)
		}
		if len(out) >= maxBundleFiles {
			return nil, fmt.Errorf("more than %d files", maxBundleFiles)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return nil, err
		}
		if _, exists := out[clean]; exists {
			return nil, fmt.Errorf("duplicate entry %q", clean)
		}
		out[clean] = &fstest.MapFile{Data: data, Mode: 0o644}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty bundle")
	}
	return out, nil
}

// WriteBundle writes the overlay directory id inside fsys as a gzipped
// tar, deterministically: sorted paths, zero timestamps and owners, mode
// 0644 — so anyone can rebuild a release's tarball from its tag and get
// the same bytes the signature covers.
func WriteBundle(w io.Writer, fsys fs.FS, id string) error {
	var files []string
	err := fs.WalkDir(fsys, id, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", p)
		}
		files = append(files, p)
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(files)
	zw, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	zw.ModTime = time.Time{}
	tw := tar.NewWriter(zw)
	for _, p := range files {
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		h := &tar.Header{Name: p, Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg, Format: tar.FormatUSTAR, ModTime: time.Unix(0, 0).UTC()}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if _, err := tw.Write(data); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return zw.Close()
}
