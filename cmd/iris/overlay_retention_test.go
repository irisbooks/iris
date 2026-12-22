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

func TestRetainedOverlayTrustRefusesMissingChangedOrExternalSources(t *testing.T) {
	for _, kind := range []string{"missing-local", "changed-local", "missing-parent", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			root, _ := upgradeReviewBook(t, true, true)
			sha, _, err := overlay.RetainBookLayer(os.DirFS(root), bookLayerParents(root))
			if err != nil {
				t.Fatal(err)
			}
			if err := retainLocalOverlay(root, "book:"+sha); err != nil {
				t.Fatal(err)
			}
			forgetBookTrust(t, root)
			retained := filepath.Join(root, book.DirOverlayPackages, "local", sha)
			switch kind {
			case "missing-local":
				if err := os.RemoveAll(retained); err != nil {
					t.Fatal(err)
				}
			case "changed-local":
				mustWrite(t, filepath.Join(retained, selectionManifest), "id: owner\nextends: review@2\n")
			case "missing-parent":
				if err := os.Remove(filepath.Join(root, book.DirOverlayPackages, "review@1.tar.gz")); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				outside := filepath.Join(t.TempDir(), "retained")
				if err := os.Rename(retained, outside); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, retained); err != nil {
					t.Fatal(err)
				}
			}
			if code := silence(t, func(e *env) int { return cmdOverlayTrust(e, []string{"--source", "book:" + sha, root}) }); code == 0 {
				t.Fatal("unverifiable retained source was trusted", kind)
			}
			if got := trustedOverlaySHAs(root); got != "" {
				t.Fatal("refused source created trust", got)
			}
		})
	}
}

func TestLocalResultRetentionRequiresTheCalculatedIdentity(t *testing.T) {
	for _, kind := range []string{"changed", "missing"} {
		t.Run(kind, func(t *testing.T) {
			root, _ := upgradeReviewBook(t, true, true)
			cfg := readBookConfig(t, root)
			active, issues := resolveBookOverlay(root, cfg, nil)
			if active == nil || len(issues) != 0 {
				t.Fatal(issues)
			}
			result, err := active.RunRecipe("review.sum", map[string]any{"amount": int64(10), "from": "2026-01-01", "to": "2026-12-31"}, overlay.RunContext{Book: cfg})
			if err != nil {
				t.Fatal(err)
			}
			if kind == "missing" {
				if err := os.RemoveAll(filepath.Join(root, book.DirOverlays)); err != nil {
					t.Fatal(err)
				}
			} else {
				mustWrite(t, filepath.Join(root, selectionManifest), "id: changed\nextends: review@1\n")
			}
			before := receiptSourceSnapshot(t, root)
			if _, err := recordRecipeResult(root, cfg, "filings/refused.md", result); err == nil {
				t.Fatal("saved a result without retaining its calculated local identity")
			}
			if !reflect.DeepEqual(before, receiptSourceSnapshot(t, root)) {
				t.Fatal("refused result wrote a record or another source's snapshot")
			}
		})
	}
}

func TestOffSkipsProspectiveLocalLayerAndReplaysRetainedFilings(t *testing.T) {
	root, _ := upgradeReviewBook(t, true, true)
	original, err := os.ReadFile(filepath.Join(root, selectionManifest))
	if err != nil {
		t.Fatal(err)
	}
	if p, err := applyOverlaySelection(root, []string{}, ""); err != nil || !p.Applied {
		t.Fatal("could not disable prospective functions", p, err)
	}
	cfg := readBookConfig(t, root)
	active, issues := resolveBookOverlay(root, cfg, nil)
	if active != nil || len(issues) != 0 {
		t.Fatal("off attempted to load an inactive local layer", active, issues)
	}
	code := -1
	output := captureStdout(t, func(e *env) int { code = cmdValidate(e, []string{"--json", root}); return code })
	if code != 0 || strings.Contains(output, "overlay.replay-unavailable") {
		t.Fatal("off lost exact retained replay", code, output)
	}
	actual, err := os.ReadFile(filepath.Join(root, selectionManifest))
	if err != nil || !bytes.Equal(original, actual) {
		t.Fatal("off changed the local definition", err)
	}
	// A selected but unavailable parent still fails closed; only an empty
	// selection disables prospective local behavior.
	cfg.Overlays = []string{"review@missing"}
	_, issues = resolveBookOverlay(root, cfg, nil)
	hasError := false
	for _, issue := range issues {
		hasError = hasError || issue.Severity == "error"
	}
	if !hasError {
		t.Fatal("missing selected parent bypassed the trusted local policy", issues)
	}
}
