package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/overlaytest"
)

func TestOverlaySelectionDoesNotExecuteRecordedRecipes(t *testing.T) {
	_, root := equipmentContextBook(t)
	// Init creates a local identity marker. Remove only this temporary Book's
	// runtime directory to prove that preview does not create it anew.
	if err := os.RemoveAll(filepath.Join(root, book.DirIris)); err != nil {
		t.Fatal(err)
	}
	asset := "assets/2026/laptop.md"
	raw, err := os.ReadFile(filepath.Join(root, asset))
	if err != nil {
		t.Fatal(err)
	}
	raw = selectionTestEdit(t, asset, raw, "schedule_source: {overlay: 'jp@2026.10.1-dev', recipe: missing.recipe, bindings: 999, params: {cost: nonsense}}\n")
	mustWrite(t, filepath.Join(root, asset), string(raw))
	mustMkdir(t, filepath.Join(root, "filings"))
	mustWrite(t, filepath.Join(root, "filings", "recorded.md"), "---\nsource: {overlay: 'jp@2026.10.1-dev', recipe: missing.recipe}\n---\nOwner retained result.\n")
	before := receiptSourceSnapshot(t, root)
	p, err := previewOverlaySelection(root, nil)
	if err != nil || !p.CanApply || len(p.AffectedResults) != 2 || p.ReplayEvaluated {
		t.Fatal("preview tried to validate historical recipe inputs", p, err)
	}
	if !reflect.DeepEqual(before, receiptSourceSnapshot(t, root)) {
		t.Fatal("preview modified retained output")
	}
	if _, err := os.Stat(filepath.Join(root, book.DirIris)); !os.IsNotExist(err) {
		t.Fatal("preview created runtime state", err)
	}
}

func TestOverlaySelectionLocalRetentionOriginalParents(t *testing.T) {
	_, root := equipmentContextBook(t)
	pin := "jp@2026.10.1-dev"
	mustMkdir(t, filepath.Join(root, book.DirOverlays))
	manifest := "id: house\nextends: " + pin + "\n"
	mustWrite(t, filepath.Join(root, book.DirOverlays, "overlay.yaml"), manifest)
	sha, _, err := overlay.RetainBookLayer(os.DirFS(root), overlay.LayerParents(readBookConfig(t, root)))
	if err != nil {
		t.Fatal(err)
	}
	if err := recordTrustedOverlay(root, sha); err != nil {
		t.Fatal(err)
	}
	asset := "assets/2026/laptop.md"
	raw, _ := os.ReadFile(filepath.Join(root, asset))
	raw = selectionTestEdit(t, asset, raw, "schedule_source: {overlay: 'book:"+sha+"', recipe: house.saved}\n")
	mustWrite(t, filepath.Join(root, asset), string(raw))
	p, err := previewOverlaySelection(root, nil)
	if err != nil || !p.CanApply || !p.LocalEnabledBefore || p.LocalEnabledAfter || len(p.AffectedResults) != 1 {
		t.Fatal(p, err)
	}
	source := p.AffectedResults[0].Sources[0]
	if source.State != "will-retain" || source.Trusted == nil || !*source.Trusted || len(source.Parents) != 1 || source.Parents[0].Identity != pin || source.Parents[0].State != "retained" {
		t.Fatal("original parent impact absent", source)
	}
	if _, err := applyOverlaySelection(root, nil, p.Revision); err != nil {
		t.Fatal(err)
	}
	retained := filepath.Join(root, book.DirOverlayPackages, "local", sha, book.DirOverlays, "overlay.yaml")
	got, err := os.ReadFile(retained)
	if err != nil || string(got) != manifest {
		t.Fatal("local history changed original extends", err)
	}
	if _, err := bookOverlaySource(root).Lookup("book:" + sha); err != nil {
		t.Fatal("inactive retained local source cannot replay", err)
	}
}

func TestOverlaySelectionRefusesAmbiguousYAMLAndSymlinks(t *testing.T) {
	for _, kind := range []string{"merge", "shared-anchor", "symlink", "named-view"} {
		t.Run(kind, func(t *testing.T) {
			root, _ := preparationBook(t)
			path := filepath.Join(root, book.FileBook)
			raw, _ := os.ReadFile(path)
			switch kind {
			case "merge":
				raw, _ = removeTopLevelKey(raw, "overlays")
				raw = append(raw, []byte("\n<<: {overlay: tax-policy@1-dev}\n")...)
			case "shared-anchor":
				raw, _ = removeTopLevelKey(raw, "overlays")
				raw = append(raw, []byte("\noverlays: &selected [tax-policy@1-dev, platform-import@1-dev]\nowner_note: *selected\n")...)
			case "symlink":
				other := filepath.Join(t.TempDir(), "book.yaml")
				mustWrite(t, other, string(raw))
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(other, path); err != nil {
					t.Fatal(err)
				}
			case "named-view":
				raw = append(raw, []byte("\nviews: [{view: default}]\n")...)
			}
			if kind != "symlink" {
				mustWrite(t, path, string(raw))
			}
			p, err := previewOverlaySelection(root, nil)
			if err == nil && p.CanApply {
				t.Fatal("unsupported source rewrite accepted", kind, p)
			}
			if _, err := applyOverlaySelection(root, nil, ""); err == nil {
				t.Fatal("unsupported source applied", kind)
			}
			got, _ := os.ReadFile(path)
			if !bytes.Equal(raw, got) {
				t.Fatal("refusal changed config")
			}
		})
	}
}

func selectionTestEdit(t *testing.T, path string, raw []byte, patch string) []byte {
	t.Helper()
	doc, err := booktext.ParseDocument(path, raw)
	if err != nil {
		t.Fatal(err)
	}
	doc, err = doc.Edit("", []byte(patch), doc.Hash())
	if err != nil {
		t.Fatal(err)
	}
	raw = doc.Bytes()
	return raw
}

func TestOverlaySelectionRejectsDependencyVersionsAndCycles(t *testing.T) {
	root, _ := preparationBook(t)
	key := overlaytest.NewKey()
	old := overlayReleaseKey
	overlayReleaseKey = key.PublicKey()
	t.Cleanup(func() { overlayReleaseKey = old })
	dir := t.TempDir()
	for _, fixture := range []struct{ id, version, requires string }{
		{"consumer", "1", "{provider: ['2']}"}, {"provider", "1", "{}"}, {"provider", "2", "{}"},
		{"cycle-a", "1", "{cycle-b: ['1']}"}, {"cycle-b", "1", "{cycle-a: ['1']}"},
	} {
		mustMkdir(t, filepath.Join(dir, fixture.id))
		mustWrite(t, filepath.Join(dir, fixture.id, "overlay.yaml"), "id: "+fixture.id+"\nversion: '"+fixture.version+"'\nrequires_bindings: 5\nrequires_overlays: "+fixture.requires+"\n")
		var buffer bytes.Buffer
		if err := overlay.WriteBundle(&buffer, os.DirFS(dir), fixture.id); err != nil {
			t.Fatal(err)
		}
		pin := fixture.id + "@" + fixture.version
		snapshot, err := overlay.SignedSnapshot(buffer.Bytes(), key.SignBundle(buffer.Bytes(), pin), pin, key.PublicKey())
		if err != nil {
			t.Fatal(err)
		}
		if err := installOverlaySnapshots(root, []overlay.Snapshot{snapshot}); err != nil {
			t.Fatal(err)
		}
	}
	for _, pins := range [][]string{{"consumer@1", "provider@1"}, {"cycle-a@1", "cycle-b@1"}, {"provider@1", "provider@2"}} {
		p, err := previewOverlaySelection(root, pins)
		if err != nil || p.CanApply || p.Compatible {
			t.Fatal("incompatible set accepted", pins, p, err)
		}
		if _, err := applyOverlaySelection(root, pins, p.Revision); err == nil {
			t.Fatal("incompatible selection applied", pins)
		}
	}
	p, err := previewOverlaySelection(root, []string{"consumer@1", "provider@2"})
	if err != nil || !p.CanApply || len(p.Dependencies) != 1 || !p.Dependencies[0].Satisfied {
		t.Fatal("explicit compatible dependency refused", p, err)
	}
}

func TestOverlaySelectionNoopAndOffDoNotChooseByRegion(t *testing.T) {
	_, root := equipmentContextBook(t)
	before := receiptSourceSnapshot(t, root)
	p, err := previewOverlaySelection(root, []string{"jp@2026.10.1-dev"})
	if err != nil || p.Changed || !p.CanApply {
		t.Fatal(p, err)
	}
	if p, err := applyOverlaySelection(root, p.After, p.Revision); err != nil || p.Applied {
		t.Fatal("no-op rewrote config", p, err)
	}
	if !reflect.DeepEqual(before, receiptSourceSnapshot(t, root)) {
		t.Fatal("no-op changed source bytes")
	}
	for _, empty := range []bool{false, true} {
		raw := []byte(before[book.FileBook])
		raw, err = removeTopLevelKey(raw, "overlay")
		if err != nil {
			t.Fatal(err)
		}
		if empty {
			raw = append(raw, []byte("\noverlays: []\n")...)
		}
		mustWrite(t, filepath.Join(root, book.FileBook), string(raw))
		before := receiptSourceSnapshot(t, root)
		p, err := previewOverlaySelection(root, nil)
		if err != nil || !p.CanApply || p.Changed || len(p.Changes) != 0 || len(p.Before) != 0 || len(p.After) != 0 {
			t.Fatal("off substituted a regional/default package", p, err)
		}
		if code := cmdOverlayFetch(discard(), []string{root}); code != 0 {
			t.Fatal("off fetch failed", code)
		}
		if code := cmdOverlayUpgrade(discard(), []string{root}); code == 0 {
			t.Fatal("off upgraded an unselected regional package")
		}
		if !reflect.DeepEqual(before, receiptSourceSnapshot(t, root)) {
			t.Fatal("off operation changed source bytes")
		}
		if cfgPinOrNone(readBookConfig(t, root)) != "none" {
			t.Fatal("off display implies regional fallback")
		}
	}
}

func TestOverlaySelectionPreviewsRetentionConflictsBeforeWriting(t *testing.T) {
	_, root := equipmentContextBook(t)
	mustMkdir(t, filepath.Join(root, book.DirOverlays))
	mustWrite(t, filepath.Join(root, book.DirOverlays, "overlay.yaml"), "id: house\nextends: jp@2026.10.1-dev\n")
	_, files, err := overlay.RetainBookLayer(os.DirFS(root), overlay.LayerParents(readBookConfig(t, root)))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		mustMkdir(t, filepath.Dir(filepath.Join(root, file.Path)))
		mustWrite(t, filepath.Join(root, file.Path), "Changed retained identity.\n")
	}
	before := receiptSourceSnapshot(t, root)
	p, err := previewOverlaySelection(root, nil)
	if err != nil || p.CanApply || p.Compatible {
		t.Fatal("retention conflict hidden by preview", p, err)
	}
	if _, err := applyOverlaySelection(root, nil, p.Revision); err == nil {
		t.Fatal("retained identity replaced")
	}
	if !reflect.DeepEqual(before, receiptSourceSnapshot(t, root)) {
		t.Fatal("retention conflict changed files")
	}
}
