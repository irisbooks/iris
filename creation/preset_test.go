package creation

import (
	"bytes"
	jsonv2 "encoding/json/v2"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/release"
)

func TestPresetsProduceEquivalentStaticOfflineBooks(t *testing.T) {
	for _, region := range []string{"JP", "US"} {
		for _, language := range []string{"en", "ja"} {
			for _, preset := range []string{"personal", "business"} {
				t.Run(region+"/"+language+"/"+preset, func(t *testing.T) {
					root := filepath.Join(t.TempDir(), "book")
					cfg, err := InitBook(book.InitOptions{Path: root, Region: region, Language: language, FiscalYear: 2026, Preset: preset})
					if err != nil {
						t.Fatal(err)
					}
					spec, err := Plan(cfg, preset, "general")
					if err != nil {
						t.Fatal(err)
					}
					files, err := spec.SeedFiles()
					if err != nil {
						t.Fatal(err)
					}
					for _, file := range files {
						raw, err := os.ReadFile(filepath.Join(root, file.Path))
						if err != nil || !bytes.Equal(raw, file.Content) {
							t.Fatalf("local/static seed differs at %s: %v", file.Path, err)
						}
					}
					if cfg.Extra["consumption_tax"] != nil || cfg.Extra["legal_entity"] != nil {
						t.Fatal("preset inferred legal facts", cfg.Extra)
					}
					if want := CommonPins(); !reflect.DeepEqual(cfg.Overlays, want) {
						t.Fatal("wrong explicit selection", cfg.Overlays, want)
					}
					if len(spec.Notes) == 0 {
						t.Fatal("unresolved choices absent")
					}
					if _, issues, err := overlay.ResolveChecked(cfg, overlay.BookSource{FS: os.DirFS(root)}); err != nil || len(issues) != 0 {
						t.Fatal("cache-free creation failed", issues, err)
					}
					report, err := book.ValidateBook(root)
					if err != nil || !report.BookOK || !report.ChartOK {
						t.Fatal("created book fails native checks", report.Issues, err)
					}
				})
			}
		}
	}
}

func TestPresetChoiceIsExplicitAndDoesNotMutateOwnerSettings(t *testing.T) {
	cfg := book.Config{Region: "JP", Overlays: []string{}, Extra: map[string]any{"consumption_tax": map[string]any{"status": "taxable"}}}
	result, err := Plan(cfg, "personal", "")
	if err != nil || len(result.Config.Overlays) != 0 || cfg.Extra["creation"] != nil || !reflect.DeepEqual(result.Config.Extra["consumption_tax"], cfg.Extra["consumption_tax"]) {
		t.Fatal(result, err)
	}
	for _, pair := range [][2]string{{"other", ""}, {"personal", "it"}, {"business", "household"}, {"business", "typo"}} {
		if _, err := Plan(cfg, pair[0], pair[1]); err == nil {
			t.Fatal("invalid preset/chart accepted", pair)
		}
	}
}

func TestFrozenSeedPreservesBytesAndRejectsChangedEvidence(t *testing.T) {
	files := []book.SeedFile{{Path: book.FileBook, Content: []byte("name: Example\n")}, {Path: book.DirOverlayPackages + "/example@1.tar.gz", Content: []byte{0, 255, 13, 10}}}
	frozen, err := FreezeFiles(files)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ThawFiles(frozen)
	if err != nil || !reflect.DeepEqual(got, files) {
		t.Fatal("frozen seed changed", got, err)
	}
	var rows []map[string]any
	if err := jsonv2.Unmarshal([]byte(frozen), &rows); err != nil {
		t.Fatal(err)
	}
	rows[0]["sha256"] = "changed"
	raw, _ := jsonx.Marshal(rows)
	if _, err := ThawFiles(string(raw)); err == nil {
		t.Fatal("changed frozen evidence accepted")
	}
	if _, err := FreezeFiles(append(files, files[0])); err == nil {
		t.Fatal("duplicate seed identity accepted")
	}
	if _, err := ThawFiles(strings.Repeat(" ", MaxFrozenSeedBytes+1)); err == nil {
		t.Fatal("unbounded seed accepted")
	}
}

func TestRegionPackagesAreSuggestedNotSelected(t *testing.T) {
	// Every new Book starts on the newest carried version of each every-region
	// starter package, in every region and preset.
	common := []string{overlay.EmbeddedDefaultPin("journal-balance"), overlay.EmbeddedDefaultPin("inventory-disposal")}
	if got := CommonPins(); !reflect.DeepEqual(got, common) {
		t.Fatal(got)
	}
	spec, err := Plan(book.Config{Region: "JP"}, "business", "general")
	if err != nil || !reflect.DeepEqual(spec.Config.Overlays, common) {
		t.Fatal("a JP business Book starts with the region's packages", spec.Config.Overlays, err)
	}
	// A JP business Book is suggested the region's packages at the newest
	// version the binary's package index lists; iris doesn't carry them.
	index, err := overlay.EmbeddedCatalog()
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, id := range []string{"jp-tax-classification", "jp-tax-amount", "jp-tax-filing", "jp-small-asset-deduction", "jp-declining-balance"} {
		want = append(want, index.Newest(id, release.Filter{}))
	}
	if got := RegionPins("jp"); !reflect.DeepEqual(got, want) {
		t.Fatal(got, want)
	}
	if got := RegionPins("US"); got != nil {
		t.Fatal("a region without suggestions", got)
	}
	existing := book.Config{Region: "JP", Overlay: "jp-tax-classification@2026.10.1"}
	result, err := Plan(existing, "business", "general")
	if err != nil || result.Config.Overlay != existing.Overlay || result.Config.Overlays != nil {
		t.Fatal("existing pin rewritten", result, err)
	}
}
