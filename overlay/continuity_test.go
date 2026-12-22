package overlay

import (
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

// releaseOf copies a testdata investment package as another release of it,
// optionally appending manifest YAML (fixes).
func releaseOf(t *testing.T, id, version, manifest string) *Overlay {
	t.Helper()
	root := os.DirFS("testdata/investments")
	tree := fstest.MapFS{}
	err := fs.WalkDir(root, id, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := fs.ReadFile(root, p)
		if p == id+"/overlay.yaml" {
			raw = []byte(strings.Replace(string(raw), "version: 2026.10.2", "version: "+version, 1) + manifest)
		}
		tree[p] = &fstest.MapFile{Data: raw}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	o, err := Load(tree, id)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// carried is a FY2027 Book whose shares opening was calculated by label.
func carried(t *testing.T, label string) book.Config {
	t.Helper()
	cfg, _ := investmentBook(t)
	cfg.FiscalYear = 2027
	cost := int64(900000)
	cfg.OpeningInventory = []book.InventoryOpening{{Account: "Assets:AMZN", Unit: "AMZN", Method: "moving-average", Quantity: 60, AcquisitionCostMinor: &cost, CarryingValueMinor: &cost, AllocationCostMinor: &cost, AllocationPolicy: label}}
	return cfg
}

const fixManifest = `fixes:
  - versions: ['2026.10.2']
    cases: ['successor refuses an allocation from a different exact policy']
    message: {en: unit cost rounding corrected, ja: 単価の端数処理を訂正}
`

func TestOpeningsContinueAcrossRetainedReleases(t *testing.T) {
	_, all := investmentPackages(t)
	old := all["jp-securities-basis@2026.10.2"]
	newer := releaseOf(t, "jp-securities-basis", "2026.11.1", "")
	rsu, fx := all["jp-rsu@2026.10.2"], all["jp-foreign-currency@2026.10.2"]
	params := map[string]any{"scope_confirmed": true, "from": "2027-01-01", "to": "2027-12-31"}
	for _, c := range []struct {
		name     string
		selected *Overlay
		retained []*Overlay
		label    string
		ok       bool
	}{
		{"upgraded next year", newer, []*Overlay{old, newer}, "jp-securities-basis@2026.10.2#jp-securities-basis.shares", true},
		{"upgraded prior year", old, []*Overlay{old, newer}, "jp-securities-basis@2026.11.1#jp-securities-basis.shares", true},
		{"release not retained", newer, []*Overlay{newer}, "jp-securities-basis@2026.10.2#jp-securities-basis.shares", false},
		{"never released", newer, []*Overlay{old, newer}, "jp-securities-basis@2026.10.1#jp-securities-basis.shares", false},
		{"other policy", newer, []*Overlay{old, newer}, "jp-securities-basis@2026.10.2#jp-securities-basis.other", false},
		{"other package", newer, []*Overlay{old, newer}, "jp-foreign-currency@2026.10.2#jp-securities-basis.shares", false},
	} {
		copies := composedSource{rsu.Pin(): rsu, fx.Pin(): fx}
		for _, r := range c.retained {
			copies[r.Pin()] = r
		}
		o, err := Compose("JP", []*Overlay{c.selected, rsu, fx}, copies)
		if err != nil {
			t.Fatal(c.name, err)
		}
		cfg := carried(t, c.label)
		res, err := o.RunRecipe("jp-securities-basis.basis", params, RunContext{Book: cfg})
		if c.ok != (err == nil) {
			t.Fatalf("%s: %+v %v", c.name, res, err)
		}
		if !c.ok && !strings.Contains(err.Error(), "opening allocation policy differs") {
			t.Fatalf("%s: %v", c.name, err)
		}
		issues := NewValidation(o, cfg, copies).ValidateOpenings()
		if c.ok != (len(issues) == 0) || !c.ok && (issues[0].MsgCode != bookmsg.OverlayOpeningNotContinued || issues[0].Severity != "error") {
			t.Fatalf("%s: %+v", c.name, issues)
		}
		if !c.ok {
			continue
		}
		// The next rollover relabels the carried position with the selected
		// release; the earlier label stays only where it was recorded.
		openings, err := o.InventoryOpenings(cfg, nil)
		if err != nil || len(openings) != 1 || openings[0].AllocationPolicy != c.selected.Pin()+"#jp-securities-basis.shares" || *openings[0].AllocationCostMinor != 900000 {
			t.Fatalf("%s: %+v %v", c.name, openings, err)
		}
	}
	// A Book that no longer selects the package keeps the basis unused.
	issues := NewValidation(nil, carried(t, "jp-securities-basis@2026.10.2#jp-securities-basis.shares"), nil).ValidateOpenings()
	if len(issues) != 1 || issues[0].Severity != "warning" {
		t.Fatalf("unselected package: %+v", issues)
	}
}

func TestFixesPointAtCorrectedResults(t *testing.T) {
	_, all := investmentPackages(t)
	old := all["jp-securities-basis@2026.10.2"]
	fixed := releaseOf(t, "jp-securities-basis", "2026.11.1", fixManifest)
	rsu, fx := all["jp-rsu@2026.10.2"], all["jp-foreign-currency@2026.10.2"]
	copies := composedSource{old.Pin(): old, fixed.Pin(): fixed, rsu.Pin(): rsu, fx.Pin(): fx}
	o, err := Compose("JP", []*Overlay{fixed, rsu, fx}, copies)
	if err != nil {
		t.Fatal(err)
	}
	cfg := carried(t, "jp-securities-basis@2026.10.2#jp-securities-basis.shares")
	v := NewValidation(o, cfg, copies)
	issues := v.ValidateOpenings()
	if len(issues) != 1 || issues[0].MsgCode != bookmsg.OverlayOpeningCorrected || issues[0].Severity != "warning" ||
		!strings.Contains(issues[0].Texts["en"], "unit cost rounding corrected") || !strings.Contains(issues[0].Texts["ja"], "単価の端数処理を訂正") {
		t.Fatalf("%+v", issues)
	}
	// Results recorded under the corrected release are named too; the fixing
	// release itself and unrelated packages are not.
	src := book.RecipeSource{Overlay: "jp-rsu@2026.10.2", InventoryPolicies: map[string]map[string]any{"jp-securities-basis.shares": {"source": "jp-securities-basis@2026.10.2"}}}
	got := v.correctedResults("filings/2027.md", "filing figures", recipeSourcePins(src)...)
	if len(got) != 1 || got[0].MsgCode != bookmsg.OverlayResultCorrected || got[0].FilePath != "filings/2027.md" {
		t.Fatalf("%+v", got)
	}
	src.InventoryPolicies["jp-securities-basis.shares"]["source"] = fixed.Pin()
	if got := v.correctedResults("filings/2027.md", "filing figures", recipeSourcePins(src)...); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	var pins []string
	preparationSourcePins(map[string]any{"amount": map[string]any{"point": "a.b", "overlay": "jp-securities-basis@2026.10.2", "owner_overlay": "jp-rsu@2026.10.2"}}, &pins)
	if len(pins) != 2 || len(v.correctedResults("journals/x.md", "line 0 prepared fields", pins...)) != 1 {
		t.Fatalf("%v", pins)
	}
}

func TestFixDeclarationsAreChecked(t *testing.T) {
	for name, manifest := range map[string]string{
		"later version": "fixes:\n  - versions: ['2026.12.1']\n    message: {en: a, ja: b}\n",
		"same version":  "fixes:\n  - versions: ['2026.11.1']\n    message: {en: a, ja: b}\n",
		"no versions":   "fixes:\n  - message: {en: a, ja: b}\n",
		"no japanese":   "fixes:\n  - versions: ['2026.10.2']\n    message: {en: a}\n",
		"extra lang":    "fixes:\n  - versions: ['2026.10.2']\n    message: {en: a, ja: b, fr: c}\n",
		"blank case":    "fixes:\n  - versions: ['2026.10.2']\n    cases: [' ']\n    message: {en: a, ja: b}\n",
	} {
		tree := fstest.MapFS{"p/overlay.yaml": {Data: []byte("id: p\nversion: 2026.11.1\n" + manifest)}}
		if _, err := Load(tree, "p"); err == nil || !strings.Contains(err.Error(), "fixes[0]") {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestDependenciesNameAMinimumVersion(t *testing.T) {
	for _, c := range []struct {
		required []string
		version  string
		ok       bool
	}{
		{[]string{"2026.10.1"}, "2026.10.1", true},
		{[]string{"2026.10.1"}, "2026.11.1", true},
		{[]string{"2026.10.1"}, "2026.10.10", true},
		{[]string{"2026.10.2", "2026.10.1"}, "2026.10.1", true},
		{[]string{"2026.10.1"}, "2026.9.3", false},
		{[]string{"2026.10.1"}, "", false},
		{nil, "2026.10.1", false},
	} {
		if Supports(c.required, c.version) != c.ok {
			t.Fatalf("%v %s", c.required, c.version)
		}
	}
	load := func(id, version, manifest string) *Overlay {
		o, err := Load(fstest.MapFS{id + "/overlay.yaml": {Data: []byte("id: " + id + "\nversion: " + version + "\n" + manifest)}}, id)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	consumer := load("consumer", "2026.11.1", "requires_overlays: {base: ['2026.10.1']}\n")
	if _, err := Compose("", []*Overlay{consumer, load("base", "2026.11.2", "")}, nil); err != nil {
		t.Fatal("later dependency refused:", err)
	}
	if _, err := Compose("", []*Overlay{consumer, load("base", "2026.9.1", "")}, nil); err == nil || !strings.Contains(err.Error(), "2026.10.1 or later") {
		t.Fatal("earlier dependency accepted:", err)
	}
}
