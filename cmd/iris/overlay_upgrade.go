package main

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
	"github.com/irisbooks/iris/overlay"
	"gopkg.in/yaml.v3"
)

const selectionManifest = book.DirOverlays + "/overlay.yaml"

type overlayUpgradePlan struct {
	Preview       overlaySelectionPreview
	before, after *overlaySelectionSnapshot
	snapshots     []overlay.Snapshot
	retained      []book.SeedFile
}

func runOverlayUpgrade(root, to string, dry bool, revision string) (overlaySelectionPreview, error) {
	if revision != "" && (len(revision) != 64 || strings.Trim(revision, "0123456789abcdef") != "") {
		return overlaySelectionPreview{}, fmt.Errorf("revision must be the exact lowercase 64-character preview hash")
	}
	plan, err := prepareOverlayUpgrade(root, to)
	if err != nil {
		if plan != nil {
			return plan.Preview, err
		}
		return overlaySelectionPreview{}, err
	}
	if revision != "" && revision != plan.Preview.Revision {
		return plan.Preview, fmt.Errorf("upgrade inputs or impact changed; preview again")
	}
	if dry {
		return plan.Preview, nil
	}
	return applyOverlayUpgrade(root, plan)
}

// Discovery and downloads are explicit installation work. Freeze the original
// Book first and verify it again after this potentially slow external read.
func prepareOverlayUpgrade(root, to string) (*overlayUpgradePlan, error) {
	s, err := captureOverlaySelection(root)
	if err != nil {
		return nil, err
	}
	pins, err := upgradePins(s.cfg, to)
	if err != nil {
		return nil, err
	}
	source := s.source()
	var snapshots []overlay.Snapshot
	for _, pin := range pins {
		if _, err := source.Read(pin); err == nil {
			continue
		} else if !errors.Is(err, overlay.ErrPinUnavailable) && !os.IsNotExist(err) {
			return nil, err // Damaged identities are never replaced by a download.
		}
		snapshot, err := distributionSnapshot(pin)
		if err != nil {
			return nil, err
		}
		snapshots = append(snapshots, snapshot)
	}
	plan, err := buildOverlayUpgrade(root, s, pins, snapshots, false)
	if err != nil {
		return plan, err
	}
	check, err := captureOverlaySelection(root)
	if err != nil || !reflect.DeepEqual(s.files, check.files) {
		return plan, fmt.Errorf("upgrade inputs changed while preparing; preview again")
	}
	return plan, nil
}

func upgradePins(cfg book.Config, to string) ([]string, error) {
	pins := selectionPins(cfg)
	if len(pins) == 0 {
		return nil, fmt.Errorf("no optional packages selected; install exact packages and preview overlay select first; upgrade does not choose by region")
	}
	if len(pins) > 16 || to != "" && (len(to) > 160 || !overlay.ValidPin(to)) {
		return nil, fmt.Errorf("upgrade requires at most 16 exact pins and an exact --to version")
	}
	found := to == ""
	seen := map[string]bool{}
	var releases releaseListing
	for i, pin := range pins {
		if len(pin) > 160 || !overlay.ValidPin(pin) {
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
		latest, err := releases.latest(id)
		if err != nil && !errors.Is(err, errNoOverlayReleases) {
			return nil, err
		}
		if embedded := overlay.EmbeddedDefaultPin(id); embedded != "" {
			_, version := overlay.ParsePin(embedded)
			_, published := overlay.ParsePin(latest)
			if latest == "" || overlay.CompareVersions(version, published) > 0 {
				latest = embedded
			}
		}
		_, currentVersion := overlay.ParsePin(pin)
		_, availableVersion := overlay.ParsePin(latest)
		if latest == "" || overlay.CompareVersions(currentVersion, availableVersion) > 0 {
			latest = pin
		}
		pins[i] = latest
	}
	if !found {
		return nil, fmt.Errorf("--to must name a package already selected by this Book")
	}
	sort.Strings(pins)
	return pins, nil
}

func buildOverlayUpgrade(root string, s *overlaySelectionSnapshot, pins []string, snapshots []overlay.Snapshot, locked bool) (*overlayUpgradePlan, error) {
	next := &overlaySelectionSnapshot{cfg: s.cfg, raw: s.raw, trust: s.trust, totalBytes: s.totalBytes, references: s.references, tree: fstest.MapFS{}, files: map[string]string{}}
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
	plan := &overlayUpgradePlan{before: s, after: next, snapshots: snapshots}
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
	if !reflect.DeepEqual(selectionPins(s.cfg), pins) {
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
		if local := s.tree[selectionManifest]; local != nil {
			raw, err := upgradeManifestBytes(local.Data, pins)
			if err != nil {
				return nil, err
			}
			put(selectionManifest, raw)
			beforeSHA, _, err := overlay.RetainBookLayer(s.tree)
			if err != nil {
				return nil, err
			}
			afterSHA, _, err := overlay.RetainBookLayer(next.tree)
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
	plan.Preview, err = s.previewCandidate(root, pins, locked, next, next.raw)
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
			cases, err := part.Tests(overlay.RunContext{Packages: firstSource{source, overlaySource()}})
			summary := selectionGolden{Pin: pin, Cases: len(cases)}
			if err != nil {
				p.Diagnostics = append(p.Diagnostics, selectionDiagnostic{"error", "upgrade.golden-invalid", pin + ": " + err.Error()})
			}
			for _, result := range cases {
				if result.Passed() {
					summary.Passed++
				} else {
					p.Diagnostics = append(p.Diagnostics, selectionDiagnostic{"error", "upgrade.golden-failed", fmt.Sprintf("%s fails %s/%s: %v", pin, result.Suite, result.Name, result.Failures)})
				}
			}
			p.GoldenTests = append(p.GoldenTests, summary)
			if err != nil || summary.Passed != summary.Cases {
				p.Compatible, p.CanApply = false, false
			}
		}
	}
	plan.Preview, err = finishSelectionPreview(*p, s.files, next.files)
	return plan, err
}

func upgradeSelectionBytes(raw []byte, pins []string, scalar bool) ([]byte, error) {
	if scalar {
		if len(pins) != 1 {
			return nil, fmt.Errorf("a scalar selection requires one package")
		}
		return setTopLevelString(raw, "overlay", pins[0])
	}
	return setTopLevelPins(raw, "overlays", pins)
}

func upgradeManifestBytes(raw []byte, pins []string) ([]byte, error) {
	var before, after map[string]any
	if err := yaml.Unmarshal(raw, &before); err != nil {
		return nil, err
	}
	var doc struct {
		Extends yaml.Node `yaml:"extends"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	var updated []byte
	var err error
	if doc.Extends.Kind == yaml.ScalarNode && len(pins) == 1 {
		updated, err = setTopLevelString(raw, "extends", pins[0])
	} else {
		updated, err = setTopLevelPins(raw, "extends", pins)
	}
	if err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(updated, &after); err != nil {
		return nil, err
	}
	delete(before, "extends")
	delete(after, "extends")
	if !reflect.DeepEqual(before, after) {
		return nil, fmt.Errorf("updating local parents changes other manifest facts; normalize YAML aliases/merges first")
	}
	return updated, nil
}

func setTopLevelString(raw []byte, key, value string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("config must be a mapping")
	}
	root := doc.Content[0]
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			old := root.Content[i+1]
			root.Content[i+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value, HeadComment: old.HeadComment, LineComment: old.LineComment, FootComment: old.FootComment}
			return yaml.Marshal(&doc)
		}
	}
	root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})
	return yaml.Marshal(&doc)
}

func applyOverlayUpgrade(root string, reviewed *overlayUpgradePlan) (overlaySelectionPreview, error) {
	if err := book.EnsureWritable(root); err != nil {
		return reviewed.Preview, err
	}
	unlock, err := book.LockSync(root)
	if err != nil {
		return reviewed.Preview, err
	}
	defer unlock()
	s, err := captureOverlaySelection(root)
	if err != nil {
		return reviewed.Preview, err
	}
	if !reflect.DeepEqual(s.files, reviewed.before.files) {
		return reviewed.Preview, fmt.Errorf("upgrade inputs changed; preview again")
	}
	fresh, err := buildOverlayUpgrade(root, s, reviewed.Preview.After, reviewed.snapshots, true)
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
	if err := checkOverlaySnapshotAdditions(root, additions); err != nil {
		return out, err
	}
	check, err := captureOverlaySelection(root)
	if err != nil || !reflect.DeepEqual(s.files, check.files) {
		return out, fmt.Errorf("upgrade inputs changed before source retention; preview again")
	}
	if err := installOverlaySnapshots(root, fresh.snapshots); err != nil {
		return out, err
	}
	for _, file := range fresh.retained {
		if err := writeImmutableSnapshot(root, file.Path, file.Content); err != nil {
			return out, err
		}
	}
	expected := map[string]string{}
	for path, hash := range s.files {
		expected[path] = hash
	}
	for _, file := range additions {
		expected[file.Path] = book.ContentSha(file.Path, file.Content)
	}
	check, err = captureOverlaySelection(root)
	if err != nil || !reflect.DeepEqual(expected, check.files) {
		return out, fmt.Errorf("upgrade inputs changed while retaining sources; preview again")
	}
	closed := closedFYsForLockedBook(root)
	if closed[s.cfg.FiscalYear] || s.cfg.FiscalYear == 0 && len(closed) != 0 {
		return out, fmt.Errorf("known sealed settings require an authorized reopen")
	}
	if err := commitOverlayUpgrade(root, fresh); err != nil {
		return out, err
	}
	out.Applied = true
	return out, nil
}

// Publish config last. Intermediate pin/manifest mismatches fail closed in the
// resolver. On an ordinary failure, roll back only bytes still owned by this
// proposal; never overwrite another editor's intervening changes.
func commitOverlayUpgrade(root string, plan *overlayUpgradePlan) error {
	type writtenFile struct {
		path          string
		before, after []byte
	}
	var written []writtenFile
	var trusted []string
	rollback := func(cause error) error {
		for i := len(written) - 1; i >= 0; i-- {
			file := written[i]
			if err := writeSelectionFile(root, file.path, file.after, file.before); err != nil {
				cause = errors.Join(cause, fmt.Errorf("could not restore %s; retain snapshots and inspect before retrying: %w", file.path, err))
			}
		}
		for _, sha := range trusted {
			if err := forgetTrustedOverlay(root, sha); err != nil {
				cause = errors.Join(cause, fmt.Errorf("could not withdraw trust for book:%s; run the upgrade preview again: %w", sha, err))
			}
		}
		return cause
	}
	write := func(path string, before, after []byte) error {
		if bytes.Equal(before, after) {
			return nil
		}
		if err := writeSelectionFile(root, path, before, after); err != nil {
			return err
		}
		written = append(written, writtenFile{path, before, after})
		return nil
	}
	for _, sha := range strings.Fields(plan.after.trust) {
		if plan.before.trusted(sha) {
			continue
		}
		if err := recordTrustedOverlay(root, sha); err != nil {
			return rollback(err)
		}
		trusted = append(trusted, sha)
	}
	if local := plan.before.tree[selectionManifest]; local != nil {
		if err := write(selectionManifest, local.Data, plan.after.tree[selectionManifest].Data); err != nil {
			return rollback(err)
		}
	}
	if err := write(book.FileBook, plan.before.raw, plan.after.raw); err != nil {
		return rollback(err)
	}
	return nil
}
