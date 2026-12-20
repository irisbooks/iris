package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/overlaytest"
	"gopkg.in/yaml.v3"
)

func equipmentContextBook(t *testing.T) (string, string) {
	t.Helper()
	isolateCredentials(t)
	key := overlaytest.NewKey()
	old := overlayReleaseKey
	overlayReleaseKey = key.PublicKey()
	t.Cleanup(func() { overlayReleaseKey = old })
	var bundle bytes.Buffer
	if err := overlay.WriteBundle(&bundle, os.DirFS(filepath.Join("..", "..", "overlay", "testdata", "equipment")), "jp"); err != nil {
		t.Fatal(err)
	}
	pin := "jp@2026.10.1-dev"
	snap, err := overlay.SignedSnapshot(bundle.Bytes(), key.SignBundle(bundle.Bytes(), pin), pin, key.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	files, err := snap.Files()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := filepath.Join(root, "equipment")
	if _, err = book.InitBook(book.InitOptions{Path: path, Region: "JP", Language: "en", FiscalYear: 2026, Overlay: pin, SnapshotFiles: files}); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(path, book.FileChart), "accounts:\n- {path: Assets:Equipment, type: asset}\n- {path: Expenses:Depreciation, type: expense}\n- {path: Assets:AccumulatedDepreciation, type: asset}\n")
	o, issues := resolveBookOverlay(path, readBookConfig(t, path), false)
	if o == nil || len(issues) != 0 {
		t.Fatalf("fixture source: %v %v", o, issues)
	}
	raw, err := o.ReadTaskExample("jp.equipment", "tests/equipment.yaml#expensed-invalid-life")
	if err != nil {
		t.Fatal(err)
	}
	var example struct {
		Case struct {
			Asset yaml.Node `yaml:"asset"`
		} `yaml:"case"`
	}
	if err = yaml.Unmarshal(raw, &example); err != nil {
		t.Fatal(err)
	}
	fm, err := yaml.Marshal(example.Case.Asset)
	if err != nil {
		t.Fatal(err)
	}
	mustMkdir(t, filepath.Join(path, "assets", "2026"))
	mustWrite(t, filepath.Join(path, "assets", "2026", "laptop.md"), "---\n"+string(fm)+"---\n")
	t.Setenv(overlaysDirEnv, t.TempDir())
	return root, path
}

func TestContextMissingCopiesAndRecordPathsAreExplicit(t *testing.T) {
	_, path := equipmentContextBook(t)
	if err := os.Remove(filepath.Join(path, book.DirOverlayPackages, "jp@2026.10.1-dev.tar.gz")); err != nil {
		t.Fatal(err)
	}
	c, err := loadBookContext(path, "jp.equipment", "", nil)
	if err != nil || len(c.Diagnostics) == 0 || c.Task != nil {
		t.Fatalf("missing copy substituted: %+v %v", c, err)
	}
	for _, record := range []string{"../outside.md", "assets/../../outside.md", "journals/2026/a.md"} {
		if _, err := loadBookContext(path, "jp.equipment", record, nil); err == nil {
			t.Fatalf("unsupported record accepted: %s", record)
		}
	}
}
