package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/overlaytest"
	"gopkg.in/yaml.v3"
)

func upgradeReviewSnapshot(t *testing.T, key *overlaytest.Key, version, expression string, expected int, requires string) overlay.Snapshot {
	t.Helper()
	dir := t.TempDir()
	mustMkdir(t, filepath.Join(dir, "review", "recipes"))
	mustMkdir(t, filepath.Join(dir, "review", "tests"))
	manifest := "id: review\nversion: '" + version + "'\nregion: JP\nrequires_bindings: 5\n"
	if requires != "" {
		manifest += "requires_overlays: " + requires + "\n"
	}
	mustWrite(t, filepath.Join(dir, "review", "overlay.yaml"), manifest)
	mustWrite(t, filepath.Join(dir, "review", "functions.yaml"), "functions:\n- name: transform\n  params: [{name: amount, type: int}]\n  returns: int\n  expr: \""+expression+"\"\n")
	recipe := "id: sum\noutput: figures\ndescription: {en: Explicit synthetic upgrade fixture.}\nparams:\n- {name: amount, type: int}\n- {name: from, type: string}\n- {name: to, type: string}\nresult: \"{'confirmed': transform(amount)}\"\n"
	mustWrite(t, filepath.Join(dir, "review", "recipes", "sum.yaml"), recipe)
	mustWrite(t, filepath.Join(dir, "review", "tests", "sum.yaml"), fmt.Sprintf("cases:\n- name: exact-result\n  recipe: {id: review.sum, params: {amount: 10, from: '2026-01-01', to: '2026-12-31'}}\n  figures: {confirmed: %d}\n", expected))
	var bundle bytes.Buffer
	if err := overlay.WriteBundle(&bundle, os.DirFS(dir), "review"); err != nil {
		t.Fatal(err)
	}
	pin := "review@" + version
	snapshot, err := overlay.SignedSnapshot(bundle.Bytes(), key.SignBundle(bundle.Bytes(), pin), pin, key.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func cacheUpgradeReview(t *testing.T, snapshot overlay.Snapshot) {
	t.Helper()
	mustWrite(t, filepath.Join(os.Getenv(overlaysDirEnv), overlay.BundleName(snapshot.Pin)), string(snapshot.Bundle))
	mustWrite(t, filepath.Join(os.Getenv(overlaysDirEnv), overlay.BundleName(snapshot.Pin)+".minisig"), string(snapshot.Signature))
}

func upgradeReviewBook(t *testing.T, local, plural bool) (string, *overlaytest.Key) {
	t.Helper()
	isolateCredentials(t)
	key := overlaytest.NewKey()
	old := overlayReleaseKey
	overlayReleaseKey = key.PublicKey()
	t.Cleanup(func() { overlayReleaseKey = old })
	t.Setenv(overlaysDirEnv, t.TempDir())
	t.Setenv(overlaysAPIEnv, "https://no-discovery.invalid/releases")
	t.Setenv(overlaysURLEnv, "https://no-download.invalid/releases")
	first := upgradeReviewSnapshot(t, key, "1", "amount", 10, "")
	files, err := first.Files()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "review-book")
	opts := book.InitOptions{Path: root, Region: "JP", Language: "en", FiscalYear: 2026, Overlay: "review@1", SnapshotFiles: files}
	if plural {
		opts.Overlay, opts.Overlays = "", []string{"review@1"}
	}
	if _, err := book.InitBook(opts); err != nil {
		t.Fatal(err)
	}
	cacheUpgradeReview(t, upgradeReviewSnapshot(t, key, "2", "amount + 1", 11, ""))
	params := map[string]any{"amount": int64(10), "from": "2026-01-01", "to": "2026-12-31"}
	parent, err := bookOverlaySource(root).Lookup("review@1")
	if err != nil {
		t.Fatal(err)
	}
	result, err := parent.RunRecipe("review.sum", params, overlay.RunContext{Book: readBookConfig(t, root)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeFilingResult(root, readBookConfig(t, root), "filings/published.md", result); err != nil {
		t.Fatal(err)
	}
	if local {
		mustMkdir(t, filepath.Join(root, book.DirOverlays, "recipes"))
		mustWrite(t, filepath.Join(root, selectionManifest), "id: owner\nextends: review@1 # Original parent\n")
		mustWrite(t, filepath.Join(root, book.DirOverlays, "recipes", "sum.yaml"), "id: review.sum\noutput: figures\ndescription: {en: Explicit synthetic upgrade fixture.}\nparams:\n- {name: amount, type: int}\n- {name: from, type: string}\n- {name: to, type: string}\nresult: \"{'confirmed': review.transform(amount) * 2}\"\n")
		merged, err := overlay.LoadBookLayer(os.DirFS(root), book.DirOverlays, parent)
		if err != nil {
			t.Fatal(err)
		}
		if err := recordTrustedOverlay(root, merged.BookSHA); err != nil {
			t.Fatal(err)
		}
		result, err := merged.RunRecipe("review.sum", params, overlay.RunContext{Book: readBookConfig(t, root)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writeFilingResult(root, readBookConfig(t, root), "filings/local.md", result); err != nil {
			t.Fatal(err)
		}
	}
	return root, key
}

func TestOverlayUpgradeRefusesStaleBookAndChangedDistribution(t *testing.T) {
	for _, kind := range []string{"config", "result", "trust", "membership", "distribution"} {
		t.Run(kind, func(t *testing.T) {
			root, key := upgradeReviewBook(t, true, true)
			plan, err := prepareOverlayUpgrade(root, "review@2")
			if err != nil {
				t.Fatal(err)
			}
			if kind == "distribution" {
				cacheUpgradeReview(t, upgradeReviewSnapshot(t, key, "2", "amount + 5", 15, ""))
			} else if kind == "trust" {
				if err := recordTrustedOverlay(root, "intervening"); err != nil {
					t.Fatal(err)
				}
			} else {
				rel := map[string]string{"config": book.FileBook, "result": "filings/published.md", "membership": "filings/new.md"}[kind]
				raw, _ := os.ReadFile(filepath.Join(root, rel))
				addition := "\n# Owner change.\n"
				if kind == "membership" {
					addition = "---\nsource: {overlay: review@1, recipe: review.sum}\n---\n"
				}
				mustWrite(t, filepath.Join(root, rel), string(raw)+addition)
			}
			before := receiptSourceSnapshot(t, root)
			_, err = runOverlayUpgrade(root, "review@2", false, plan.Preview.Revision)
			if err == nil || !strings.Contains(err.Error(), "preview again") {
				t.Fatal("stale reviewed upgrade applied", kind, err)
			}
			if !reflect.DeepEqual(before, receiptSourceSnapshot(t, root)) {
				t.Fatal("stale refusal changed Book sources")
			}
		})
	}
}

func TestOverlayUpgradeGoldenDependencyAndBudgetFailuresPreserveBook(t *testing.T) {
	for _, kind := range []string{"golden", "dependency", "budget"} {
		t.Run(kind, func(t *testing.T) {
			root, key := upgradeReviewBook(t, true, true)
			pin := "review@2"
			if kind == "golden" {
				cacheUpgradeReview(t, upgradeReviewSnapshot(t, key, "3", "amount + 2", 999, ""))
				pin = "review@3"
			}
			if kind == "dependency" {
				cacheUpgradeReview(t, upgradeReviewSnapshot(t, key, "4", "amount + 2", 12, "{other: ['2']}"))
				pin = "review@4"
			}
			if kind == "budget" {
				files, err := overlayDependencyHashes(root)
				if err != nil {
					t.Fatal(err)
				}
				for i := len(files); i < 1022; i++ {
					rel := fmt.Sprintf("%s/limit/%04d.bin", book.DirOverlayPackages, i)
					if err := writeImmutableSnapshot(root, rel, nil); err != nil {
						t.Fatal(err)
					}
				}
			}
			before := receiptSourceSnapshot(t, root)
			p, err := runOverlayUpgrade(root, pin, true, "")
			if kind == "budget" {
				if err == nil || !strings.Contains(err.Error(), "budget") {
					t.Fatal("combined store budget not preflighted", err)
				}
			} else if err != nil || p.CanApply || p.Compatible {
				t.Fatal("invalid candidate not explained in preview", p, err)
			}
			if kind == "golden" && (len(p.GoldenTests) != 1 || p.GoldenTests[0].Passed != 0) {
				t.Fatal("failed fixture verdict absent", p)
			}
			if kind == "dependency" && (len(p.Dependencies) != 1 || p.Dependencies[0].Satisfied || p.Dependencies[0].Requires != "other") {
				t.Fatal("missing dependency absent", p)
			}
			if _, err := runOverlayUpgrade(root, pin, false, ""); err == nil {
				t.Fatal("invalid upgrade applied")
			}
			if !reflect.DeepEqual(before, receiptSourceSnapshot(t, root)) {
				t.Fatal("failed preflight wrote Book sources")
			}
		})
	}
}

func TestOverlayUpgradeCommitFailureRollsBackOnlyProposalBytes(t *testing.T) {
	root, _ := upgradeReviewBook(t, true, false)
	plan, err := prepareOverlayUpgrade(root, "review@2")
	if err != nil {
		t.Fatal(err)
	}
	trust := trustedOverlaySHAs(root)
	ownerConfig := append(append([]byte{}, plan.before.raw...), []byte("\n# Intervening owner config.\n")...)
	mustWrite(t, filepath.Join(root, book.FileBook), string(ownerConfig))
	if err := commitOverlayUpgrade(root, plan); err == nil {
		t.Fatal("late config collision was ignored")
	}
	if got, _ := os.ReadFile(filepath.Join(root, selectionManifest)); !bytes.Equal(got, plan.before.tree[selectionManifest].Data) {
		t.Fatal("local parents not restored")
	}
	if got := trustedOverlaySHAs(root); got != trust {
		t.Fatal("partial trust not restored")
	}
	if got, _ := os.ReadFile(filepath.Join(root, book.FileBook)); !bytes.Equal(got, ownerConfig) {
		t.Fatal("rollback overwrote owner config")
	}
	ownerManifest := append(append([]byte{}, plan.after.tree[selectionManifest].Data...), []byte("# Owner manifest change.\n")...)
	mustWrite(t, filepath.Join(root, selectionManifest), string(ownerManifest))
	if err := writeSelectionFile(root, selectionManifest, plan.after.tree[selectionManifest].Data, plan.before.tree[selectionManifest].Data); err == nil {
		t.Fatal("rollback compare-and-replace overwrote intervening manifest")
	}
	if got, _ := os.ReadFile(filepath.Join(root, selectionManifest)); !bytes.Equal(got, ownerManifest) {
		t.Fatal("intervening manifest lost")
	}
}

func TestOverlayUpgradeYAMLAliasesAndUntrustedLayer(t *testing.T) {
	for _, kind := range []string{"flow", "config-alias", "manifest-alias", "untrusted"} {
		t.Run(kind, func(t *testing.T) {
			root, _ := upgradeReviewBook(t, true, false)
			path := filepath.Join(root, book.FileBook)
			raw, _ := os.ReadFile(path)
			switch kind {
			case "flow":
				var node yaml.Node
				if err := yaml.Unmarshal(raw, &node); err != nil {
					t.Fatal(err)
				}
				node.Content[0].Style = yaml.FlowStyle
				raw, _ = yaml.Marshal(&node)
				mustWrite(t, path, string(raw))
			case "config-alias":
				raw = bytes.Replace(raw, []byte("overlay: review@1"), []byte("overlay: &selected review@1"), 1)
				raw = append(raw, []byte("owner_note: *selected\n")...)
				mustWrite(t, path, string(raw))
			case "manifest-alias":
				mustWrite(t, filepath.Join(root, selectionManifest), "id: owner\nextends: &selected review@1\nowner_note: *selected\n")
			case "untrusted":
				forgetBookTrust(t, root)
			}
			before := receiptSourceSnapshot(t, root)
			p, err := runOverlayUpgrade(root, "review@2", true, "")
			if strings.HasSuffix(kind, "alias") {
				if err == nil {
					t.Fatal("shared-alias rewrite accepted", p)
				}
			} else if err != nil || !p.CanApply {
				t.Fatal(p, err)
			}
			if kind == "untrusted" && (p.LocalTrustedAfter || p.LocalEnabledAfter) {
				t.Fatal("upgrade granted trust to an untrusted layer", p)
			}
			if !reflect.DeepEqual(before, receiptSourceSnapshot(t, root)) {
				t.Fatal("preview rewrote source")
			}
		})
	}
}

func TestOverlayUpgradeNewestDiscoveryNeverImplicitlyDowngrades(t *testing.T) {
	root, _ := upgradeReviewBook(t, false, false)
	if p, err := runOverlayUpgrade(root, "review@2", false, ""); err != nil || !p.Applied {
		t.Fatal(p, err)
	}
	before := receiptSourceSnapshot(t, root)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_ = jsonx.Write(w, []map[string]any{{"tag_name": "review@1"}, {"tag_name": "other@999"}})
	}))
	defer server.Close()
	t.Setenv(overlaysAPIEnv, server.URL)
	p, err := runOverlayUpgrade(root, "", false, "")
	if err != nil || p.Changed || p.Applied || !reflect.DeepEqual(p.After, []string{"review@2"}) || requests != 1 {
		t.Fatal("newest discovery downgraded or fetched another package", p, err, requests)
	}
	if !reflect.DeepEqual(before, receiptSourceSnapshot(t, root)) {
		t.Fatal("no newer release still changed Book bytes")
	}
}

func TestOverlayUpgradePreflightsWholeBookCaptureBudget(t *testing.T) {
	root, key := upgradeReviewBook(t, false, false)
	snapshot := upgradeReviewSnapshot(t, key, "2", "amount + 1", 11, "")
	for _, kind := range []string{"bytes", "files"} {
		t.Run(kind, func(t *testing.T) {
			s, err := captureOverlaySelection(root)
			if err != nil {
				t.Fatal(err)
			}
			if kind == "bytes" {
				s.totalBytes = (128 << 20) - 1
			} else {
				for i := len(s.files); i < 9999; i++ {
					s.files[fmt.Sprintf("journals/frozen-%d.md", i)] = "sha256:frozen"
				}
			}
			if _, err := buildOverlayUpgrade(root, s, []string{"review@2"}, []overlay.Snapshot{snapshot}, false); err == nil || !strings.Contains(err.Error(), "Book input budget") {
				t.Fatal("future unreadable Book was not preflighted", kind, err)
			}
		})
	}
}
