package overlay

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"sort"
	"strings"

	"cel.dev/cel-go/cel"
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
// only: file count and size, expression length, comprehension nesting.
// A book-layer rule that errors at runtime is skipped with a warning,
// never a rejected write; it cannot target config/* writes at all,
// because rules have no such target — so a corrected overlay always
// lands.

const (
	maxBookLayerFiles     = 64
	maxBookLayerFileBytes = 64 * 1024
	maxBookLayerExprLen   = 2000
	maxBookLayerNesting   = 3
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
// its `extends` records. It fails on any malformed file or a cap
// violation — never partially.
func LoadBookLayer(fsys fs.FS, dir string, parent *Overlay) (*Overlay, error) {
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
	sha, _, err := layerSHA(fsys, dir)
	if err != nil {
		return nil, err
	}
	if err := checkWording("book layer name", m.Name, 60); err != nil {
		return nil, fmt.Errorf("book layer: overlay.yaml: %w", err)
	}

	o := &Overlay{
		ID: parent.ID, Version: parent.Version, Description: parent.Description,
		RequiresBindings: parent.RequiresBindings, BookSHA: sha, BookName: m.Name,
		SnapshotSHA: parent.SnapshotSHA,
		source:      parent.source,
		components:  parent.components, Region: parent.Region, RequiresOverlays: parent.RequiresOverlays, Fixes: parent.Fixes,
		Fields: append([]Field(nil), parent.Fields...), Guides: append([]Guide(nil), parent.Guides...),
		Tasks:             append([]Task(nil), parent.Tasks...),
		Points:            append([]*PreparationPoint(nil), parent.Points...),
		InventoryPolicies: append([]*InventoryPolicy(nil), parent.InventoryPolicies...),
		functionExprs:     map[string][]functionSpec{},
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
		if err := yaml.Unmarshal(raw, &f); err != nil {
			return nil, fmt.Errorf("book layer: functions.yaml: %w", err)
		}
		for _, fn := range f.Functions {
			if err := checkBookExpr(fn.Expr); err != nil {
				return nil, fmt.Errorf("book layer: functions.yaml: function %q: %w", fn.Name, err)
			}
		}
		if env, err = declareFunctions(env, f.Functions); err != nil {
			return nil, fmt.Errorf("book layer: functions.yaml: %w", err)
		}
		for _, fn := range f.Functions {
			o.functionExprs[fn.Name] = append(o.functionExprs[fn.Name], fn)
		}
	}
	o.env = env
	if err := loadMetadata(fsys, dir, o); err != nil {
		return nil, err
	}
	if err := loadItems(fsys, dir, env, o, "book"); err != nil {
		return nil, fmt.Errorf("book layer: %w%s", err, packageFunctionHint(err, parent))
	}
	if _, err := o.PreparationPlan(); err != nil {
		return nil, err
	}
	return o, nil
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
		if !d.Type().IsRegular() {
			return fmt.Errorf("book layer: %s is not a regular file", p)
		}
		if strings.ContainsAny(p, "\r\n") {
			return fmt.Errorf("book layer: %q has a line break in its name", p)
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

// CheckBookLayerFileLimits checks the complete file set before a server admits
// an individually compiled repair to a layer broken by a pin upgrade.
func CheckBookLayerFileLimits(fsys fs.FS, dir string) error {
	_, _, err := layerSHA(fsys, dir)
	return err
}

// checkBookExpr applies the static caps to one book-layer expression:
// length and comprehension nesting (each macro is a loop; three nested
// over assets × journals × lines is the O(n³) ceiling the runtime cost
// limit then bounds).
func checkBookExpr(expr string) error {
	if len(expr) > maxBookLayerExprLen {
		return fmt.Errorf("expression is %d characters, at most %d", len(expr), maxBookLayerExprLen)
	}
	n := 0
	for _, macro := range []string{".filter(", ".map(", ".exists(", ".all(", ".exists_one(", ".transformList(", ".transformMap("} {
		n += strings.Count(expr, macro)
	}
	if n > maxBookLayerNesting {
		return fmt.Errorf("expression uses %d comprehensions, at most %d", n, maxBookLayerNesting)
	}
	return nil
}

// bookExprChecker returns the check applied to every expression of a
// layer: the caps for the book layer, nothing for the published one.
func bookExprChecker(layer string) func(string) error {
	if layer == "book" {
		return checkBookExpr
	}
	return func(string) error { return nil }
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

// envForTarget is the compiled environment rules of target t compile in.
func (o *Overlay) envForTarget(env *cel.Env, t Target) (envHandle, error) {
	return targetEnv(env, t)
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
