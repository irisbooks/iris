package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/creation"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/lifecycle"
)

func TestRolloverRejectsOversizedCopies(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(source, book.DirOverlayPackages), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(source, book.DirOverlayPackages, "oversized.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	err = f.Truncate(book.MaxPackageStoreFileBytes + 1)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := mergeOverlaySnapshots(source, target); err == nil {
		t.Fatal("oversized rollover copy accepted")
	}
	if _, err := os.Stat(filepath.Join(target, book.DirOverlayPackages)); !os.IsNotExist(err) {
		t.Fatal("failed preflight partially copied snapshots", err)
	}
}

func seedTestOverlay(t *testing.T, root string, pins ...string) {
	t.Helper()
	for _, pin := range pins {
		snap, err := distributionSnapshot(pin)
		if err != nil {
			t.Fatal(err)
		}
		if err = installOverlaySnapshots(root, []overlay.Snapshot{snap}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOverlayInstallSelectOffAndRelocation(t *testing.T) {
	isolateCredentials(t)
	root := filepath.Join(t.TempDir(), "book")
	cfg, err := initWithRegionPackages(book.InitOptions{Path: root, Region: "JP", FiscalYear: 2026})
	if err != nil {
		t.Fatal(err)
	}
	if o, issues := resolveBookOverlay(root, cfg, nil); o == nil || len(issues) != 0 || len(o.CompletionMetadata()) == 0 {
		t.Fatalf("new Book selection: %v %v", o, issues)
	}
	before, _ := os.ReadFile(filepath.Join(root, book.FileBook))
	if code := cmdOverlaySelect(discard(), []string{"--off", "--dry-run", root}); code != 0 {
		t.Fatal(code)
	}
	after, _ := os.ReadFile(filepath.Join(root, book.FileBook))
	if string(before) != string(after) {
		t.Fatal("preview changed config")
	}
	if code := cmdOverlaySelect(discard(), []string{"--off", root}); code != 0 {
		t.Fatal(code)
	}
	cfg = readBookConfig(t, root)
	if o, issues := resolveBookOverlay(root, cfg, nil); o != nil || len(issues) != 0 {
		t.Fatal("off resolved optional behavior", o, issues)
	}
	newRoot := root + "-moved"
	if err = os.Rename(root, newRoot); err != nil {
		t.Fatal(err)
	}
	t.Setenv(overlaysDirEnv, t.TempDir())
	if code := cmdOverlaySelect(discard(), []string{"--pin", overlay.EmbeddedDefaultPin("jp-tax-classification"), newRoot}); code != 0 {
		t.Fatal(code)
	}
	cfg = readBookConfig(t, newRoot)
	if o, issues := resolveBookOverlay(newRoot, cfg, nil); o == nil || len(issues) != 0 || len(o.CompletionMetadata()) != 0 {
		t.Fatal("relocated selection", o, issues)
	}
}

func TestSuccessorRefreshMergesSnapshotBytesWithoutChangingSelection(t *testing.T) {
	source := filepath.Join(t.TempDir(), "source")
	target := filepath.Join(t.TempDir(), "target")
	if _, err := initWithRegionPackages(book.InitOptions{Path: source, Region: "JP", FiscalYear: 2026}); err != nil {
		t.Fatal(err)
	}
	if _, err := creation.InitBook(book.InitOptions{Path: target, Region: "US", FiscalYear: 2027}); err != nil {
		t.Fatal(err)
	}
	// JP function snapshots are retained without activating them in the US successor.
	before, err := os.ReadFile(filepath.Join(target, book.FileBook))
	if err != nil {
		t.Fatal(err)
	}
	if err = mergeOverlaySnapshots(source, target); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(target, book.FileBook))
	if string(before) != string(after) {
		t.Fatal("refresh replaced successor selection")
	}
	if _, err = bookOverlaySource(target).Read(overlay.EmbeddedDefaultPin("jp-small-asset-deduction")); err != nil {
		t.Fatal("historical dependency not carried", err)
	}
	if o, issues := resolveBookOverlay(target, readBookConfig(t, target), nil); o == nil || len(issues) != 0 || strings.Join(o.Pins(), ",") != strings.Join(sortedPins(creation.CommonPins()), ",") {
		t.Fatal("retained JP package activated itself", o, issues)
	}
	file := filepath.Join(target, book.DirOverlayPackages, overlay.EmbeddedDefaultPin("jp-small-asset-deduction")+".tar.gz")
	if err = os.WriteFile(file, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err = mergeOverlaySnapshots(source, target); err == nil {
		t.Fatal("refresh replaced conflicting retained bytes")
	}
}

func TestSuccessorSnapshotMergePreflightsCombinedStore(t *testing.T) {
	source := filepath.Join(t.TempDir(), "source")
	target := filepath.Join(t.TempDir(), "successor")
	if _, err := initWithRegionPackages(book.InitOptions{Path: source, Region: "JP", FiscalYear: 2026}); err != nil {
		t.Fatal(err)
	}
	if _, err := creation.InitBook(book.InitOptions{Path: target, Region: "US", FiscalYear: 2027}); err != nil {
		t.Fatal(err)
	}
	fillPackageStore(t, target)
	before := receiptSourceSnapshot(t, target)
	if err := mergeOverlaySnapshots(source, target); err == nil || !strings.Contains(err.Error(), "budget") {
		t.Fatal("rollover exceeded the combined successor store budget", err)
	}
	after := receiptSourceSnapshot(t, target)
	if len(before) != len(after) {
		t.Fatal("failed rollover published partial replay dependencies")
	}
	for path, raw := range before {
		if after[path] != raw {
			t.Fatal("failed rollover changed successor source", path)
		}
	}
}

func TestPersonalPresetRolloverRetainsActualPolicyNotesAndOfflineSources(t *testing.T) {
	isolateCredentials(t)
	source, target := filepath.Join(t.TempDir(), "personal"), filepath.Join(t.TempDir(), "successor")
	cfg, err := creation.InitBook(book.InitOptions{Path: source, Region: "JP", Language: "en", Preset: "personal", FiscalYear: 2026})
	if err != nil {
		t.Fatal(err)
	}
	// Retain an explicitly installed, inactive function outside the personal preset.
	seedTestOverlay(t, source, overlay.EmbeddedDefaultPin("jp-small-asset-deduction"))
	ownerFiles := map[string][]byte{
		book.FileAgents:    []byte("# Owner contract\n\nReview all journals; retain the household rules.\n"),
		book.FileDecisions: []byte("# Decisions\n\nUse the owner's explicit account mappings.\n"),
		book.FileWorkflow:  []byte("# Workflow\n\nMonthly statement review.\n"),
	}
	for path, raw := range ownerFiles {
		if err := os.WriteFile(filepath.Join(source, path), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(overlaysDirEnv, t.TempDir())
	if err := scaffoldNextBook(source, target, 2027, nextBookOptions{local: true}); err != nil {
		t.Fatal(err)
	}
	next := readBookConfig(t, target)
	if next.FiscalYear != 2027 || next.BookID == cfg.BookID || strings.Join(next.Overlays, ",") != strings.Join(cfg.Overlays, ",") {
		t.Fatal("rollover reapplied a preset or changed selection", next)
	}
	for path, raw := range ownerFiles {
		stored, err := os.ReadFile(filepath.Join(target, path))
		if err != nil || !bytes.Equal(raw, stored) {
			t.Fatal("owner policy/notes changed", path, err)
		}
	}
	if next.Extra["creation"].(map[string]any)["preset"] != "personal" {
		t.Fatal("creation provenance changed")
	}
	if _, err := bookOverlaySource(target).Read(overlay.EmbeddedDefaultPin("jp-small-asset-deduction")); err != nil {
		t.Fatal("retained historical source missing", err)
	}
	if o, issues := resolveBookOverlay(target, next, nil); o == nil || len(issues) != 0 || strings.Join(o.Pins(), ",") != strings.Join(sortedPins(creation.CommonPins()), ",") {
		t.Fatal("cache-free successor behavior changed", o, issues)
	}
}

// fillPackageStore adds empty files to the book's package store until it
// holds as many as it may.
func fillPackageStore(t *testing.T, root string) {
	t.Helper()
	existing, err := lifecycle.StoreHashes(root)
	if err != nil {
		t.Fatal(err)
	}
	var files []book.SeedFile
	for i := len(existing); i < book.MaxPackageStoreFiles; i++ {
		files = append(files, book.SeedFile{Path: fmt.Sprintf("%s/limit/%04d.bin", book.DirOverlayPackages, i)})
	}
	if err := lifecycle.Retain(root, files); err != nil {
		t.Fatal(err)
	}
}

func sortedPins(pins []string) []string {
	out := append([]string{}, pins...)
	sort.Strings(out)
	return out
}
