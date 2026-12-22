package overlay

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
	"github.com/irisbooks/iris/minisign"
	"github.com/irisbooks/iris/overlays"
	"gopkg.in/yaml.v3"
)

// Snapshot is a complete distribution copy. Hashes detect damage; published
// identity is checked against the release signature or trusted source fingerprint.
// The bundle remains byte-for-byte intact through sync, clone and archives.
type Snapshot struct {
	Pin       string `json:"pin"`
	SHA256    string `json:"sha256"`
	Origin    string `json:"origin"` // embedded | signed
	Bundle    []byte `json:"-"`
	Signature []byte `json:"-"`
}

func SignedSnapshot(bundle, signature []byte, pin, key string) (Snapshot, error) {
	if _, _, err := LoadBundle(bundle, signature, pin, key); err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Pin: pin, SHA256: digest(bundle), Origin: "signed", Bundle: bundle, Signature: signature}, nil
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// EmbeddedSnapshot copies static package bytes without compiling any definition.
// Cloud creation may call this; ordinary resolution never does.
func EmbeddedSnapshot(pin string) (Snapshot, error) {
	if !ValidPin(pin) {
		return Snapshot{}, fmt.Errorf("invalid exact overlay pin %q", pin)
	}
	id, _ := ParsePin(pin)
	tree := fstest.MapFS{}
	catalog := CatalogFS()
	err := fs.WalkDir(catalog, pin, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(catalog, p)
		if err != nil {
			return err
		}
		tree[path.Join(id, strings.TrimPrefix(p, pin+"/"))] = &fstest.MapFile{Data: data, Mode: 0o644}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return Snapshot{}, fmt.Errorf("%w: %s", ErrPinUnavailable, pin)
	}
	if err != nil {
		return Snapshot{}, err
	}
	var b bytes.Buffer
	if err = WriteBundle(&b, tree, id); err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Pin: pin, SHA256: digest(b.Bytes()), Origin: "embedded", Bundle: b.Bytes()}, nil
}

// EmbeddedDefaultPin inspects static directory names, never the CEL compiler.
// StarterIDs lists the packages every new Book starts with, in order (the "*"
// lines of overlays.Starter). This iris carries the newest vendored version of
// each, so creating a Book needs no network.
func StarterIDs() []string { return starterLines("*") }

// RegionPackageIDs lists the packages overlays.Starter suggests adding to a
// business Book of region, in the order they are added. This iris doesn't
// carry them: adding them downloads them.
func RegionPackageIDs(region string) []string {
	if region == "" || region == "*" {
		return nil
	}
	return starterLines(region)
}

func starterLines(region string) []string {
	var ids []string
	for _, line := range strings.Split(overlays.Starter, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && !strings.HasPrefix(fields[0], "#") && strings.EqualFold(fields[0], region) {
			ids = append(ids, fields[1])
		}
	}
	return ids
}

func EmbeddedDefaultPin(id string) string {
	entries, _ := fs.ReadDir(CatalogFS(), ".")
	best := ""
	for _, e := range entries {
		pid, v := ParsePin(e.Name())
		_, old := ParsePin(best)
		if e.IsDir() && pid == id && (best == "" || CompareVersions(v, old) > 0) {
			best = e.Name()
		}
	}
	return best
}

// Files renders immutable snapshot files. Callers must refuse replacement of an
// existing identity, and make these durable before recording a selecting pin.
func (s Snapshot) Files() ([]book.SeedFile, error) {
	if !ValidPin(s.Pin) || s.SHA256 != digest(s.Bundle) {
		return nil, fmt.Errorf("invalid snapshot %q", s.Pin)
	}
	meta, err := jsonx.Marshal(s)
	if err != nil {
		return nil, err
	}
	base := path.Join(book.DirOverlayPackages, s.Pin)
	files := []book.SeedFile{{Path: base + ".json", Content: append(meta, '\n')}, {Path: base + ".tar.gz", Content: s.Bundle}}
	if len(s.Signature) > 0 {
		files = append(files, book.SeedFile{Path: base + ".tar.gz.minisig", Content: s.Signature})
	}
	return files, nil
}

// EmbeddedSeedFiles supplies complete static copies for explicit creation pins.
func EmbeddedSeedFiles(pins []string) ([]book.SeedFile, error) {
	var files []book.SeedFile
	for _, pin := range pins {
		s, err := EmbeddedSnapshot(pin)
		if err != nil {
			return nil, err
		}
		more, err := s.Files()
		if err != nil {
			return nil, err
		}
		files = append(files, more...)
	}
	return files, nil
}

// BookSource has no distribution fallback and performs no writes or network IO.
type BookSource struct {
	FS           fs.FS
	PublicKey    string // empty selects the application release key
	TrustedLocal func(string) bool
}

func readBounded(fsys fs.FS, name string, limit int64) ([]byte, error) {
	if err := snapshotRegularPath(fsys, name); err != nil {
		return nil, err
	}
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("%s exceeds snapshot file limits", name)
	}
	// Also enforce the limit on readers whose Stat size is stale or untrusted.
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s exceeds snapshot file limits", name)
	}
	return data, err
}

// Reject links in every path component: a machine cache reached through a
// symlink is still outside the authoritative Book source contract.
func snapshotRegularPath(fsys fs.FS, name string) error {
	parent := "."
	parts := strings.Split(name, "/")
	for i, part := range parts {
		entries, err := fs.ReadDir(fsys, parent)
		if err != nil {
			return err
		}
		found := false
		for _, entry := range entries {
			if entry.Name() == part {
				found = true
				if entry.Type()&fs.ModeSymlink != 0 {
					return fmt.Errorf("snapshot path %s contains a symbolic link", name)
				}
				if i < len(parts)-1 && !entry.IsDir() {
					return fmt.Errorf("snapshot parent %s is not a directory", part)
				}
				break
			}
		}
		if !found {
			return &fs.PathError{Op: "read", Path: name, Err: fs.ErrNotExist}
		}
		parent = path.Join(parent, part)
	}
	return nil
}

// Read returns verified inert bytes, without parsing expressions or evaluating
// applicability. A missing or damaged copy is an explicit diagnostic.
func (s BookSource) Read(pin string) (Snapshot, error) {
	if !ValidPin(pin) {
		return Snapshot{}, fmt.Errorf("invalid exact overlay pin %q", pin)
	}
	base := path.Join(book.DirOverlayPackages, pin)
	raw, err := readBounded(s.FS, base+".json", 4096)
	if errors.Is(err, fs.ErrNotExist) {
		return Snapshot{}, fmt.Errorf("%w: Book copy %s is missing", ErrPinUnavailable, pin)
	}
	if err != nil {
		return Snapshot{}, err
	}
	var snap Snapshot
	if err = jsonv2.Unmarshal(raw, &snap); err != nil {
		return snap, err
	}
	if snap.Pin != pin {
		return snap, fmt.Errorf("snapshot %s names %s", pin, snap.Pin)
	}
	snap.Bundle, err = readBounded(s.FS, base+".tar.gz", maxBundleBytes)
	if err != nil {
		return snap, err
	}
	if digest(snap.Bundle) != snap.SHA256 {
		return snap, fmt.Errorf("snapshot %s content hash changed", pin)
	}
	switch snap.Origin {
	case "embedded":
		if embeddedFingerprintError != nil {
			return snap, embeddedFingerprintError
		}
		expected := embeddedFingerprints[pin]
		if expected == "" {
			return snap, fmt.Errorf("snapshot %s has no trusted release fingerprint", pin)
		}
		tree, err := snap.Tree()
		if err != nil {
			return snap, err
		}
		id, _ := ParsePin(pin)
		actual, err := packageFingerprint(tree, id)
		if err != nil {
			return snap, err
		}
		if actual != expected {
			return snap, fmt.Errorf("snapshot %s differs from the distributed release; use a distinct local definition", pin)
		}
	case "signed":
		snap.Signature, err = readBounded(s.FS, base+".tar.gz.minisig", 4096)
		if err != nil {
			return snap, err
		}
		key := s.PublicKey
		if key == "" {
			key = ReleasePublicKey
		}
		comment, err := minisign.Verify(snap.Bundle, snap.Signature, key)
		if err != nil {
			return snap, err
		}
		if !trustedCommentNames(comment, pin) {
			return snap, ErrBadSignature
		}
	default:
		return snap, fmt.Errorf("snapshot %s has unknown origin %q", pin, snap.Origin)
	}
	return snap, nil
}

// Tree exposes bounded reference data independently of the local compiler.
func (s Snapshot) Tree() (fs.FS, error) {
	id, _ := ParsePin(s.Pin)
	return extractBundle(s.Bundle, id)
}

func (s BookSource) Lookup(pin string) (*Overlay, error) {
	if strings.HasPrefix(pin, "book:") {
		return s.local(strings.TrimPrefix(pin, "book:"))
	}
	snap, err := s.Read(pin)
	if err != nil {
		return nil, err
	}
	tree, err := snap.Tree()
	if err != nil {
		return nil, err
	}
	id, _ := ParsePin(pin)
	o, err := Load(tree, id)
	if err != nil {
		return nil, err
	}
	if o.Pin() != pin {
		return nil, fmt.Errorf("snapshot %s contains %s", pin, o.Pin())
	}
	o.SnapshotSHA = snap.SHA256
	return withSource(o, s), nil
}

// RetainBookLayer freezes the book layer's content and the packages it runs
// on, pins (the book's selection), and returns its identity: the copy's
// extends names pins (onParents). Nil pins take the layer as its extends
// records it, as for a retained copy. The returned files must be durable
// before changing the active layer or the book's packages.
func RetainBookLayer(fsys fs.FS, pins []string) (string, []book.SeedFile, error) {
	fsys, err := onParents(fsys, book.DirOverlays, pins)
	if err != nil {
		return "", nil, err
	}
	sha, files, err := layerSHA(fsys, book.DirOverlays)
	if err != nil {
		return "", nil, err
	}
	out := make([]book.SeedFile, 0, len(files))
	captured := fstest.MapFS{}
	for _, file := range files {
		raw, err := readBounded(fsys, file, maxBookLayerFileBytes)
		if err != nil {
			return "", nil, err
		}
		captured[file] = &fstest.MapFile{Data: raw}
		out = append(out, book.SeedFile{Path: path.Join(book.DirOverlayPackages, "local", sha, file), Content: raw})
	}
	actual, _, err := layerSHA(captured, book.DirOverlays)
	if err != nil {
		return "", nil, err
	}
	if actual != sha {
		return "", nil, fmt.Errorf("book layer changed while retaining exact source; retry")
	}
	return sha, out, nil
}

func (s BookSource) local(sha string) (*Overlay, error) {
	decoded, err := hex.DecodeString(sha)
	if err != nil || len(decoded) != sha256.Size {
		return nil, fmt.Errorf("invalid local overlay identity %q", sha)
	}
	if s.TrustedLocal == nil || !s.TrustedLocal(sha) {
		return nil, fmt.Errorf("retained local overlay book:%s is untrusted", sha)
	}
	dir := path.Join(book.DirOverlayPackages, "local", sha)
	if err := snapshotRegularPath(s.FS, path.Join(dir, book.DirOverlays, "overlay.yaml")); err != nil {
		return nil, err
	}
	root, err := fs.Sub(s.FS, dir)
	if err != nil {
		return nil, err
	}
	actual, _, err := layerSHA(root, book.DirOverlays)
	if err != nil {
		return nil, err
	}
	if actual != sha {
		return nil, fmt.Errorf("retained local overlay book:%s content changed", sha)
	}
	raw, err := fs.ReadFile(root, path.Join(book.DirOverlays, "overlay.yaml"))
	if err != nil {
		return nil, err
	}
	var manifest layerManifest
	if err = yaml.Unmarshal(raw, &manifest); err != nil {
		return nil, err
	}
	var pins []string
	if manifest.Extends.Kind == yaml.ScalarNode {
		pins = []string{manifest.Extends.Value}
	} else if err = manifest.Extends.Decode(&pins); err != nil {
		return nil, err
	}
	if len(pins) == 0 || len(pins) > 16 {
		return nil, fmt.Errorf("retained local overlay requires 1–16 exact parent pins")
	}
	parts := make([]*Overlay, 0, len(pins))
	for _, pin := range pins {
		if !ValidPin(pin) {
			return nil, fmt.Errorf("invalid retained parent pin %q", pin)
		}
		parent, err := s.Lookup(pin)
		if err != nil {
			return nil, err
		}
		parts = append(parts, parent)
	}
	parent, err := Compose("", parts, s)
	if err != nil {
		return nil, err
	}
	return LoadBookLayer(root, book.DirOverlays, parent)
}

func (s BookSource) Available() ([]Snapshot, error) {
	entries, err := fs.ReadDir(s.FS, book.DirOverlayPackages)
	if errors.Is(err, fs.ErrNotExist) {
		return []Snapshot{}, nil
	}
	if err != nil {
		return nil, err
	}
	if len(entries) > 1024 {
		return nil, fmt.Errorf("too many overlay snapshot files")
	}
	out := []Snapshot{}
	var total int
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		snap, err := s.Read(strings.TrimSuffix(e.Name(), ".json"))
		if err != nil {
			return out, err
		}
		total += len(snap.Bundle)
		if total > 64<<20 {
			return out, fmt.Errorf("available package snapshots exceed 64 MiB budget")
		}
		// Index responses carry identity only, not bundle contents.
		snap.Bundle, snap.Signature = nil, nil
		out = append(out, snap)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Pin < out[j].Pin })
	return out, nil
}
