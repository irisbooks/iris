package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/overlay"
)

// TestOverlayDirTest_PublishedOverlay pins `iris overlay test --dir`: the
// JP overlay's suites run from a plain directory, outside any book, and
// every case passes (the same gate TestGolden applies to the embedded
// copy — the public overlays repo's CI depends on it).
func TestOverlayDirTest_PublishedOverlay(t *testing.T) {
	results, err := overlayDirTestResults(filepath.Join("..", "..", "overlays", overlay.Embedded()["jp-small-asset-deduction"].Pin()))
	if err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 {
		t.Fatal("no cases ran")
	}
	for _, r := range results {
		if !strings.HasPrefix(r.Layer, "jp-small-asset-deduction@") {
			t.Errorf("layer = %q, want the overlay pin", r.Layer)
		}
		if !r.Passed() {
			t.Errorf("%s/%s: %v", r.Suite, r.Name, r.Failures)
		}
	}
}

// TestOverlayDirTest_NoCases pins that an overlay directory without
// golden cases is an error — a published overlay must carry its tests.
func TestOverlayDirTest_NoCases(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "xx")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "id: xx\nversion: 2026.01.1\nrequires_bindings: 1\n"
	if err := os.WriteFile(filepath.Join(dir, "overlay.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := overlayDirTestResults(dir)
	if err == nil || !strings.Contains(err.Error(), "no golden cases") {
		t.Fatalf("err = %v, want a no-golden-cases error", err)
	}
}
