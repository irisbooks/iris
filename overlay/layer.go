package overlay

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// The book layer.
//
// A book may carry its own overlay under config/overlays/ — synced,
// sealed, git-tracked, and possibly written by the user's LLM. It runs on
// the packages the book pins, which its `extends` records (onParents), and
// carries only additions and overrides: its rules, recipes and derivations are
// evaluated alongside the published ones. A rule or derivation whose id
// matches a published one replaces it; a recipe replaces a package's only
// by naming it in full (`jp-tax-filing.shouhizei-general`), and the book's
// own recipe `id: x` is `book.x`. Its expressions call its own functions
// by name, and every selected package's functions by the package's
// namespace (FunctionNamespace): `jp_rsu.regime(asset)`. Which other
// packages are selected, or which of them the composition is based on,
// never changes what a name means.
//
// Provenance distinguishes the layers: a book recipe records
// `overlay: book:<sha>`, where the sha covers every file under
// config/overlays/, so a 税理士 can see a schedule came from a
// user-modified recipe. The published pin is never relabelled.
//
// Safety for LLM-authored files rests on the language (no I/O, no
// recursion, a cost ceiling) plus these caps, applied to the book layer
// only: file count and size, and the length and
// comprehensions of every expression (exprCompiler).
// A book-layer rule that errors at runtime is skipped with a warning,
// never a rejected write; it cannot target config/* writes at all,
// because rules have no such target — so a corrected overlay always
// lands.

const (
	maxBookLayerFiles          = 64
	maxBookLayerFileBytes      = 64 * 1024
	maxBookLayerExprLen        = 2000
	maxBookLayerComprehensions = 3
)

type layerManifest struct {
	ID          string            `yaml:"id"`
	Extends     yaml.Node         `yaml:"extends"`
	Name        map[string]string `yaml:"name"`
	Description string            `yaml:"description"`
}

// LoadBookLayer compiles the book layer at dir (config/overlays) inside
// fsys on top of parent, the packages the book selects, returning the
// merged overlay. Its identity covers those packages (onParents), whatever
// its `extends` records. It fails on any malformed file, a key iris doesn't
// know in what it compiles, or a cap violation — never partially.
func LoadBookLayer(fsys fs.FS, dir string, parent *Overlay) (*Overlay, error) {
	return loadBookLayer(fsys, dir, parent, true)
}

// loadBookLayer is LoadBookLayer; without knownKeys an unknown key is ignored,
// as it is in a published package. A retained layer is read that way: records
// name it by its bytes, which nobody can correct any more.
func loadBookLayer(fsys fs.FS, dir string, parent *Overlay, knownKeys bool) (*Overlay, error) {
	if parent == nil {
		return nil, fmt.Errorf("book layer: the book has no published overlay to extend")
	}
	fsys, err := onParents(fsys, dir, ParentPins(parent))
	if err != nil {
		return nil, err
	}
	raw, err := fs.ReadFile(fsys, path.Join(dir, "overlay.yaml"))
	if err != nil {
		return nil, fmt.Errorf("book layer: %w", err)
	}
	var m layerManifest
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("book layer: overlay.yaml: %w", err)
	}
	sha, files, err := layerSHA(fsys, dir)
	if err != nil {
		return nil, err
	}
	if err := checkWording("book layer name", m.Name, 60); err != nil {
		return nil, fmt.Errorf("book layer: overlay.yaml: %w", err)
	}

	o := &Overlay{
		ID: parent.ID, Version: parent.Version, Description: parent.Description,
		RequiresBindings: parent.RequiresBindings, BookSHA: sha, BookFiles: files, BookName: m.Name,
		SnapshotSHA: parent.SnapshotSHA,
		source:      parent.source,
		components:  parent.components, Region: parent.Region, RequiresOverlays: parent.RequiresOverlays, Fixes: parent.Fixes,
		Fields: append([]Field(nil), parent.Fields...), Guides: append([]Guide(nil), parent.Guides...),
		Tasks:             append([]Task(nil), parent.Tasks...),
		Points:            append([]*PreparationPoint(nil), parent.Points...),
		InventoryPolicies: append([]*InventoryPolicy(nil), parent.InventoryPolicies...),
		functionExprs:     map[string][]functionSpec{},
		knownKeys:         knownKeys,
		Rules:             append([]*Rule(nil), parent.Rules...),
		Recipes:           append([]*Recipe(nil), parent.Recipes...),
		Derivations:       append([]*Derivation(nil), parent.Derivations...),
		Completions:       append([]*Completion(nil), parent.Completions...),
	}
	if _, err := fs.Stat(fsys, path.Join(dir, "points.yaml")); err == nil {
		return nil, fmt.Errorf("book-local layers may implement/override published points, but cannot export points.yaml")
	}
	env, err := baseEnv()
	if err != nil {
		return nil, fmt.Errorf("book layer: %w", err)
	}
	for _, member := range parent.Members() {
		namespace := FunctionNamespace(member.ID)
		names := slices.Sorted(maps.Keys(member.functionExprs))
		var specs []functionSpec
		for _, name := range names {
			specs = append(specs, member.functionExprs[name]...)
			o.functionExprs[namespace+"."+name] = member.functionExprs[name]
		}
		if env, err = declareSignatures(env, namespace, specs); err != nil {
			return nil, fmt.Errorf("book layer: %s's functions: %w", member.ID, err)
		}
	}
	if raw, err := fs.ReadFile(fsys, path.Join(dir, "functions.yaml")); err == nil {
		var f struct {
			Functions []functionSpec `yaml:"functions"`
		}
		if err := o.decode(raw, &f); err != nil {
			return nil, fmt.Errorf("book layer: %w", o.fileError(path.Join(dir, "functions.yaml"), err))
		}
		if env, err = declareFunctions(env, f.Functions, o.compiler("book")); err != nil {
			return nil, fmt.Errorf("book layer: functions.yaml: %w", err)
		}
		for _, fn := range f.Functions {
			o.functionExprs[fn.Name] = append(o.functionExprs[fn.Name], fn)
		}
	}
	o.env = env
	if err := loadMetadata(fsys, dir, o); err != nil {
		return nil, fmt.Errorf("book layer: %w", err)
	}
	if err := loadItems(fsys, dir, env, o, "book"); err != nil {
		return nil, fmt.Errorf("book layer: %w%s", err, packageFunctionHint(err, parent))
	}
	if _, err := o.PreparationPlan(); err != nil {
		return nil, err
	}
	return o, nil
}

// decode reads one of the layer's YAML files into v. With knownKeys, a key v
// has no field for is an error: a misspelled `when:` or `severity:` would
// otherwise leave a rule that never applies, or applies differently.
func (o *Overlay) decode(raw []byte, v any) error {
	if !o.knownKeys {
		return yaml.Unmarshal(raw, v)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if err := decoder.Decode(v); err != nil && err != io.EOF { // EOF: an empty file
		return explainUnknownKeys(raw, err)
	}
	return nil
}

// fileError is err with the file it is about: a book's own file by its path in
// the book, a package's by the package and the file's name.
func (o *Overlay) fileError(file string, err error) error {
	if o.BookSHA != "" {
		return fmt.Errorf("%s: %w", file, err)
	}
	return fmt.Errorf("overlay %s: %s: %w", o.ID, path.Base(file), err)
}

var unknownKeyError = regexp.MustCompile(`(?s)^line (\d+): field (.*?) not found in type .*$`)

// explainUnknownKeys rewords the YAML decoder's unknown-key errors, which name
// Go types, for the person who wrote the file. Any other error is unchanged.
func explainUnknownKeys(raw []byte, err error) error {
	var typeErr *yaml.TypeError
	if !errors.As(err, &typeErr) {
		return err
	}
	var doc yaml.Node
	if yaml.Unmarshal(raw, &doc) != nil {
		return err
	}
	lines, found, cut := make([]string, len(typeErr.Errors)), false, false
	for i, text := range typeErr.Errors {
		lines[i] = text
		if m := unknownKeyError.FindStringSubmatch(text); m != nil {
			lines[i] = fmt.Sprintf("line %s: unknown key %q", m[1], m[2])
			found = true
			cut = cut || cutAtComma(&doc, m[1], m[2])
		}
	}
	if !found {
		return err
	}
	message := strings.Join(lines, "; ")
	if cut {
		message += " (text with a comma inside {…} needs quotes, or YAML ends it at the comma)"
	}
	return errors.New(message)
}

// cutAtComma reports whether key, on line, stands without a value inside {…}:
// what is left of unquoted text after its comma.
func cutAtComma(n *yaml.Node, line, key string) bool {
	if n.Kind == yaml.MappingNode && n.Style&yaml.FlowStyle != 0 {
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if k.Value == key && strconv.Itoa(k.Line) == line && v.Tag == "!!null" && v.Value == "" {
				return true
			}
		}
	}
	return slices.ContainsFunc(n.Content, func(c *yaml.Node) bool { return cutAtComma(c, line, key) })
}

// layerSHA hashes every regular file under dir and returns the hex
// SHA-256 plus the file list. The digest is the trust and provenance
// identity of a book layer, so it is the full 256 bits and an injective
// encoding: one "<sha256 of content>  <path>" line per file, as
// packageFingerprint does, with newlines refused in paths. A shorter digest
// or raw path/content framing let a collaborator make two layers share an
// identity. The cap on file size is enforced here so an oversized file
// fails before it is read into a parser.
func layerSHA(fsys fs.FS, dir string) (string, []string, error) {
	var files []string
	err := fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != dir && strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if strings.ContainsAny(p, "\r\n") {
			return fmt.Errorf("book layer: %q has a line break in its name", p)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("book layer: %s is not a regular file", p)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > maxBookLayerFileBytes {
			return fmt.Errorf("book layer: %s exceeds file size limit", p)
		}
		files = append(files, p)
		return nil
	})
	if err != nil {
		return "", nil, fmt.Errorf("book layer: %w", err)
	}
	if len(files) > maxBookLayerFiles {
		return "", nil, fmt.Errorf("book layer: %d files, at most %d", len(files), maxBookLayerFiles)
	}
	sort.Strings(files)
	h := sha256.New()
	for _, f := range files {
		b, err := readBounded(fsys, f, maxBookLayerFileBytes)
		if err != nil {
			return "", nil, fmt.Errorf("book layer: %w", err)
		}
		if len(b) > maxBookLayerFileBytes {
			return "", nil, fmt.Errorf("book layer: %s is %d bytes, at most %d", f, len(b), maxBookLayerFileBytes)
		}
		fmt.Fprintf(h, "%x  %s\n", sha256.Sum256(b), strings.TrimPrefix(f, dir+"/"))
	}
	return hex.EncodeToString(h.Sum(nil)), files, nil
}

// SourceFor is the provenance label a recipe of this overlay records:
// the published pin, or `book:<sha>` for a book-layer recipe.
func (o *Overlay) SourceFor(r *Recipe) string {
	if r != nil && r.Layer == "book" {
		return "book:" + o.BookSHA
	}
	if r != nil && r.Owner != "" {
		for _, part := range o.Members() {
			if part.ID == r.Owner {
				return part.ID + "@" + part.Version
			}
		}
	}
	return o.ID + "@" + o.Version
}

// packageFunctionHint points a book layer whose expression calls a
// package's function without the package's namespace, as book layers did
// before namespaces, to the name that works.
func packageFunctionHint(err error, parent *Overlay) string {
	var hints []string
	for _, member := range parent.Members() {
		for _, name := range slices.Sorted(maps.Keys(member.functionExprs)) {
			if strings.Contains(err.Error(), "undeclared reference to '"+name+"'") {
				hints = append(hints, name+" is "+member.ID+"'s: call it "+FunctionNamespace(member.ID)+"."+name)
			}
		}
	}
	if len(hints) == 0 {
		return ""
	}
	return " (" + strings.Join(hints, "; ") + ")"
}

// ParentPins are the pins of the packages parent composes, sorted: the
// parents a book layer on parent runs on.
func ParentPins(parent *Overlay) []string {
	if parent == nil {
		return nil
	}
	var pins []string
	for _, member := range parent.Members() {
		pins = append(pins, member.Pin())
	}
	return sortedPins(pins)
}
