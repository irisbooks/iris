// Package overlay loads region overlays — directories of YAML + CEL that
// carry jurisdiction knowledge — and evaluates their rules against a book.
//
// The engine ships no jurisdiction logic in Go. What it ships is this
// loader, the bindings (the shapes CEL sees for a book, an asset, a
// journal and a line — bind.go) and a few helper functions (cel.go). What
// a region knows lives in overlay files: rules today (validation); recipes
// and derivations later.
//
// CEL is the carrier because it is sandboxed by construction: no I/O, no
// recursion, a runtime cost ceiling. The worst a bad rule does is a false
// reject, and a rule that fails to evaluate becomes a warning, never a
// crash.
//
// Layout of one overlay directory:
//
//	<id>/
//	  overlay.yaml      id, version, requires_bindings, description
//	  functions.yaml    named expressions shared by the rules (optional)
//	  rules/*.yaml      validation rules — a `rules:` list per file
//	  tests/*.yaml      golden cases, run by this package's tests
//
// A rule is a Schematron-style assertion over one target:
//
//   - id: asset.ikkatsu-useful-life      # Issue.Code
//     target: asset                      # asset | assets | journal | line
//     severity: error                    # error | warning (default error)
//     when: regime(asset) == 'ikkatsu_3yr'   # optional guard
//     let: {want: "36"}                  # optional, ordered; each sees the previous
//     assert: asset.useful_life_months == want   # false → issue
//     args: {got: asset.useful_life_months}      # Issue.Args + placeholders
//     message: {en: "... {{.got}}", ja: "..."}   # en required
//
// Variables in scope per target: `book` always; `asset` for asset;
// `assets` + `asset` (the one under test) for assets; `journal` for
// journal; `journal`, `line`, `line_index` for line.
package overlay

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"cel.dev/cel-go/cel"
	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/overlay/release"
)

// BindingsVersion is the version of the binding contract this binary
// implements (the variable shapes in bind.go plus the helper functions in
// cel.go). An overlay declares the minimum it needs via
// `requires_bindings`. Version 4 removes host-owned workflow inputs and rejects
// definitions that use them; it preserves domain facts such as tax status.
// Version 5 adds explicit scalar preparation points and the line lot fact.
// Version 6 adds declared unit scales/year, bounded local ledger snapshots,
// guarded posting proposals and versioned inventory state replay. Version 7
// lets definitions speak for themselves: a short localized name on completions,
// a localized description on inventory policies, and a localized reason on each
// posting a proposal sets. Regional valuation, receipt eligibility and filing
// interpretations remain in layers. It is defined in package release, which
// bundleddocs can import, so the bundled manual lists the versions this iris
// can run.
const BindingsVersion = release.Bindings

// wordingBindings is the first bindings version with localized names, policy
// descriptions and posting reasons. A book's own layer may use them under any
// version: only the binary at hand evaluates it.
const wordingBindings = 7

// checkWording bounds author-supplied text shown to people: English is required,
// each language is one short string.
func checkWording(what string, texts map[string]string, limit int) error {
	if len(texts) == 0 {
		return nil
	}
	if strings.TrimSpace(texts["en"]) == "" {
		return fmt.Errorf("%s needs English text", what)
	}
	if len(texts) > 8 {
		return fmt.Errorf("%s has more than 8 languages", what)
	}
	for language, text := range texts {
		if language == "" || utf8.RuneCountInString(text) > limit || strings.ContainsAny(text, "\n\r") {
			return fmt.Errorf("%s in %q must be one line of at most %d characters", what, language, limit)
		}
	}
	return nil
}

// Overlay is one loaded, compiled overlay.
type Overlay struct {
	ID                string
	Version           string
	Description       string
	RequiresBindings  int
	Region            string
	RequiresOverlays  map[string][]string
	Fields            []Field
	SnapshotSHA       string
	Guides            []Guide
	Tasks             []Task
	Points            []*PreparationPoint
	InventoryPolicies []*InventoryPolicy
	Fixes             []Fix
	components        []*Overlay
	Rules             []*Rule
	Recipes           []*Recipe
	Derivations       []*Derivation
	Completions       []*Completion
	// BookSHA is set when a book layer (config/overlays/) is merged in:
	// the content hash its provenance is labelled with (`book:<sha>`).
	BookSHA string
	// BookName is the book layer's own short name, by language, when it gives one.
	BookName map[string]string

	// env is the environment after the overlay's functions, which a book
	// layer extends.
	env           *cel.Env
	functionExprs map[string][]functionSpec
	// fsys + dir are where the published overlay was loaded from, so its
	// own golden suites can run (Tests) whether it is embedded or came
	// from a bundle.
	fsys fs.FS
	dir  string
	// source finds other published versions — for replaying a record
	// made under a version other than this one. Nil: no historical source.
	source Source
}

// Pin is the `<id>@<version>` form recorded in book.yaml.
func (o *Overlay) Pin() string { return strings.Join(o.Pins(), "+") }

type manifest struct {
	ID               string              `yaml:"id"`
	Version          string              `yaml:"version"`
	Description      string              `yaml:"description"`
	RequiresBindings int                 `yaml:"requires_bindings"`
	Region           string              `yaml:"region"`
	RequiresOverlays map[string][]string `yaml:"requires_overlays"`
	Fixes            []Fix               `yaml:"fixes"`
}

// Fix is the one declared exception to the release rule: a release adds
// behavior and never changes a result an earlier release produced, unless it
// corrects one. A Book holding results from the listed versions is told to
// review them. Cases names the earlier releases' golden cases whose expected
// results change; the overlays repository's CI accepts only those.
type Fix struct {
	Versions []string          `yaml:"versions" json:"versions"`
	Cases    []string          `yaml:"cases" json:"cases,omitempty"`
	Message  map[string]string `yaml:"message" json:"message"`
}

// Corrects reports whether this fix corrects results the given release made.
func (f Fix) Corrects(version string) bool {
	for _, v := range f.Versions {
		if v == version {
			return true
		}
	}
	return false
}

func checkFixes(m manifest) error {
	if len(m.Fixes) > 32 {
		return fmt.Errorf("at most 32 fixes")
	}
	for i, f := range m.Fixes {
		if len(f.Versions) == 0 || len(f.Versions) > 64 || len(f.Cases) > 256 {
			return fmt.Errorf("fixes[%d] needs 1-64 versions and at most 256 cases", i)
		}
		for _, v := range f.Versions {
			if !versionRe.MatchString(v) || CompareVersions(v, m.Version) >= 0 {
				return fmt.Errorf("fixes[%d]: %q is not an earlier release", i, v)
			}
		}
		for _, c := range f.Cases {
			if strings.TrimSpace(c) == "" || len(c) > 200 {
				return fmt.Errorf("fixes[%d]: case names must be 1-200 characters", i)
			}
		}
		for _, lang := range []string{"en", "ja"} {
			if text := strings.TrimSpace(f.Message[lang]); text == "" || len(text) > 1024 {
				return fmt.Errorf("fixes[%d]: message.%s must be 1-1024 characters", i, lang)
			}
		}
		if len(f.Message) != 2 {
			return fmt.Errorf("fixes[%d]: message has only en and ja", i)
		}
	}
	return nil
}

var idRe = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// Load reads and compiles the overlay rooted at dir inside fsys. Every
// expression is compiled up front, so a malformed overlay fails here, not
// at the first write it would have governed.
func Load(fsys fs.FS, dir string) (*Overlay, error) {
	raw, err := fs.ReadFile(fsys, path.Join(dir, "overlay.yaml"))
	if err != nil {
		return nil, fmt.Errorf("overlay: %w", err)
	}
	var m manifest
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("overlay %s: overlay.yaml: %w", dir, err)
	}
	if !idRe.MatchString(m.ID) {
		return nil, fmt.Errorf("overlay %s: id %q must be lowercase [a-z0-9-]", dir, m.ID)
	}
	if m.ID == "book" {
		return nil, fmt.Errorf("overlay id book is reserved for book-local settings")
	}
	if !versionRe.MatchString(m.Version) {
		return nil, fmt.Errorf("overlay %s: version must be a non-empty, path-safe identifier", m.ID)
	}
	if m.RequiresBindings > BindingsVersion {
		return nil, fmt.Errorf("overlay %s: %w: requires bindings v%d, this iris implements v%d", m.ID, ErrNeedsNewerEngine, m.RequiresBindings, BindingsVersion)
	}
	if err := checkFixes(m); err != nil {
		return nil, fmt.Errorf("overlay %s: overlay.yaml: %w", m.ID, err)
	}
	o := &Overlay{ID: m.ID, Version: m.Version, Description: strings.TrimSpace(m.Description), RequiresBindings: m.RequiresBindings, Region: m.Region, RequiresOverlays: m.RequiresOverlays, Fixes: m.Fixes, fsys: fsys, dir: dir, functionExprs: map[string][]functionSpec{}}

	env, err := baseEnv()
	if err != nil {
		return nil, fmt.Errorf("overlay %s: %w", m.ID, err)
	}
	if raw, err := fs.ReadFile(fsys, path.Join(dir, "functions.yaml")); err == nil {
		var f struct {
			Functions []functionSpec `yaml:"functions"`
		}
		if err := yaml.Unmarshal(raw, &f); err != nil {
			return nil, fmt.Errorf("overlay %s: functions.yaml: %w", m.ID, err)
		}
		if env, err = declareFunctions(env, f.Functions); err != nil {
			return nil, fmt.Errorf("overlay %s: functions.yaml: %w", m.ID, err)
		}
		for _, fn := range f.Functions {
			o.functionExprs[fn.Name] = append(o.functionExprs[fn.Name], fn)
		}
	}
	o.env = env
	if err := loadMetadata(fsys, dir, o); err != nil {
		return nil, err
	}
	if err := loadPoints(fsys, dir, o); err != nil {
		return nil, fmt.Errorf("overlay %s: %w", o.ID, err)
	}
	if err := loadInventoryPolicies(fsys, dir, o); err != nil {
		return nil, fmt.Errorf("overlay %s: %w", o.ID, err)
	}
	if err := loadItems(fsys, dir, env, o, "published"); err != nil {
		return nil, err
	}
	if err := loadTasks(fsys, dir, o); err != nil {
		return nil, err
	}
	return o, nil
}

// loadItems compiles a layer's recipes, rules and derivations against
// env and merges them into o under the given layer label. An id that
// matches an item already present replaces it (that is how a book layer
// overrides a published item).
func loadItems(fsys fs.FS, dir string, env *cel.Env, o *Overlay, layer string) error {
	check := bookExprChecker(layer)
	if err := loadRecipes(fsys, dir, env, o, layer, check); err != nil {
		return err
	}
	envs := map[Target]envHandle{}
	for _, t := range []Target{TargetAsset, TargetAssets, TargetJournal, TargetLine} {
		te, err := targetEnv(env, t)
		if err != nil {
			return fmt.Errorf("overlay %s: %w", o.ID, err)
		}
		envs[t] = te
	}

	files, err := fs.Glob(fsys, path.Join(dir, "rules", "*.yaml"))
	if err != nil {
		return fmt.Errorf("overlay %s: %w", o.ID, err)
	}
	sort.Strings(files)
	for _, file := range files {
		raw, err := fs.ReadFile(fsys, file)
		if err != nil {
			return fmt.Errorf("overlay %s: %w", o.ID, err)
		}
		var f struct {
			Rules []ruleSpec `yaml:"rules"`
		}
		if err := yaml.Unmarshal(raw, &f); err != nil {
			return fmt.Errorf("overlay %s: %s: %w", o.ID, path.Base(file), err)
		}
		seen := map[string]bool{}
		for _, spec := range f.Rules {
			te, ok := envs[spec.Target]
			if !ok {
				return fmt.Errorf("overlay %s: %s: rule %q: unknown target %q (asset | assets | journal | line)", o.ID, path.Base(file), spec.ID, spec.Target)
			}
			for _, e := range []string{spec.When, spec.Assert} {
				if err := check(e); err != nil {
					return fmt.Errorf("overlay %s: %s: rule %q: %w", o.ID, path.Base(file), spec.ID, err)
				}
			}
			r, err := compileRule(te, spec, o.functionExprs)
			if err != nil {
				return fmt.Errorf("overlay %s: %s: rule %q: %w", o.ID, path.Base(file), spec.ID, err)
			}
			if seen[r.ID] {
				return fmt.Errorf("overlay %s: %s: duplicate rule id %q", o.ID, path.Base(file), r.ID)
			}
			for _, old := range o.Rules {
				if old.ID == r.ID && old.Layer == layer {
					return fmt.Errorf("duplicate rule id %s", r.ID)
				}
			}
			seen[r.ID] = true
			r.Layer, r.Owner = layer, o.ID
			if layer == "book" {
				r.Owner = "book"
			}
			for _, old := range o.Rules {
				if old.ID == r.ID {
					r.Owner = old.Owner
				}
			}
			o.Rules = o.replaceRule(r)
		}
	}

	dfiles, err := fs.Glob(fsys, path.Join(dir, "derive", "*.yaml"))
	if err != nil {
		return fmt.Errorf("overlay %s: %w", o.ID, err)
	}
	sort.Strings(dfiles)
	if err := loadDerivations(readFS{fsys}, dfiles, envs, o, layer); err != nil {
		return err
	}
	return loadCompletions(fsys, dir, env, o, layer)
}

type readFS struct{ fs.FS }

func (r readFS) ReadFile(name string) ([]byte, error) { return fs.ReadFile(r.FS, name) }

func (o *Overlay) replaceRule(r *Rule) []*Rule {
	for i, x := range o.Rules {
		if x.ID == r.ID {
			// Same id within one layer is a duplicate (caught by the
			// caller); across layers it is an override.
			if x.Layer == r.Layer {
				return o.Rules
			}
			out := append([]*Rule(nil), o.Rules...)
			out[i] = r
			return out
		}
	}
	return append(o.Rules, r)
}

func (o *Overlay) replaceRecipe(r *Recipe) []*Recipe {
	for i, x := range o.Recipes {
		if x.ID == r.ID {
			out := append([]*Recipe(nil), o.Recipes...)
			out[i] = r
			return out
		}
	}
	return append(o.Recipes, r)
}

// loadRecipes compiles recipes/*.yaml — one recipe per file — against
// the layer's function environment.
func loadRecipes(fsys fs.FS, dir string, env *cel.Env, o *Overlay, layer string, check func(string) error) error {
	files, err := fs.Glob(fsys, path.Join(dir, "recipes", "*.yaml"))
	if err != nil {
		return fmt.Errorf("overlay %s: %w", o.ID, err)
	}
	sort.Strings(files)
	seen := map[string]bool{}
	for _, file := range files {
		raw, err := fs.ReadFile(fsys, file)
		if err != nil {
			return fmt.Errorf("overlay %s: %w", o.ID, err)
		}
		var spec recipeSpec
		if err := yaml.Unmarshal(raw, &spec); err != nil {
			return fmt.Errorf("overlay %s: %s: %w", o.ID, path.Base(file), err)
		}
		exprs := []string{spec.Result}
		for _, st := range spec.Steps {
			exprs = append(exprs, st.While)
			for i := 1; i < len(st.With.Content); i += 2 {
				exprs = append(exprs, st.With.Content[i].Value)
			}
		}
		for _, e := range exprs {
			if err := check(e); err != nil {
				return fmt.Errorf("overlay %s: %s: %w", o.ID, path.Base(file), err)
			}
		}
		prefix := o.ID
		if layer == "book" {
			// A book's own recipe is book.<id> whichever packages are
			// selected; to replace a package's recipe it names that recipe
			// in full (<package>.<name>).
			prefix = "book"
			if pkg, name, qualified := strings.Cut(spec.ID, "."); qualified {
				if old := o.Recipe(spec.ID); old == nil || old.Layer == "book" {
					return fmt.Errorf("overlay %s: %s: recipe %q: no selected package has this recipe to replace (a new recipe's id has no package name)", o.ID, path.Base(file), spec.ID)
				}
				prefix, spec.ID = pkg, name
			}
		}
		r, err := compileRecipe(env, prefix, spec, o.functionExprs)
		if err != nil {
			return fmt.Errorf("overlay %s: %s: %w", o.ID, path.Base(file), err)
		}
		if seen[r.ID] {
			return fmt.Errorf("overlay %s: %s: duplicate recipe id %q", o.ID, path.Base(file), spec.ID)
		}
		for _, old := range o.Recipes {
			if old.ID == r.ID && old.Layer == layer {
				return fmt.Errorf("duplicate recipe id %s", r.ID)
			}
		}
		seen[r.ID] = true
		r.Layer, r.Owner = layer, o.ID
		if layer == "book" {
			r.Owner = "book"
		}
		for _, old := range o.Recipes {
			if old.ID == r.ID {
				r.Owner = old.Owner
			}
		}
		o.Recipes = o.replaceRecipe(r)
	}
	return nil
}

// ParsePin splits `<id>@<version>`; a bare `<id>` has an empty version.
func ParsePin(pin string) (id, version string) {
	id, version, _ = strings.Cut(strings.TrimSpace(pin), "@")
	return id, version
}

// Resolve has no source: omitted selections are off, and selected packages
// produce explicit missing-copy diagnostics. Use ResolveFrom with a BookSource
// for ordinary runtime resolution.
func Resolve(cfg book.Config) (*Overlay, []book.Issue) { return ResolveFrom(cfg, nil) }

// ResolveFrom selects only exact Book-contained definitions. Region, binary
// releases and machine caches never supply implicit execution or replay inputs.
func ResolveFrom(cfg book.Config, src Source) (*Overlay, []book.Issue) {
	o, issues, _ := resolve(cfg, src)
	return o, issues
}

// ResolveChecked also returns resolution failures to local activation previews.
// Cloud storage never calls the resolver or validates Overlay compatibility.
func ResolveChecked(cfg book.Config, src Source) (*Overlay, []book.Issue, error) {
	return resolve(cfg, src)
}

func resolve(cfg book.Config, src Source) (*Overlay, []book.Issue, error) {
	if cfg.Overlays == nil && cfg.Overlay != "" {
		cfg.Overlays = []string{cfg.Overlay}
		cfg.Overlay = ""
	}
	o, err := resolveSet(cfg, src)
	if newer := needsNewerIris(cfg.Overlays, err); len(newer) > 0 {
		return nil, []book.Issue{book.NewIssue("error", book.FileBook, bookmsg.OverlayNeedsNewerIris, map[string]any{"pins": strings.Join(newer, ", ")})}, err
	}
	if err != nil {
		return nil, []book.Issue{configIssue(fmt.Errorf("%w; install exact package copies with iris overlay install", err))}, err
	}
	return o, nil, nil
}
