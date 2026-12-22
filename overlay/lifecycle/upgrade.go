package lifecycle

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookedit"
	"github.com/irisbooks/iris/book/booksync"
	"github.com/irisbooks/iris/overlay"
)

// Plan is a reviewed change of the book's packages that copies releases it
// doesn't keep yet: an upgrade, or a selection that adds packages. Its
// Preview runs each selected package's own fixture tests on the proposed
// copies.
type Plan struct {
	Preview       Preview
	before, after *state
	snapshots     []overlay.Snapshot
	retained      []book.SeedFile
}

// Upgrade previews moving the book's selected packages to their newest
// versions, or the one package `to` names to that exact version, and with
// dry false applies it when the preview's revision is revision (any, when it
// is empty).
func Upgrade(b Book, d Distribution, to string, dry bool, revision string) (Preview, error) {
	if revision != "" && (len(revision) != 64 || strings.Trim(revision, "0123456789abcdef") != "") {
		return Preview{}, fmt.Errorf("revision must be the exact lowercase 64-character preview hash")
	}
	plan, err := PrepareUpgrade(b, d, to)
	if err != nil {
		if plan != nil {
			return plan.Preview, err
		}
		return Preview{}, err
	}
	if revision != "" && revision != plan.Preview.Revision {
		return plan.Preview, fmt.Errorf("upgrade inputs or impact changed; preview again")
	}
	if dry {
		return plan.Preview, nil
	}
	return ApplyPlan(b, d, plan)
}

// PrepareUpgrade plans an upgrade (Upgrade). Finding versions and
// downloading them is installation work, done before any write: the book's
// inputs are frozen first and checked again after the reads.
func PrepareUpgrade(b Book, d Distribution, to string) (*Plan, error) {
	s, err := capture(b)
	if err != nil {
		return nil, err
	}
	pins, err := upgradePins(s.cfg, d, to)
	if err != nil {
		return nil, err
	}
	plan, err := s.prepare(d, pins)
	if err != nil {
		return plan, err
	}
	if !s.unchanged() {
		return plan, fmt.Errorf("upgrade inputs changed while preparing; preview again")
	}
	return plan, nil
}

// PrepareSelect plans selecting exactly pins, copying from d those the book
// doesn't keep: adding a package as one reviewed change.
func PrepareSelect(b Book, d Distribution, pins []string) (*Plan, error) {
	if len(pins) > maxSelectedPins {
		return nil, fmt.Errorf("select at most 16 exact package pins")
	}
	pins = append([]string{}, pins...)
	sort.Strings(pins)
	ids := map[string]bool{}
	for _, pin := range pins {
		if !overlay.ValidPin(pin) {
			return nil, fmt.Errorf("invalid exact package pin %q", pin)
		}
		id, _ := overlay.ParsePin(pin)
		if ids[id] {
			return nil, fmt.Errorf("select one version of %s", id)
		}
		ids[id] = true
	}
	s, err := capture(b)
	if err != nil {
		return nil, err
	}
	plan, err := s.prepare(d, pins)
	if err != nil {
		return plan, err
	}
	if !s.unchanged() {
		return plan, fmt.Errorf("selection inputs changed while reading; preview again")
	}
	return plan, nil
}

// prepare gets from d the releases pins needs that s doesn't keep and plans
// selecting pins. A damaged copy is never replaced by a download.
func (s *state) prepare(d Distribution, pins []string) (*Plan, error) {
	source := s.source()
	var snapshots []overlay.Snapshot
	for _, pin := range pins {
		if _, err := source.Read(pin); err == nil {
			continue
		} else if !errors.Is(err, overlay.ErrPinUnavailable) && !os.IsNotExist(err) {
			return nil, err
		}
		snapshot, err := d.Snapshot(pin)
		if err != nil {
			return nil, err
		}
		snapshots = append(snapshots, snapshot)
	}
	return build(s, d, pins, snapshots, false)
}

// upgradePins is the selection an upgrade proposes: every selected package
// at its newest version, or the one package to names at that version.
func upgradePins(cfg book.Config, d Distribution, to string) ([]string, error) {
	pins := sortedSelection(cfg)
	if len(pins) == 0 {
		return nil, fmt.Errorf("no optional packages selected; install exact packages and preview overlay select first; upgrade does not choose by region")
	}
	if len(pins) > maxSelectedPins || to != "" && (len(to) > maxIdentityLength || !overlay.ValidPin(to)) {
		return nil, fmt.Errorf("upgrade requires at most 16 exact pins and an exact --to version")
	}
	found := to == ""
	seen := map[string]bool{}
	for i, pin := range pins {
		if len(pin) > maxIdentityLength || !overlay.ValidPin(pin) {
			return nil, fmt.Errorf("invalid selected pin %q; repair with overlay select", pin)
		}
		id, _ := overlay.ParsePin(pin)
		if seen[id] {
			return nil, fmt.Errorf("multiple selected versions of %s; repair with overlay select", id)
		}
		seen[id] = true
		if to != "" {
			if targetID, _ := overlay.ParsePin(to); targetID == id {
				pins[i], found = to, true
			}
			continue
		}
		newest, err := d.Newest(id)
		if err != nil {
			return nil, err
		}
		_, currentVersion := overlay.ParsePin(pin)
		if _, newestVersion := overlay.ParsePin(newest); newest != "" && overlay.CompareVersions(newestVersion, currentVersion) > 0 {
			pins[i] = newest
		}
	}
	if !found {
		return nil, fmt.Errorf("--to must name a package already selected by this Book")
	}
	sort.Strings(pins)
	return pins, nil
}

// build plans moving s to pins with snapshots copied in: the proposed
// inputs, the layer rebased onto pins and its trust carried over, and the
// preview with the selected packages' fixture results.
func build(s *state, d Distribution, pins []string, snapshots []overlay.Snapshot, locked bool) (*Plan, error) {
	next := &state{book: s.book, cfg: s.cfg, raw: s.raw, trust: s.trust, totalBytes: s.totalBytes, references: s.references, tree: fstest.MapFS{}, files: map[string]string{}}
	for path, file := range s.tree {
		next.tree[path] = file
	}
	for path, hash := range s.files {
		next.files[path] = hash
	}
	put := func(path string, raw []byte) {
		if old := next.tree[path]; old != nil {
			next.totalBytes -= int64(len(old.Data))
		}
		next.totalBytes += int64(len(raw))
		next.tree[path] = &fstest.MapFile{Data: raw, Mode: 0o644}
		next.files[path] = book.ContentSha(path, raw)
	}
	plan := &Plan{before: s, after: next, snapshots: snapshots}
	for _, snapshot := range snapshots {
		files, err := snapshot.Files()
		if err != nil {
			return nil, err
		}
		if err := next.checkAdditions(files); err != nil {
			return nil, err
		}
		for _, file := range files {
			put(file.Path, file.Content)
		}
	}
	var err error
	if !reflect.DeepEqual(sortedSelection(s.cfg), pins) {
		next.raw, err = upgradeSelectionBytes(s.raw, pins, s.cfg.Overlay != "")
		if err != nil {
			return nil, err
		}
		next.cfg, err = book.ParseConfigBytes(next.raw)
		if err != nil {
			return nil, err
		}
		expected := s.cfg
		if s.cfg.Overlay != "" {
			expected.Overlay = pins[0]
		} else {
			expected.Overlays = pins
		}
		if !reflect.DeepEqual(expected, next.cfg) {
			return nil, fmt.Errorf("upgrade changes other config facts; normalize YAML aliases/merges explicitly first")
		}
		put(book.FileBook, next.raw)
		if local := s.tree[manifest]; local != nil {
			raw, err := overlay.RebaseLayerManifest(local.Data, pins)
			if err != nil {
				return nil, err
			}
			put(manifest, raw)
			beforeSHA, _, err := overlay.RetainBookLayer(s.tree, overlay.LayerParents(s.cfg))
			if err != nil {
				return nil, err
			}
			afterSHA, _, err := overlay.RetainBookLayer(next.tree, overlay.LayerParents(next.cfg))
			if err != nil {
				return nil, err
			}
			// Only the reviewed parent pins change; untrusted layers stay untrusted.
			beforeActive := false
			if s.trusted(beforeSHA) {
				if parent, _, err := overlay.ResolveChecked(s.cfg, s.source()); err == nil && parent != nil {
					_, err := overlay.LoadBookLayer(s.tree, book.DirOverlays, parent)
					beforeActive = err == nil
				}
			}
			if beforeActive && !s.trusted(afterSHA) {
				trust := s.trust
				if !strings.HasSuffix(trust, "\n") {
					trust += "\n"
				}
				next.trust = trust + afterSHA + "\n"
				next.totalBytes += int64(len(next.trust) - len(s.trust))
				if len(next.trust) > 64<<10 {
					return nil, fmt.Errorf("proposed machine trust exceeds 64 KiB")
				}
				next.files[trustRecordKey] = book.HashBytes([]byte(next.trust))
			}
		}
	}
	if !reflect.DeepEqual(s.files, next.files) {
		plan.retained, err = s.retentionFiles()
		if err != nil {
			return nil, err
		}
	}
	if err := next.checkAdditions(plan.retained); err != nil {
		return nil, err
	}
	plan.Preview, err = s.previewCandidate(pins, locked, next, next.raw)
	if err != nil {
		return plan, err
	}
	p := &plan.Preview
	p.Operation = "upgrade"
	for _, snapshot := range snapshots {
		p.Copies = append(p.Copies, snapshot.Pin)
	}
	// Run package-owned fixtures from the proposed frozen Book copies. These
	// are tests of those fixtures, never validation/replay of the owner's records.
	if p.Compatible {
		source := next.source()
		for _, pin := range pins {
			part, err := source.Lookup(pin)
			if err != nil {
				return plan, err
			}
			cases, err := part.Tests(overlay.RunContext{Packages: overlay.FirstSource{source, d.packages()}})
			summary := GoldenTest{Pin: pin, Cases: len(cases)}
			if err != nil {
				p.Diagnostics = append(p.Diagnostics, Diagnostic{"error", "upgrade.golden-invalid", pin + ": " + err.Error()})
			}
			for _, result := range cases {
				if result.Passed() {
					summary.Passed++
				} else {
					p.Diagnostics = append(p.Diagnostics, Diagnostic{"error", "upgrade.golden-failed", fmt.Sprintf("%s fails %s/%s: %v", pin, result.Suite, result.Name, result.Failures)})
				}
			}
			p.GoldenTests = append(p.GoldenTests, summary)
			if err != nil || summary.Passed != summary.Cases {
				p.Compatible, p.CanApply = false, false
			}
		}
	}
	plan.Preview, err = finishPreview(*p, s.files, next.files)
	return plan, err
}

func upgradeSelectionBytes(raw []byte, pins []string, scalar bool) ([]byte, error) {
	if scalar {
		if len(pins) != 1 {
			return nil, fmt.Errorf("a scalar selection requires one package")
		}
		return bookedit.WithPackage(raw, pins[0])
	}
	return bookedit.WithPackages(raw, pins)
}

// ApplyPlan applies a reviewed plan under the book's sync lock. It plans
// again from fresh inputs and applies only when the revision is the reviewed
// one: copies first, then the trust the review approved, then the files that
// select them (writes).
func ApplyPlan(b Book, d Distribution, reviewed *Plan) (Preview, error) {
	if err := book.EnsureWritable(b.Root); err != nil {
		return reviewed.Preview, err
	}
	unlock, err := booksync.Lock(b.Root)
	if err != nil {
		return reviewed.Preview, err
	}
	defer unlock()
	s, err := capture(b)
	if err != nil {
		return reviewed.Preview, err
	}
	if !reflect.DeepEqual(s.files, reviewed.before.files) {
		return reviewed.Preview, fmt.Errorf("upgrade inputs changed; preview again")
	}
	fresh, err := build(s, d, reviewed.Preview.After, reviewed.snapshots, true)
	if err != nil {
		return reviewed.Preview, err
	}
	out := fresh.Preview
	if !out.CanApply {
		return out, fmt.Errorf("upgrade is incompatible or write-blocked; inspect the preview diagnostics")
	}
	if out.Revision != reviewed.Preview.Revision {
		return out, fmt.Errorf("upgrade impact changed; preview again")
	}
	if !out.Changed {
		return out, nil
	}
	var additions []book.SeedFile
	for _, snapshot := range fresh.snapshots {
		files, err := snapshot.Files()
		if err != nil {
			return out, err
		}
		additions = append(additions, files...)
	}
	additions = append(additions, fresh.retained...)
	if err := checkStoreAdditions(b.Root, additions); err != nil {
		return out, err
	}
	if !s.unchanged() {
		return out, fmt.Errorf("upgrade inputs changed before source retention; preview again")
	}
	if err := install(b.Root, fresh.snapshots); err != nil {
		return out, err
	}
	if err := Retain(b.Root, fresh.retained); err != nil {
		return out, err
	}
	expected := map[string]string{}
	for path, hash := range s.files {
		expected[path] = hash
	}
	for _, file := range additions {
		expected[file.Path] = book.ContentSha(file.Path, file.Content)
	}
	check, err := capture(b)
	if err != nil || !reflect.DeepEqual(expected, check.files) {
		return out, fmt.Errorf("upgrade inputs changed while retaining sources; preview again")
	}
	if b.sealedFor(s.cfg.FiscalYear, true) {
		return out, fmt.Errorf("known sealed settings require an authorized reopen")
	}
	if err := commit(b, fresh); err != nil {
		return out, err
	}
	out.Applied = true
	return out, nil
}

// write replaces one selection file's bytes, before with after.
type write struct {
	path          string
	before, after []byte
}

// writes are the files a plan changes, in the order it writes them:
// book.yaml, then the record of the layer's parents in its overlay.yaml. A
// book layer runs on book.yaml's packages, under the identity those give it
// (overlay.RetainBookLayer), so a book stopped between the two already runs
// the upgraded selection, as the review trusted it; the record catches up
// when the upgrade runs again.
func (plan *Plan) writes() []write {
	writes := []write{{book.FileBook, plan.before.raw, plan.after.raw}}
	if local := plan.before.tree[manifest]; local != nil {
		writes = append(writes, write{manifest, local.Data, plan.after.tree[manifest].Data})
	}
	return writes
}

// recordTrust trusts the layer identities the review approved, before any
// file names them, and returns the ones it added.
func recordTrust(b Book, plan *Plan) ([]string, error) {
	var added []string
	for _, sha := range strings.Fields(plan.after.trust) {
		if plan.before.trusted(sha) {
			continue
		}
		if err := b.RecordTrust(sha); err != nil {
			return added, err
		}
		added = append(added, sha)
	}
	return added, nil
}

// commit records the reviewed trust, then the plan's writes. On an ordinary
// failure it rolls back only bytes still owned by this proposal, never
// overwriting another editor's intervening changes.
func commit(b Book, plan *Plan) error {
	var written []write
	trusted, err := recordTrust(b, plan)
	rollback := func(cause error) error {
		for i := len(written) - 1; i >= 0; i-- {
			file := written[i]
			if err := ReplaceFile(b.Root, file.path, file.after, file.before); err != nil {
				cause = errors.Join(cause, fmt.Errorf("could not restore %s; retain snapshots and inspect before retrying: %w", file.path, err))
			}
		}
		for _, sha := range trusted {
			if err := b.Trust.Forget(b.Root, sha); err != nil {
				cause = errors.Join(cause, fmt.Errorf("could not withdraw trust for book:%s; run the upgrade preview again: %w", sha, err))
			}
		}
		return cause
	}
	if err != nil {
		return rollback(err)
	}
	for _, w := range plan.writes() {
		if bytes.Equal(w.before, w.after) {
			continue
		}
		if err := ReplaceFile(b.Root, w.path, w.before, w.after); err != nil {
			return rollback(err)
		}
		written = append(written, w)
	}
	return nil
}
