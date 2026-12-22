package main

import (
	jsonv2 "encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/creation"
	"github.com/irisbooks/iris/overlay"
)

func TestFilingJournalPathContractsAndLegacyReplay(t *testing.T) {
	isolateCredentials(t)
	root := filepath.Join(t.TempDir(), "original")
	if _, err := creation.InitBook(book.InitOptions{Path: root, Region: "JP", Language: "en", Preset: "personal", FiscalYear: 2026}); err != nil {
		t.Fatal(err)
	}
	balance := overlay.EmbeddedDefaultPin("journal-balance")
	if out, code := captureBoth(t, func(e *env) int {
		return cmdOverlaySelect(e, []string{"--pin", balance, "--json", root})
	}); code != 0 {
		t.Fatal(out)
	}
	for _, dir := range []string{"config/overlays/recipes", "journals/2026-05"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(t, filepath.Join(root, "config/overlays/overlay.yaml"), "id: owner\nextends: ["+balance+"]\nrequires_bindings: 6\n")
	mustWrite(t, filepath.Join(root, "config/overlays/recipes/paths.yaml"), `id: paths
output: figures
description: {en: Fixture ledger path replay., ja: 台帳パスの再現確認。}
params:
  - {name: from, type: string, doc: Period start.}
  - {name: to, type: string, doc: Period end.}
let:
  snapshot: ledger_snapshot_v1(journals, date(from), date(to))
result: "{'source': snapshot.entries[0].path, 'inputs_sha256': snapshot.inputs_sha256}"
`)
	if out, code := captureBoth(t, func(e *env) int { return cmdOverlayTrust(e, []string{root}) }); code != 0 {
		t.Fatal("trust", code, out)
	}
	rel := "journals/2026-05/source.md"
	original := "---\nschema_version: 1\ndate: 2026-05-01\nstatus: posted\nlines:\n- {account: 'Assets:Cash', debit: 100}\n- {account: 'Income:Other', credit: 100}\n---\nOriginal source.\n"
	mustWrite(t, filepath.Join(root, rel), original)
	cfg, ov, err := recipeOverlay(root)
	if err != nil {
		t.Fatal(err)
	}
	journals, err := loadAllJournals(root)
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]any{"from": "2026-01-01", "to": "2026-12-31"}
	// Reproduce the pre-fix host contract, including its original absolute paths.
	legacy, err := ov.RunRecipe("book.paths", params, overlay.RunContext{Book: cfg, Journals: journals})
	if err != nil {
		t.Fatal(err)
	}
	if legacy.Source.JournalPaths != "" || !filepath.IsAbs(legacy.Figures["source"].(string)) {
		t.Fatal(legacy)
	}
	if _, err := recordRecipeResult(root, cfg, "filings/legacy.md", legacy); err != nil {
		t.Fatal(err)
	}
	legacyBytes, err := os.ReadFile(filepath.Join(root, "filings/legacy.md"))
	if err != nil {
		t.Fatal(err)
	}
	current, err := runBookRecipe(root, cfg, ov, "book.paths", params)
	if err != nil {
		t.Fatal(err)
	}
	if current.Source.JournalPaths != book.JournalPathsBookRelativeV1 || current.Figures["source"] != rel {
		t.Fatal(current)
	}
	if journals[0].FilePath != filepath.Join(root, rel) {
		t.Fatal("recipe mutated another caller's ledger")
	}
	if _, err := recordRecipeResult(root, cfg, "filings/current.md", current); err != nil {
		t.Fatal(err)
	}
	validate := func(want int) string {
		t.Helper()
		out, code := captureBoth(t, func(e *env) int { return cmdValidate(e, []string{"--json", root}) })
		if code != want {
			t.Fatalf("validate exit %d, want %d: %s", code, want, out)
		}
		return out
	}
	validate(0)
	if raw, _ := os.ReadFile(filepath.Join(root, "filings/legacy.md")); string(raw) != string(legacyBytes) {
		t.Fatal("replay rewrote legacy provenance")
	}
	currentPath := filepath.Join(root, "filings/current.md")
	currentBytes, _ := os.ReadFile(currentPath)
	mustWrite(t, currentPath, strings.Replace(string(currentBytes), "book-relative-v1", "unknown-path-contract", 1))
	if out := validate(1); !strings.Contains(out, "unsupported recorded journal path contract") {
		t.Fatal(out)
	}
	mustWrite(t, currentPath, string(currentBytes))
	mustWrite(t, filepath.Join(root, rel), original+"Changed evidence.\n")
	if out := validate(1); !strings.Contains(out, "overlay.replay-mismatch") {
		t.Fatal(out)
	}
	mustWrite(t, filepath.Join(root, rel), original)
	validate(0)
	moved := filepath.Join(t.TempDir(), "relocated")
	if err := os.Rename(root, moved); err != nil {
		t.Fatal(err)
	}
	root = moved
	// Trust is keyed by the folder's location, so the moved book asks again.
	if out, code := captureBoth(t, func(e *env) int { return cmdOverlayTrust(e, []string{root}) }); code != 0 {
		t.Fatal("trust after move", code, out)
	}
	// New relative provenance travels; old absolute provenance is never silently
	// reinterpreted or accepted after a move. Its original files remain intact.
	out := validate(1)
	var report struct {
		Issues []struct {
			File string `json:"file"`
			Code string `json:"code"`
		} `json:"issues"`
	}
	if err := jsonv2.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err, out)
	}
	if len(report.Issues) != 1 || report.Issues[0].File != "filings/legacy.md" || report.Issues[0].Code != "overlay.replay-mismatch" {
		t.Fatal(out)
	}
	if err := os.Rename(filepath.Join(root, "filings/legacy.md"), filepath.Join(t.TempDir(), "legacy.md")); err != nil {
		t.Fatal(err)
	}
	validate(0)
}
