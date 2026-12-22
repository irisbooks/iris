package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookedit"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/book/booktext"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/overlaytest"
)

func preparationBook(t *testing.T) (string, string) {
	t.Helper()
	isolateCredentials(t)
	key := overlaytest.NewKey()
	old := overlayReleaseKey
	overlayReleaseKey = key.PublicKey()
	t.Cleanup(func() { overlayReleaseKey = old })
	files, err := overlay.EmbeddedSeedFiles([]string{overlay.EmbeddedDefaultPin("journal-balance")})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"tax-policy", "platform-import"} {
		var buffer bytes.Buffer
		if err := overlay.WriteBundle(&buffer, os.DirFS(filepath.Join("..", "..", "overlay", "testdata", "preparation")), id); err != nil {
			t.Fatal(err)
		}
		pin := id + "@1-dev"
		snapshot, err := overlay.SignedSnapshot(buffer.Bytes(), key.SignBundle(buffer.Bytes(), pin), pin, key.PublicKey())
		if err != nil {
			t.Fatal(err)
		}
		copies, err := snapshot.Files()
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, copies...)
	}
	root := filepath.Join(t.TempDir(), "preparation")
	if _, err := book.InitBook(book.InitOptions{Path: root, Region: "JP", Language: "en", FiscalYear: 2026, Overlays: []string{overlay.EmbeddedDefaultPin("journal-balance"), "tax-policy@1-dev", "platform-import@1-dev"}, SnapshotFiles: files, Units: []book.UnitDef{{Symbol: "ITEM", Scale: 0}}, Extra: map[string]any{"consumption_tax": map[string]any{"status": "taxable", "accounting": "tax_included", "method": "general"}}}); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(root, book.FileChart), "accounts:\n- {path: Assets:Equipment, type: asset}\n- {path: Assets:Cash, type: asset}\n")
	rel := "journals/2026-10/invoice.md"
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, rel)), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "overlay", "testdata", "preparation", "journal.md"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, rel), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(overlaysDirEnv, t.TempDir())
	return root, rel
}

// localProviderBook adds a trusted book layer whose own derivation provides a
// preparation point, so a completion fills a field naming book:<sha>.
func localProviderBook(t *testing.T) (root, rel string, cfg book.Config, sha string) {
	t.Helper()
	root, rel = preparationBook(t)
	manifest := "id: local\nextends: [" + overlay.EmbeddedDefaultPin("journal-balance") + ", tax-policy@1-dev, platform-import@1-dev]\n"
	if err := os.MkdirAll(filepath.Join(root, book.DirOverlays, "derive"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(root, book.DirOverlays, "overlay.yaml"), manifest)
	mustWrite(t, filepath.Join(root, book.DirOverlays, "derive", "classification.yaml"), `derivations:
  - id: platform-import.invoice-category
    target: line
    point: tax-policy.purchase-classification
    point_version: 1
    params: [{name: category, type: string, enum: [taxable_purchase], default: taxable_purchase}]
    when: "'line.source_tax_code' in inputs && inputs['line.source_tax_code'] == 'PF_STD'"
    expr: params.category
    message: {en: Owner-confirmed invoice classification}
`)
	cfg, err := book.ParseConfigFile(filepath.Join(root, book.FileBook))
	if err != nil {
		t.Fatal(err)
	}
	parent, _, err := overlay.ResolveChecked(cfg, bookOverlaySource(root))
	if err != nil {
		t.Fatal(err)
	}
	local, err := overlay.LoadBookLayer(os.DirFS(root), book.DirOverlays, parent)
	if err != nil {
		t.Fatal(err)
	}
	if err := recordTrustedOverlay(root, local.BookSHA); err != nil {
		t.Fatal(err)
	}
	return root, rel, cfg, local.BookSHA
}

func TestPreparationLocalProviderRetainedBeforeReferencingIt(t *testing.T) {
	root, rel, cfg, sha := localProviderBook(t)
	snapshot, err := loadAutocompleteSnapshot(root, rel, "")
	if err != nil {
		t.Fatal(err)
	}
	preview, err := snapshot.preview()
	if err != nil || preview.PreparationPlan[0].ProviderSource != "book:"+sha {
		t.Fatal("local provider provenance absent", err)
	}
	if err := applyAutocomplete(root, rel, "", preview); err != nil {
		t.Fatal(err)
	}
	if _, err := bookOverlaySource(root).Lookup("book:" + sha); err != nil {
		t.Fatal("journal references local source that was not retained", err)
	}
	// Disable the active selection/layer and change today's settings. The
	// saved provider and original scalar inputs still replay from Book copies.
	config, err := os.ReadFile(filepath.Join(root, book.FileBook))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := booktext.ParseDocument(book.FileBook, config)
	if err != nil {
		t.Fatal(err)
	}
	doc, err = doc.Edit("", []byte("overlays: []\nconsumption_tax: {status: exempt, accounting: tax_excluded}\n"), doc.Hash())
	if err != nil {
		t.Fatal(err)
	}
	updated := doc.Bytes()
	if err := os.WriteFile(filepath.Join(root, book.FileBook), updated, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(root, book.DirOverlays)); err != nil {
		t.Fatal(err)
	}
	landed, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	j, err := book.ParseJournalBytes(rel, landed, 0, cfg.UnitTable())
	if err != nil {
		t.Fatal(err)
	}
	if issues := overlay.ReplayPreparedFieldsFrom(bookOverlaySource(root), j, rel); len(issues) != 0 {
		t.Fatal("disabled local source could not replay with its original parents and params", issues)
	}
	output, code := captureBoth(t, func(e *env) int { return cmdValidate(e, []string{root}) })
	if code != 0 || strings.Contains(output, string(bookmsg.PreparationReplayInvalid)) || strings.Contains(output, string(bookmsg.PreparationReplayUnavailable)) {
		t.Fatal("ordinary validation lost inactive preparation replay", code, output)
	}
}

// Posting permissions and seals govern a posted entry, so preparation fills its
// fields as it does a draft's and leaves it posted.
func TestPreparationAppliesToAPostedSource(t *testing.T) {
	root, rel := preparationBook(t)
	raw, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	posted, err := bookedit.ApproveJournalSource(rel, raw, book.HashBytes(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, rel), posted, 0o644); err != nil {
		t.Fatal(err)
	}
	snapshot, err := loadAutocompleteSnapshot(root, rel, "")
	if err != nil {
		t.Fatal(err)
	}
	preview, err := snapshot.preview()
	if err != nil || !preview.Changed || len(preview.PreparationTrace) == 0 {
		t.Fatal("preparation refused a posted source", err)
	}
	if current, _ := os.ReadFile(filepath.Join(root, rel)); !bytes.Equal(current, posted) {
		t.Fatal("preview wrote source")
	}
	if err := applyAutocomplete(root, rel, "", preview); err != nil {
		t.Fatal(err)
	}
	landed, _ := os.ReadFile(filepath.Join(root, rel))
	if string(landed) != preview.Proposal || !strings.Contains(preview.Proposal, "status: posted") || !strings.Contains(preview.Proposal, "category: taxable_purchase") {
		t.Fatal(string(landed))
	}
}
