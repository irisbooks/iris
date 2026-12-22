package main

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

type selectionDiagnostic struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

type selectionDefinition struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Target string `json:"target"`
	Source string `json:"source"`
	Hash   string `json:"hash"`
}

type selectionChange struct {
	Kind   string               `json:"kind"`
	ID     string               `json:"id"`
	Before *selectionDefinition `json:"before,omitempty"`
	After  *selectionDefinition `json:"after,omitempty"`
}

type selectionDependency struct {
	Package   string   `json:"package"`
	Requires  string   `json:"requires"`
	Versions  []string `json:"versions"`
	Selected  string   `json:"selected,omitempty"`
	Satisfied bool     `json:"satisfied"`
}

type selectionRecordedSource struct {
	Identity string                    `json:"identity"`
	State    string                    `json:"state"` // retained | will-retain | unavailable
	Trusted  *bool                     `json:"trusted,omitempty"`
	Parents  []selectionRecordedSource `json:"parents,omitempty"`
}

type selectionRetained struct {
	Path    string                    `json:"path"`
	View    string                    `json:"sourceView,omitempty"`
	Line    int                       `json:"line"`
	Field   string                    `json:"field"`
	Sources []selectionRecordedSource `json:"sources"`
}

type selectionGolden struct {
	Pin    string `json:"pin"`
	Cases  int    `json:"cases"`
	Passed int    `json:"passed"`
}

type overlaySelectionPreview struct {
	Operation          string                `json:"operation"`
	GoldenTests        []selectionGolden     `json:"goldenTests,omitempty"`
	Copies             []string              `json:"copies,omitempty"`
	LocalSourceAfter   string                `json:"localSourceAfter,omitempty"`
	LocalTrustedAfter  bool                  `json:"localTrustedAfter"`
	SchemaVersion      int                   `json:"schemaVersion"`
	Book               string                `json:"book"`
	FiscalYear         int                   `json:"fiscalYear"`
	Bindings           int                   `json:"bindings"`
	Before             []string              `json:"before"`
	After              []string              `json:"after"`
	Changes            []selectionChange     `json:"changes"`
	Dependencies       []selectionDependency `json:"dependencies"`
	RetainedResults    int                   `json:"retainedResults"`
	AffectedResults    []selectionRetained   `json:"affectedResults"`
	LocalSource        string                `json:"localSource,omitempty"`
	LocalTrusted       bool                  `json:"localTrusted"`
	LocalEnabledBefore bool                  `json:"localEnabledBefore"`
	LocalEnabledAfter  bool                  `json:"localEnabledAfter"`
	Diagnostics        []selectionDiagnostic `json:"diagnostics"`
	CoreChecksRemain   bool                  `json:"coreChecksRemain"`
	LedgerEvaluated    bool                  `json:"ledgerEvaluated"`
	ReplayEvaluated    bool                  `json:"replayEvaluated"`
	Changed            bool                  `json:"changed"`
	Compatible         bool                  `json:"compatible"`
	CanApply           bool                  `json:"canApply"`
	Revision           string                `json:"revision"`
	ConfigHash         string                `json:"configHash"`
	Applied            bool                  `json:"applied"`
}

type selectionRecordReference struct {
	Path, View, Field string
	Line              int
	Sources           []string
}

type overlaySelectionSnapshot struct {
	cfg        book.Config
	raw        []byte
	files      map[string]string
	tree       fstest.MapFS
	references []selectionRecordReference
	trust      string
	totalBytes int64
}

// Capture only native accounting/config sources, with no network or cache
// creation. Definitions compile from these frozen bytes, not a second disk read.
func captureOverlaySelection(root string) (*overlaySelectionSnapshot, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	s := &overlaySelectionSnapshot{files: map[string]string{}, tree: fstest.MapFS{}}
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
		if int64(len(raw)) > limit || total > 128<<20 || len(s.files) >= 10000 {
			return fmt.Errorf("selection preview exceeds 10,000 files/128 MiB; no complete preview is available")
		}
		if dependency {
			dependencyFiles++
			dependencyBytes += int64(len(raw))
			if dependencyFiles > 1024 || dependencyBytes > 64<<20 {
				return fmt.Errorf("selection dependencies exceed 1,024 files/64 MiB")
			}
		}
		s.files[rel] = book.ContentSha(rel, raw)
		if definition {
			s.tree[rel] = &fstest.MapFile{Data: raw, Mode: 0o644}
		} else {
			refs, err := selectionRecordReferences(rel, raw)
			if err != nil {
				return err
			}
			s.references = append(s.references, refs...)
			if len(s.references) > 2048 {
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
		err := filepath.WalkDir(filepath.Join(root, rel), func(path string, entry fs.DirEntry, err error) error {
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
			file, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			limit := int64(book.MaxJournalBytes)
			if dependency {
				limit = 4 << 20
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
	if s.trust = trustedOverlaySHAs(root); s.trust != "" {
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

func (s *overlaySelectionSnapshot) trusted(sha string) bool {
	for _, line := range strings.Split(s.trust, "\n") {
		if strings.TrimSpace(line) == sha {
			return true
		}
	}
	return false
}

func (s *overlaySelectionSnapshot) source() overlay.BookSource {
	return overlay.BookSource{FS: s.tree, PublicKey: overlayReleaseKey, TrustedLocal: s.trusted}
}

func selectionPins(cfg book.Config) []string {
	pins := append([]string{}, selectedPins(cfg)...)
	sort.Strings(pins)
	return pins
}

func selectionDefinitions(o *overlay.Overlay) map[string]selectionDefinition {
	out := map[string]selectionDefinition{}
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
		out[kind+":"+id] = selectionDefinition{kind, id, target, source, hash}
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

func (s *overlaySelectionSnapshot) preview(root string, requested []string, locked bool) (overlaySelectionPreview, error) {
	return s.previewCandidate(root, requested, locked, s, nil)
}

func (s *overlaySelectionSnapshot) previewCandidate(root string, requested []string, locked bool, next *overlaySelectionSnapshot, proposal []byte) (overlaySelectionPreview, error) {
	if len(requested) > 16 {
		return overlaySelectionPreview{}, fmt.Errorf("select at most 16 exact package pins")
	}
	for _, pin := range requested {
		if len(pin) > 160 || !overlay.ValidPin(pin) {
			return overlaySelectionPreview{}, fmt.Errorf("invalid exact package pin %q", pin)
		}
	}
	requested = append([]string{}, requested...)
	sort.Strings(requested)
	out := overlaySelectionPreview{Operation: "select", SchemaVersion: 1, Book: s.cfg.BookID, FiscalYear: s.cfg.FiscalYear, Bindings: overlay.BindingsVersion,
		Before: selectionPins(s.cfg), After: requested, Changes: []selectionChange{}, Dependencies: []selectionDependency{}, AffectedResults: []selectionRetained{}, Diagnostics: []selectionDiagnostic{}, CoreChecksRemain: true, Compatible: true}
	diagnostic := func(severity, code string, err error) {
		out.Diagnostics = append(out.Diagnostics, selectionDiagnostic{severity, code, err.Error()})
		if severity == "error" {
			out.Compatible = false
		}
	}
	// The layer runs on the selection's packages, so its identity after the
	// change is the one those give it: a layer trusted on other packages is
	// inactive until trusted again.
	localIdentity := func(snapshot *overlaySelectionSnapshot, cfg book.Config) (string, bool, error) {
		if snapshot.tree[book.DirOverlays+"/overlay.yaml"] == nil {
			return "", false, nil
		}
		sha, _, err := overlay.RetainBookLayer(snapshot.tree, layerParents(cfg))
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
	load := func(snapshot *overlaySelectionSnapshot, cfg book.Config, after bool) *overlay.Overlay {
		o, _, err := overlay.ResolveChecked(cfg, snapshot.source())
		if err != nil {
			severity, code := "warning", "selection.before-invalid"
			if after {
				severity, code = "error", "selection.incompatible"
			}
			diagnostic(severity, code, err)
			return nil
		}
		local := snapshot.tree[book.DirOverlays+"/overlay.yaml"] != nil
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
		out.Diagnostics = append(out.Diagnostics, selectionDiagnostic{"warning", string(issue.Code), issue.Message})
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
			out.Dependencies = append(out.Dependencies, selectionDependency{pin, id, versions, selected[id], overlay.Supports(versions, version)})
		}
	}
	bdefs, adefs := selectionDefinitions(before), selectionDefinitions(after)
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
		change := selectionChange{Kind: strings.SplitN(key, ":", 2)[0], ID: strings.SplitN(key, ":", 2)[1]}
		if bok {
			change.Before = &b
		}
		if aok {
			change.After = &a
		}
		out.Changes = append(out.Changes, change)
	}
	if err := s.selectionAffectedResults(&out); err != nil {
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
	var closed map[int]bool
	if locked {
		closed = closedFYsForLockedBook(root)
	} else {
		closed = readOnlyClosedFYsForBook(root)
	}
	if closed[s.cfg.FiscalYear] || s.cfg.FiscalYear == 0 && len(closed) != 0 {
		out.CanApply = false
		out.Diagnostics = append(out.Diagnostics, selectionDiagnostic{"error", "selection.sealed", "Known sealed settings require an authorized reopen before changing the package selection"})
	}
	if s.cfg.IsArchive() {
		out.Diagnostics = append(out.Diagnostics, selectionDiagnostic{"error", "selection.archive", book.ErrArchiveReadOnly.Error()})
	}
	return finishSelectionPreview(out, s.files, next.files)
}

func finishSelectionPreview(out overlaySelectionPreview, beforeFiles, afterFiles map[string]string) (overlaySelectionPreview, error) {
	out.Revision, out.Applied = "", false
	visible, err := jsonx.Marshal(out)
	if err != nil {
		return out, err
	}
	if len(visible) > 2<<20 {
		return out, fmt.Errorf("complete selection preview exceeds 2 MiB; no partial preview is available")
	}
	encoded, err := jsonx.Marshal(struct {
		Preview       overlaySelectionPreview
		Before, After map[string]string
	}{out, beforeFiles, afterFiles})
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(encoded)
	out.Revision = hex.EncodeToString(sum[:])
	return out, nil
}

func (s *overlaySelectionSnapshot) retentionFiles() ([]book.SeedFile, error) {
	if s.tree[book.DirOverlays+"/overlay.yaml"] == nil {
		return nil, nil
	}
	_, files, err := overlay.RetainBookLayer(s.tree, layerParents(s.cfg))
	if err != nil {
		return nil, err
	}
	if err := s.checkAdditions(files); err != nil {
		return nil, err
	}
	return files, nil
}

func (s *overlaySelectionSnapshot) checkAdditions(files []book.SeedFile) error {
	count, total := 0, int64(0)
	inputCount, inputBytes := len(s.files), s.totalBytes
	for path, file := range s.tree {
		if strings.HasPrefix(path, book.DirOverlays+"/") || strings.HasPrefix(path, book.DirOverlayPackages+"/") {
			count++
			total += int64(len(file.Data))
		}
	}
	for _, file := range files {
		if len(file.Content) > 4<<20 {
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
	if count > 1024 || total > 64<<20 {
		return fmt.Errorf("local source retention exceeds the complete dependency budget")
	}
	if inputCount > 10000 || inputBytes > 128<<20 {
		return fmt.Errorf("Overlay source additions exceed the complete 10,000-file/128 MiB Book input budget")
	}
	return nil
}

// Refuse YAML merges/aliases that would make the serialized selection differ
// from the proposal or alter another setting through a shared anchor.
func (s *overlaySelectionSnapshot) configBytes(pins []string) ([]byte, error) {
	if reflect.DeepEqual(selectionPins(s.cfg), pins) {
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

func previewOverlaySelection(root string, requested []string) (overlaySelectionPreview, error) {
	s, err := captureOverlaySelection(root)
	if err != nil {
		return overlaySelectionPreview{}, err
	}
	out, err := s.preview(root, requested, false)
	if err != nil {
		return out, err
	}
	check, err := captureOverlaySelection(root)
	if err != nil || !reflect.DeepEqual(s.files, check.files) {
		return out, fmt.Errorf("selection inputs changed while reading; preview again")
	}
	return out, nil
}

func applyOverlaySelection(root string, requested []string, expected string) (overlaySelectionPreview, error) {
	if err := book.EnsureWritable(root); err != nil {
		return overlaySelectionPreview{}, err
	}
	unlock, err := book.LockSync(root)
	if err != nil {
		return overlaySelectionPreview{}, err
	}
	defer unlock()
	s, err := captureOverlaySelection(root)
	if err != nil {
		return overlaySelectionPreview{}, err
	}
	out, err := s.preview(root, requested, true)
	if err != nil {
		return out, err
	}
	if expected != "" && expected != out.Revision {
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
	check, err := captureOverlaySelection(root)
	if err != nil || !reflect.DeepEqual(s.files, check.files) {
		return out, fmt.Errorf("selection inputs changed before apply; preview again")
	}
	// Retain only the frozen original layer, including its original extends.
	// The final membership check allows exactly these immutable additions.
	expectedFiles := make(map[string]string, len(s.files))
	for path, hash := range s.files {
		expectedFiles[path] = hash
	}
	if out.LocalSource != "" {
		files, err := s.retentionFiles()
		if err != nil {
			return out, err
		}
		if err := checkOverlaySnapshotAdditions(root, files); err != nil {
			return out, err
		}
		for _, file := range files {
			if err := writeImmutableSnapshot(root, file.Path, file.Content); err != nil {
				return out, err
			}
			expectedFiles[file.Path] = book.ContentSha(file.Path, file.Content)
		}
	}
	check, err = captureOverlaySelection(root)
	if err != nil || !reflect.DeepEqual(expectedFiles, check.files) {
		return out, fmt.Errorf("selection inputs changed while retaining sources; preview again")
	}
	closed := closedFYsForLockedBook(root)
	if closed[s.cfg.FiscalYear] || s.cfg.FiscalYear == 0 && len(closed) != 0 {
		return out, fmt.Errorf("the fiscal year is sealed; reopen it before applying selection")
	}
	if err := writeSelectionConfig(root, s.raw, raw); err != nil {
		return out, err
	}
	out.Applied = true
	return out, nil
}

// Publish through a pinned, real config directory; a concurrent symlink cannot
// redirect the write outside the Book. The sync lock excludes cooperating writers.
func writeSelectionConfig(root string, before, after []byte) error {
	return writeSelectionFile(root, book.FileBook, before, after)
}

func writeSelectionFile(root, rel string, before, after []byte) error {
	if rel != book.FileBook && rel != book.DirOverlays+"/overlay.yaml" {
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

func overlayHasErrors(issues []book.Issue) bool {
	for _, issue := range issues {
		if issue.Severity == "error" {
			return true
		}
	}
	return false
}

func recipeOverlay(path string) (book.Config, *overlay.Overlay, error) {
	cfg, err := book.ParseConfigFile(filepath.Join(path, book.FileBook))
	if err != nil {
		return cfg, nil, err
	}
	ov, issues := resolveBookOverlay(path, cfg, false)
	if overlayHasErrors(issues) {
		return cfg, nil, fmt.Errorf("recipe packages are unavailable; inspect describe_overlay diagnostics")
	}
	return cfg, ov, nil
}
