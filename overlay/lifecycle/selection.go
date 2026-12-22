package lifecycle

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
	"github.com/irisbooks/iris/overlay"
)

// A preview's limits: the inputs it freezes, and the recorded results it
// inventories.
const (
	maxInputFiles      = 10000
	maxInputBytes      = 128 << 20
	maxRecordedResults = 2048
	maxSelectedPins    = 16
	maxIdentityLength  = 160
)

// manifest is the book's own layer's manifest.
const manifest = book.DirOverlays + "/overlay.yaml"

// trustRecordKey stands for the book's trust record among a selection's
// inputs, so a trust change between preview and apply changes the revision.
// It is part of every revision: changing it changes them all.
const trustRecordKey = "user-config:trusted-overlays"

// Diagnostic is one finding of a preview. An error makes the change
// incompatible.
type Diagnostic struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

// Definition is one definition a package or the book's layer contributes, and
// where it comes from.
type Definition struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Target string `json:"target"`
	Source string `json:"source"`
	Hash   string `json:"hash"`
}

// Change is a definition the change adds, removes or replaces.
type Change struct {
	Kind   string      `json:"kind"`
	ID     string      `json:"id"`
	Before *Definition `json:"before,omitempty"`
	After  *Definition `json:"after,omitempty"`
}

// Dependency is one package a selected package requires, and whether the
// selection satisfies it.
type Dependency struct {
	Package   string   `json:"package"`
	Requires  string   `json:"requires"`
	Versions  []string `json:"versions"`
	Selected  string   `json:"selected,omitempty"`
	Satisfied bool     `json:"satisfied"`
}

// RecordedSource is a package or layer version a record names, and whether
// the book still keeps it.
type RecordedSource struct {
	Identity string           `json:"identity"`
	State    string           `json:"state"` // retained | will-retain | unavailable
	Trusted  *bool            `json:"trusted,omitempty"`
	Parents  []RecordedSource `json:"parents,omitempty"`
}

// Retained is a recorded result whose source the change deactivates.
type Retained struct {
	Path    string           `json:"path"`
	View    string           `json:"sourceView,omitempty"`
	Line    int              `json:"line"`
	Field   string           `json:"field"`
	Sources []RecordedSource `json:"sources"`
}

// GoldenTest sums up a package's own fixture tests.
type GoldenTest struct {
	Pin    string `json:"pin"`
	Cases  int    `json:"cases"`
	Passed int    `json:"passed"`
}

// Preview is what a selection or upgrade changes, with the revision that
// applying it must name.
type Preview struct {
	Operation          string       `json:"operation"`
	GoldenTests        []GoldenTest `json:"goldenTests,omitempty"`
	Copies             []string     `json:"copies,omitempty"`
	LocalSourceAfter   string       `json:"localSourceAfter,omitempty"`
	LocalTrustedAfter  bool         `json:"localTrustedAfter"`
	SchemaVersion      int          `json:"schemaVersion"`
	Book               string       `json:"book"`
	FiscalYear         int          `json:"fiscalYear"`
	Bindings           int          `json:"bindings"`
	Before             []string     `json:"before"`
	After              []string     `json:"after"`
	Changes            []Change     `json:"changes"`
	Dependencies       []Dependency `json:"dependencies"`
	RetainedResults    int          `json:"retainedResults"`
	AffectedResults    []Retained   `json:"affectedResults"`
	LocalSource        string       `json:"localSource,omitempty"`
	LocalTrusted       bool         `json:"localTrusted"`
	LocalEnabledBefore bool         `json:"localEnabledBefore"`
	LocalEnabledAfter  bool         `json:"localEnabledAfter"`
	Diagnostics        []Diagnostic `json:"diagnostics"`
	CoreChecksRemain   bool         `json:"coreChecksRemain"`
	LedgerEvaluated    bool         `json:"ledgerEvaluated"`
	ReplayEvaluated    bool         `json:"replayEvaluated"`
	Changed            bool         `json:"changed"`
	Compatible         bool         `json:"compatible"`
	CanApply           bool         `json:"canApply"`
	Revision           string       `json:"revision"`
	ConfigHash         string       `json:"configHash"`
	Applied            bool         `json:"applied"`
}

// recordReference is one recorded result and the sources it names.
type recordReference struct {
	Path, View, Field string
	Line              int
	Sources           []string
}

// state is a selection's inputs, read once: the book's config and package
// store, the provenance its records name, and this computer's trust.
// Definitions compile from these frozen bytes, never a second disk read.
type state struct {
	book       Book
	cfg        book.Config
	raw        []byte
	files      map[string]string
	tree       fstest.MapFS
	references []recordReference
	trust      string
	totalBytes int64
}

// capture reads a selection's inputs: config and accounting sources only,
// with no network and no cache.
func capture(b Book) (*state, error) {
	dir, err := os.OpenRoot(b.Root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	s := &state{book: b, files: map[string]string{}, tree: fstest.MapFS{}}
	var total, dependencyBytes int64
	dependencyFiles := 0
	read := func(rel string, limit int64, dependency, definition bool) error {
		// Reject links in every component, including config/ and .iris/.
		parts := strings.Split(filepath.ToSlash(rel), "/")
		for i := range parts {
			info, err := dir.Lstat(strings.Join(parts[:i+1], "/"))
			if err != nil {
				return err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("selection input %s is a symbolic link", rel)
			}
		}
		f, err := dir.Open(rel)
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > limit {
			return fmt.Errorf("selection input %s exceeds regular-file/size limits", rel)
		}
		raw, err := io.ReadAll(io.LimitReader(f, limit+1))
		if err != nil {
			return err
		}
		total += int64(len(raw))
		if int64(len(raw)) > limit || total > maxInputBytes || len(s.files) >= maxInputFiles {
			return fmt.Errorf("selection preview exceeds 10,000 files/128 MiB; no complete preview is available")
		}
		if dependency {
			dependencyFiles++
			dependencyBytes += int64(len(raw))
			if dependencyFiles > book.MaxPackageStoreFiles || dependencyBytes > book.MaxPackageStoreBytes {
				return fmt.Errorf("selection dependencies exceed 1,024 files/64 MiB")
			}
		}
		s.files[rel] = book.ContentSha(rel, raw)
		if definition {
			s.tree[rel] = &fstest.MapFile{Data: raw, Mode: 0o644}
		} else {
			refs, err := recordReferences(rel, raw)
			if err != nil {
				return err
			}
			s.references = append(s.references, refs...)
			if len(s.references) > maxRecordedResults {
				return fmt.Errorf("selection preview exceeds 2,048 retained results")
			}
		}
		return nil
	}
	for _, rel := range []string{book.FileBook, book.FileChart, book.FileRules, book.FileBalanceAssertions} {
		if _, err := dir.Stat(rel); os.IsNotExist(err) && rel != book.FileBook {
			continue
		}
		if err := read(rel, book.MaxConfigBytes, false, true); err != nil {
			return nil, err
		}
	}
	for _, rel := range []string{book.DirOverlays, book.DirOverlayPackages, book.DirJournals, book.DirAssets, book.DirFilings} {
		dependency := rel == book.DirOverlays || rel == book.DirOverlayPackages
		err := filepath.WalkDir(filepath.Join(b.Root, rel), func(path string, entry fs.DirEntry, err error) error {
			if os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("selection input %s is a symbolic link", path)
			}
			if entry.IsDir() {
				return nil
			}
			if !dependency && !strings.HasSuffix(path, ".md") {
				return nil
			}
			file, err := filepath.Rel(b.Root, path)
			if err != nil {
				return err
			}
			limit := int64(book.MaxJournalBytes)
			if dependency {
				limit = book.MaxPackageStoreFileBytes
			} else if rel != book.DirJournals {
				limit = book.MaxConfigBytes
			}
			return read(filepath.ToSlash(file), limit, dependency, dependency)
		})
		if err != nil {
			return nil, err
		}
	}
	// Trust lives in the user's config, never in the Book; it is still part of
	// the reviewed inputs so a trust change between preview and apply is seen.
	if s.trust = b.trusted(); s.trust != "" {
		s.files[trustRecordKey] = book.HashBytes([]byte(s.trust))
	}
	s.raw = s.tree[book.FileBook].Data
	s.totalBytes = total
	s.cfg, err = book.ParseConfigBytes(s.raw)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// unchanged reads the inputs again and says whether they are still s's.
func (s *state) unchanged() bool {
	check, err := capture(s.book)
	return err == nil && reflect.DeepEqual(s.files, check.files)
}

func (s *state) trusted(sha string) bool {
	for _, line := range strings.Split(s.trust, "\n") {
		if strings.TrimSpace(line) == sha {
			return true
		}
	}
	return false
}

func (s *state) source() overlay.BookSource {
	return overlay.BookSource{FS: s.tree, PublicKey: s.book.PublicKey, TrustedLocal: s.trusted}
}

// sortedSelection is the book's selection, sorted, in a slice of its own.
func sortedSelection(cfg book.Config) []string {
	pins := append([]string{}, cfg.SelectedPins()...)
	sort.Strings(pins)
	return pins
}

func definitions(o *overlay.Overlay) map[string]Definition {
	out := map[string]Definition{}
	if o == nil {
		return out
	}
	add := func(kind, id, target, owner, layer string) {
		source, hash := "", ""
		if layer == "book" {
			source, hash = "book:"+o.BookSHA, o.BookSHA
		} else {
			for _, p := range o.Members() {
				if p.ID == owner {
					source, hash = p.Pin(), p.SnapshotSHA
				}
			}
		}
		out[kind+":"+id] = Definition{kind, id, target, source, hash}
	}
	for _, r := range o.Rules {
		add("rule", r.ID, string(r.Target), r.Owner, r.Layer)
	}
	for _, r := range o.Recipes {
		add("recipe", r.ID, string(r.Output), r.Owner, r.Layer)
	}
	for _, d := range o.Derivations {
		add("derivation", d.ID, d.Field, d.Owner, d.Layer)
	}
	for _, c := range o.Completions {
		add("completion", c.ID, c.Call, c.Owner, c.Layer)
	}
	for _, f := range o.Fields {
		layer := "published"
		if f.Owner == "book" {
			layer = "book"
		}
		add("field", f.Path, string(f.Target), f.Owner, layer)
	}
	for _, p := range o.Points {
		add("point", p.ID, p.Field, p.Owner, "published")
	}
	return out
}

func (s *state) preview(requested []string, locked bool) (Preview, error) {
	return s.previewCandidate(requested, locked, s, nil)
}

// previewCandidate previews moving from s to next, which selects requested;
// proposal is next's book.yaml, or nil for s's with requested selected.
func (s *state) previewCandidate(requested []string, locked bool, next *state, proposal []byte) (Preview, error) {
	if len(requested) > maxSelectedPins {
		return Preview{}, fmt.Errorf("select at most 16 exact package pins")
	}
	for _, pin := range requested {
		if len(pin) > maxIdentityLength || !overlay.ValidPin(pin) {
			return Preview{}, fmt.Errorf("invalid exact package pin %q", pin)
		}
	}
	requested = append([]string{}, requested...)
	sort.Strings(requested)
	out := Preview{Operation: "select", SchemaVersion: 1, Book: s.cfg.BookID, FiscalYear: s.cfg.FiscalYear, Bindings: overlay.BindingsVersion,
		Before: sortedSelection(s.cfg), After: requested, Changes: []Change{}, Dependencies: []Dependency{}, AffectedResults: []Retained{}, Diagnostics: []Diagnostic{}, CoreChecksRemain: true, Compatible: true}
	diagnostic := func(severity, code string, err error) {
		out.Diagnostics = append(out.Diagnostics, Diagnostic{severity, code, err.Error()})
		if severity == "error" {
			out.Compatible = false
		}
	}
	// The layer runs on the selection's packages, so its identity after the
	// change is the one those give it: a layer trusted on other packages is
	// inactive until trusted again.
	localIdentity := func(snapshot *state, cfg book.Config) (string, bool, error) {
		if snapshot.tree[manifest] == nil {
			return "", false, nil
		}
		sha, _, err := overlay.RetainBookLayer(snapshot.tree, overlay.LayerParents(cfg))
		return "book:" + sha, snapshot.trusted(sha), err
	}
	afterCfg := next.cfg
	if next == s {
		afterCfg.Overlay, afterCfg.Overlays = "", requested
	}
	var err error
	out.LocalSource, out.LocalTrusted, err = localIdentity(s, s.cfg)
	if err != nil {
		return out, err
	}
	out.LocalSourceAfter, out.LocalTrustedAfter, err = localIdentity(next, afterCfg)
	if err != nil {
		return out, err
	}
	load := func(snapshot *state, cfg book.Config, after bool) *overlay.Overlay {
		o, _, err := overlay.ResolveChecked(cfg, snapshot.source())
		if err != nil {
			severity, code := "warning", "selection.before-invalid"
			if after {
				severity, code = "error", "selection.incompatible"
			}
			diagnostic(severity, code, err)
			return nil
		}
		local := snapshot.tree[manifest] != nil
		trusted := out.LocalTrusted
		if after {
			trusted = out.LocalTrustedAfter
		}
		if o != nil && local {
			merged, err := overlay.LoadBookLayer(snapshot.tree, book.DirOverlays, o)
			if err != nil {
				severity := "warning"
				if after {
					severity = "error"
				}
				diagnostic(severity, "selection.local-incompatible", err)
				if trusted {
					return nil
				}
			} else if trusted {
				o = merged
			}
		}
		if after && o != nil {
			var err error
			if local && !trusted {
				err = o.ValidatePublishedSettings(cfg)
			} else {
				err = o.ValidateSettings(cfg)
			}
			if err != nil {
				diagnostic("error", "selection.settings-invalid", err)
			}
		}
		return o
	}
	before := load(s, s.cfg, false)
	cfg := afterCfg
	after := load(next, cfg, true)
	out.LocalEnabledBefore = before != nil && before.BookSHA != ""
	out.LocalEnabledAfter = after != nil && after.BookSHA != ""
	// Carried openings follow the package policy, so name any the proposed
	// selection would stop continuing, and any it corrects. Warnings only: a
	// deliberate package swap is allowed and repaired from the prior year.
	for _, issue := range overlay.NewValidation(after, cfg, next.source()).ValidateOpenings() {
		out.Diagnostics = append(out.Diagnostics, Diagnostic{"warning", string(issue.MsgCode), issue.Message})
	}
	if out.LocalSourceAfter != "" && !out.LocalTrustedAfter {
		diagnostic("warning", "selection.local-untrusted", fmt.Errorf("%s remains inactive until explicitly trusted on this machine", out.LocalSourceAfter))
	}
	source := next.source()
	selected := map[string]string{}
	for _, pin := range requested {
		id, _ := overlay.ParsePin(pin)
		selected[id] = pin
	}
	for _, pin := range requested {
		p, err := source.Lookup(pin)
		if err != nil {
			continue // ResolveChecked already reports an incompatible selection.
		}
		ids := make([]string, 0, len(p.RequiresOverlays))
		for id := range p.RequiresOverlays {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			versions := append([]string{}, p.RequiresOverlays[id]...)
			sort.Slice(versions, func(i, j int) bool { return overlay.CompareVersions(versions[i], versions[j]) < 0 })
			_, version := overlay.ParsePin(selected[id])
			out.Dependencies = append(out.Dependencies, Dependency{pin, id, versions, selected[id], overlay.Supports(versions, version)})
		}
	}
	bdefs, adefs := definitions(before), definitions(after)
	keys := map[string]bool{}
	for key := range bdefs {
		keys[key] = true
	}
	for key := range adefs {
		keys[key] = true
	}
	ordered := make([]string, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)
	for _, key := range ordered {
		b, bok := bdefs[key]
		a, aok := adefs[key]
		if bok && aok && reflect.DeepEqual(b, a) {
			continue
		}
		change := Change{Kind: strings.SplitN(key, ":", 2)[0], ID: strings.SplitN(key, ":", 2)[1]}
		if bok {
			change.Before = &b
		}
		if aok {
			change.After = &a
		}
		out.Changes = append(out.Changes, change)
	}
	if err := s.affectedResults(&out); err != nil {
		return out, err
	}
	out.Changed = !reflect.DeepEqual(out.Before, out.After) || !reflect.DeepEqual(s.files, next.files)
	if out.Changed {
		if _, err := s.retentionFiles(); err != nil {
			diagnostic("error", "selection.retention-blocked", err)
		}
	}
	if proposal == nil {
		proposal, err = s.configBytes(out.After)
	}
	if err != nil {
		diagnostic("error", "selection.config-unsupported", err)
	} else {
		out.ConfigHash = book.HashBytes(proposal)
	}
	out.CanApply = out.Compatible && !s.cfg.IsArchive()
	if s.book.sealedFor(s.cfg.FiscalYear, locked) {
		out.CanApply = false
		out.Diagnostics = append(out.Diagnostics, Diagnostic{"error", "selection.sealed", "Known sealed settings require an authorized reopen before changing the package selection"})
	}
	if s.cfg.IsArchive() {
		out.Diagnostics = append(out.Diagnostics, Diagnostic{"error", "selection.archive", book.ErrArchiveReadOnly.Error()})
	}
	return finishPreview(out, s.files, next.files)
}

// finishPreview sets the revision: the hash of the preview with the inputs
// before and after the change.
func finishPreview(out Preview, beforeFiles, afterFiles map[string]string) (Preview, error) {
	out.Revision, out.Applied = "", false
	visible, err := jsonx.Marshal(out)
	if err != nil {
		return out, err
	}
	if len(visible) > 2<<20 {
		return out, fmt.Errorf("complete selection preview exceeds 2 MiB; no partial preview is available")
	}
	encoded, err := jsonx.Marshal(struct {
		Preview       Preview
		Before, After map[string]string
	}{out, beforeFiles, afterFiles})
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(encoded)
	out.Revision = hex.EncodeToString(sum[:])
	return out, nil
}

// retentionFiles are the copy of the book's layer, as it runs on s's
// selection, a change keeps before it changes the layer's packages.
func (s *state) retentionFiles() ([]book.SeedFile, error) {
	if s.tree[manifest] == nil {
		return nil, nil
	}
	_, files, err := overlay.RetainBookLayer(s.tree, overlay.LayerParents(s.cfg))
	if err != nil {
		return nil, err
	}
	if err := s.checkAdditions(files); err != nil {
		return nil, err
	}
	return files, nil
}

// checkAdditions checks that s's store with files added stays within the
// store limits and the preview's input limits.
func (s *state) checkAdditions(files []book.SeedFile) error {
	count, total := 0, int64(0)
	inputCount, inputBytes := len(s.files), s.totalBytes
	for path, file := range s.tree {
		if strings.HasPrefix(path, book.DirOverlays+"/") || strings.HasPrefix(path, book.DirOverlayPackages+"/") {
			count++
			total += int64(len(file.Data))
		}
	}
	for _, file := range files {
		if len(file.Content) > book.MaxPackageStoreFileBytes {
			return fmt.Errorf("Overlay source addition %s exceeds 4 MiB", file.Path)
		}
		if old := s.tree[file.Path]; old != nil {
			if !bytes.Equal(old.Data, file.Content) {
				return fmt.Errorf("retained local definition conflicts at %s", file.Path)
			}
			continue
		}
		count++
		total += int64(len(file.Content))
		inputCount++
		inputBytes += int64(len(file.Content))
	}
	if count > book.MaxPackageStoreFiles || total > book.MaxPackageStoreBytes {
		return fmt.Errorf("local source retention exceeds the complete dependency budget")
	}
	if inputCount > maxInputFiles || inputBytes > maxInputBytes {
		return fmt.Errorf("Overlay source additions exceed the complete 10,000-file/128 MiB Book input budget")
	}
	return nil
}

// configBytes is s's book.yaml selecting pins. It refuses YAML merges and
// aliases that would make the written selection differ from pins, or change
// another setting through a shared anchor.
func (s *state) configBytes(pins []string) ([]byte, error) {
	if reflect.DeepEqual(sortedSelection(s.cfg), pins) {
		return s.raw, nil
	}
	raw, err := setTopLevelPins(s.raw, "overlays", pins)
	if err == nil {
		raw, err = removeTopLevelKey(raw, "overlay")
	}
	if err != nil {
		return nil, err
	}
	actual, err := book.ParseConfigBytes(raw)
	if err != nil {
		return nil, err
	}
	expected := s.cfg
	expected.Overlay, expected.Overlays = "", pins
	if !reflect.DeepEqual(actual, expected) {
		return nil, fmt.Errorf("selection serialization changes other settings; normalize YAML aliases/merges explicitly first")
	}
	return raw, nil
}

// PreviewSelect previews selecting exactly pins, from the copies the book
// keeps. It writes nothing.
func PreviewSelect(b Book, pins []string) (Preview, error) {
	s, err := capture(b)
	if err != nil {
		return Preview{}, err
	}
	out, err := s.preview(pins, false)
	if err != nil {
		return out, err
	}
	if !s.unchanged() {
		return out, fmt.Errorf("selection inputs changed while reading; preview again")
	}
	return out, nil
}

// ApplySelect selects exactly pins under the book's sync lock, when a fresh
// preview's revision is revision (any, when it is empty) and the selection
// can apply. It first keeps a copy of the book's layer as it runs now, so the
// records that name it stay replayable.
func ApplySelect(b Book, pins []string, revision string) (Preview, error) {
	if err := book.EnsureWritable(b.Root); err != nil {
		return Preview{}, err
	}
	unlock, err := book.LockSync(b.Root)
	if err != nil {
		return Preview{}, err
	}
	defer unlock()
	s, err := capture(b)
	if err != nil {
		return Preview{}, err
	}
	out, err := s.preview(pins, true)
	if err != nil {
		return out, err
	}
	if revision != "" && revision != out.Revision {
		return out, fmt.Errorf("selection inputs or impact changed; preview again")
	}
	if !out.CanApply {
		return out, fmt.Errorf("selection is incompatible or write-blocked; inspect the preview diagnostics")
	}
	if !out.Changed {
		return out, nil
	}
	raw, err := s.configBytes(out.After)
	if err != nil {
		return out, err
	}
	if !s.unchanged() {
		return out, fmt.Errorf("selection inputs changed before apply; preview again")
	}
	// Retain only the frozen original layer, including its original extends.
	// The final membership check allows exactly these immutable additions.
	expected := make(map[string]string, len(s.files))
	for path, hash := range s.files {
		expected[path] = hash
	}
	if out.LocalSource != "" {
		files, err := s.retentionFiles()
		if err != nil {
			return out, err
		}
		if err := Retain(b.Root, files); err != nil {
			return out, err
		}
		for _, file := range files {
			expected[file.Path] = book.ContentSha(file.Path, file.Content)
		}
	}
	check, err := capture(b)
	if err != nil || !reflect.DeepEqual(expected, check.files) {
		return out, fmt.Errorf("selection inputs changed while retaining sources; preview again")
	}
	if b.sealedFor(s.cfg.FiscalYear, true) {
		return out, fmt.Errorf("the fiscal year is sealed; reopen it before applying selection")
	}
	if err := ReplaceFile(b.Root, book.FileBook, s.raw, raw); err != nil {
		return out, err
	}
	out.Applied = true
	return out, nil
}

// ReplaceFile replaces the bytes of the book's config/book.yaml or its
// layer's overlay.yaml, before with after, refusing when the file no longer
// holds before. It writes through real, pinned parent directories, so a
// concurrent symlink can't redirect the write outside the book; the sync
// lock keeps out cooperating writers.
func ReplaceFile(root, rel string, before, after []byte) error {
	if rel != book.FileBook && rel != manifest {
		return fmt.Errorf("unsupported selection write path %q", rel)
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	parts := strings.Split(rel, "/")
	for _, part := range parts[:len(parts)-1] {
		info, err := dir.Lstat(part)
		if err != nil {
			dir.Close()
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			dir.Close()
			return fmt.Errorf("selection parent %s must be a real Book directory", part)
		}
		next, err := dir.OpenRoot(part)
		dir.Close()
		if err != nil {
			return err
		}
		dir = next
	}
	defer dir.Close()
	config, name := dir, parts[len(parts)-1]
	info, err := config.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("selection file %s must be a regular file", rel)
	}
	f, err := config.Open(name)
	if err != nil {
		return err
	}
	current, err := io.ReadAll(io.LimitReader(f, book.MaxConfigBytes+1))
	f.Close()
	if err != nil {
		return err
	}
	if !bytes.Equal(current, before) {
		return fmt.Errorf("selection file %s changed before write; preview again", rel)
	}
	tmp := ".selection-" + rand.Text()
	f, err = config.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	defer config.Remove(tmp)
	if _, err = f.Write(after); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return config.Rename(tmp, name)
}
