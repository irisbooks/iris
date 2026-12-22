package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
)

func TestFunctionalCatalogReviewedSelectionRetainsResultsAndRefusesMissingDependency(t *testing.T) {
	isolateCredentials(t)
	root := filepath.Join(t.TempDir(), "book")
	cfg, err := initWithRegionPackages(book.InitOptions{Path: root, Region: "JP", Language: "en", FiscalYear: 2026})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(overlaysDirEnv, t.TempDir())
	selected, issues := resolveBookOverlay(root, cfg, nil)
	if selected == nil || len(issues) != 0 {
		t.Fatal(issues)
	}
	const id = "jp-tax-filing.shouhizei-general"
	result, err := selected.RunRecipe(id, selected.Recipe(id).FillOnlyValues(map[string]any{"from": "2026-01-01", "to": "2026-12-31"}), overlay.RunContext{Book: cfg})
	if err != nil {
		t.Fatal(err)
	}
	const rel = "filings/2026/calculation.md"
	if _, err = recordRecipeResult(root, cfg, rel, result); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	// The book starts on the versions creation chose: the newest the published
	// package index lists. A version vendored but not yet published (between
	// its vendoring and its release) is newer, and the book doesn't have it.
	started := cfg.Overlays
	newest := func(id string) string {
		for _, pin := range started {
			if pid, _ := overlay.ParsePin(pin); pid == id {
				return pin
			}
		}
		t.Fatalf("the book didn't start with %s: %v", id, started)
		return ""
	}
	wanted := []string{newest("journal-balance"), newest("jp-tax-classification")}
	preview, err := previewOverlaySelection(root, wanted)
	if err != nil || !preview.CanApply || !preview.Compatible || len(preview.AffectedResults) != 1 {
		t.Fatal("independent function removal refused", preview, err)
	}
	if _, err = applyOverlaySelection(root, wanted, preview.Revision); err != nil {
		t.Fatal(err)
	}
	cfg = readBookConfig(t, root)
	if !reflect.DeepEqual(sortedPins(cfg.Overlays), sortedPins(wanted)) {
		t.Fatal("selection cascaded", cfg.Overlays)
	}
	selected, issues = resolveBookOverlay(root, cfg, nil)
	// jp-tax-classification keeps its own category suggestion; jp-tax-amount's is gone.
	if selected == nil || len(issues) != 0 || len(selected.Completions) != 1 || len(selected.Derivations) != 1 || selected.Derivations[0].ID != "tax.category-default" || len(selected.Recipes) != 0 || len(selected.Rules) == 0 {
		t.Fatal("removed behavior still active", selected, issues)
	}
	for _, pin := range []string{newest("inventory-disposal"), newest("jp-tax-amount"), newest("jp-tax-filing")} {
		if _, err := bookOverlaySource(root).Read(pin); err != nil {
			t.Fatal("deactivation deleted a retained source", pin, err)
		}
	}
	stored, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil || !bytes.Equal(stored, original) {
		t.Fatal("recorded result rewritten", err)
	}
	filing, err := book.ParseFilingBytes(rel, stored)
	if err != nil {
		t.Fatal(err)
	}
	if issues := overlay.ReplayFilingFrom(bookOverlaySource(root), cfg, filing, rel, nil); len(issues) != 0 {
		t.Fatal("disabled filing no longer replays", issues)
	}
	before, err := os.ReadFile(filepath.Join(root, book.FileBook))
	if err != nil {
		t.Fatal(err)
	}
	invalid, err := previewOverlaySelection(root, []string{newest("jp-tax-amount")})
	if err != nil || invalid.Compatible || invalid.CanApply {
		t.Fatal("missing dependency accepted", invalid, err)
	}
	if _, err = applyOverlaySelection(root, invalid.After, invalid.Revision); err == nil {
		t.Fatal("dependency implicitly enabled")
	}
	after, err := os.ReadFile(filepath.Join(root, book.FileBook))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("rejected selection changed config", err)
	}
	off, err := previewOverlaySelection(root, []string{})
	if err != nil || !off.CanApply {
		t.Fatal(off, err)
	}
	if _, err = applyOverlaySelection(root, off.After, off.Revision); err != nil {
		t.Fatal(err)
	}
	// Core double-entry validation stays active when every optional function is off.
	mustWrite(t, filepath.Join(root, book.FileChart), "accounts:\n- {path: Assets:Cash, type: asset}\n- {path: Income:Sales, type: income}\n")
	mustMkdir(t, filepath.Join(root, "journals", "2026-10"))
	mustWrite(t, filepath.Join(root, "journals", "2026-10", "unbalanced.md"), "---\nschema_version: 1\ndate: 2026-10-01\nstatus: posted\nlines:\n- {account: Assets:Cash, debit: 100}\n- {account: Income:Sales, credit: 90}\n---\n")
	code := -1
	output := captureStdout(t, func(e *env) int { code = cmdValidate(e, []string{"--json", root}); return code })
	if code == 0 || !strings.Contains(output, "line.imbalance") {
		t.Fatal("off disabled native double-entry checks", code, output)
	}
}
