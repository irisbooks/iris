package overlay

import (
	"io/fs"
	"os"
	"path"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/accounting/asset"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
	"gopkg.in/yaml.v3"
)

func equipmentPackage(t *testing.T) *Overlay {
	t.Helper()
	o, err := Load(os.DirFS("testdata/equipment"), "jp")
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func equipmentExample(t *testing.T, o *Overlay, name string) book.Asset {
	t.Helper()
	raw, err := o.ReadTaskExample("jp.equipment", "tests/equipment.yaml#"+name)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Case struct {
			Asset yaml.Node `yaml:"asset"`
		} `yaml:"case"`
	}
	if err = yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	fm, err := yaml.Marshal(&doc.Case.Asset)
	if err != nil {
		t.Fatal(err)
	}
	a, err := book.ParseAssetBytes("assets/2026/laptop.md", append(append([]byte("---\n"), fm...), []byte("---\n")...), 0)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestEquipmentTaskContextAndNumericalExample(t *testing.T) {
	o := equipmentPackage(t)
	results, err := o.Tests(RunContext{})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if !r.Passed() {
			t.Errorf("%s/%s: %v", r.Suite, r.Name, r.Failures)
		}
	}
	a := equipmentExample(t, o, "expensed-valid")
	in := ContextInput{Config: book.Config{Region: "JP", FiscalYear: 2026, FiscalStartMonth: 1, Overlay: o.Pin()}, Overlay: o, Task: "jp.equipment", Asset: &a}
	context := BuildContext(in)
	if context.Task == nil || context.Task.Provider != o.Pin() || len(context.Task.Fields) < 10 || len(context.Task.Judgment) == 0 || len(context.Diagnostics) != 0 {
		t.Fatalf("task context: %+v", context)
	}
	schedule, err := asset.ComputeSchedule(a)
	if err != nil || len(schedule.Entries) != 1 || schedule.Entries[0].Amount != 250000 || schedule.Entries[0].BookValue != 0 {
		t.Fatalf("schedule: %+v %v", schedule, err)
	}
	raw, _ := jsonx.Marshal(context)
	if words := len(strings.Fields(string(raw))); words > 800 {
		t.Fatalf("task context exceeded reading target: %d words", words)
	}
	a = equipmentExample(t, o, "expensed-invalid-life")
	in.Asset = &a
	context = BuildContext(in)
	found := false
	for _, d := range context.Diagnostics {
		if strings.Contains(d.Field, "useful_life_months") && len(d.References) >= 3 {
			found = true
		}
	}
	if !found {
		t.Fatalf("invalid companion field lacks exact example navigation: %+v", context.Diagnostics)
	}
	guide, err := o.GuideText("jp.equipment#example")
	if err != nil || !strings.Contains(guide.Content, "expensed-invalid-life") || strings.Contains(guide.Content, "## Primary references") {
		t.Fatal("guide section selector", guide, err)
	}
}

func TestTaskReferencesAndDuplicateIDsFailAtLoad(t *testing.T) {
	tree := fstest.MapFS{}
	err := fs.WalkDir(os.DirFS("testdata/equipment"), "jp", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		raw, err := os.ReadFile(path.Join("testdata/equipment", p))
		if err == nil {
			tree[p] = &fstest.MapFile{Data: raw}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	original := string(tree["jp/tasks.yaml"].Data)
	for _, mutation := range []struct{ from, to string }{{"asset.name", "asset.guessed"}, {"asset.regime-method", "missing.rule"}, {"jp.teiritsu", "jp.missing"}, {"guide: jp.equipment", "guide: jp.missing"}, {"tests/equipment.yaml#expensed-valid", "tests/equipment.yaml#missing"}, {"target: asset", "target: lifecycle"}, {"summary:", "shell:"}} {
		tree["jp/tasks.yaml"] = &fstest.MapFile{Data: []byte(strings.Replace(original, mutation.from, mutation.to, 1))}
		if _, err := Load(tree, "jp"); err == nil {
			t.Fatalf("dangling/unsupported task reference accepted: %+v", mutation)
		}
	}
	tree["jp/tasks.yaml"] = &fstest.MapFile{Data: []byte(original + strings.TrimPrefix(original, "tasks:\n"))}
	if _, err := Load(tree, "jp"); err == nil {
		t.Fatal("duplicate qualified task accepted")
	}
}

func TestTaskDiscoveryWithoutMetadataIsExplicitlyLimited(t *testing.T) {
	o, err := Load(mini("rules: [{id: example, target: asset, assert: 'true', message: {en: Example}}]\n", ""), "t")
	if err != nil {
		t.Fatal(err)
	}
	c := BuildContext(ContextInput{Overlay: o, Config: book.Config{Overlay: o.Pin()}, Task: "t.missing"})
	if c.Task != nil || !strings.Contains(c.Enabled[0].Discovery, "limited") || len(c.Diagnostics) == 0 {
		t.Fatal("new task metadata falsely attributed to immutable old package", c)
	}
}

// crossTaskPackage is a package whose only task points at operations of
// another package, given as the task's YAML operations list.
func crossTaskPackage(ops string) fstest.MapFS {
	return fstest.MapFS{
		"flow/overlay.yaml":     {Data: []byte("id: flow\nversion: 1\nregion: JP\n")},
		"flow/guides/steps.md":  {Data: []byte("# Steps\n\nRecord the vest, then calculate the sale.\n")},
		"flow/tests/steps.yaml": {Data: []byte("cases:\n  - name: chain\n")},
		"flow/tasks.yaml": {Data: []byte("tasks:\n  - id: flow.steps\n    title: Steps\n    summary: Steps across packages.\n    target: book\n" +
			"    operations: " + ops + "\n    guide: flow.steps\n    examples: ['tests/steps.yaml#chain']\n    coverage: [Example]\n    judgment: [Example]\n")},
	}
}

func TestTaskOperationFromAnotherPackageIsCheckedOnlyForShapeAtLoad(t *testing.T) {
	if _, err := Load(crossTaskPackage("[{kind: recipe, id: jp-securities-basis.basis, package: jp-securities-basis}, {kind: completion, id: inventory.complete, package: jp-securities-basis}]"), "flow"); err != nil {
		t.Fatalf("operation of an unloaded package rejected at load: %v", err)
	}
	for _, ops := range []string{
		"[{kind: recipe, id: flow.own, package: flow}]",                     // own package must not be qualified
		"[{kind: recipe, id: basis, package: jp-securities-basis}]",         // recipe ID carries its package
		"[{kind: core, id: asset.schedule, package: jp-securities-basis}]",  // core is not a package operation
		"[{kind: completion, id: inventory.complete, package: 'JP Basis'}]", // not a package ID
		"[{kind: completion, id: '', package: jp-securities-basis}]",        // no operation
	} {
		if _, err := Load(crossTaskPackage(ops), "flow"); err == nil {
			t.Errorf("invalid cross-package operation accepted: %s", ops)
		}
	}
}

func TestTaskOperationFromAnotherPackageResolvesAgainstSelection(t *testing.T) {
	flow, err := Load(crossTaskPackage("[{kind: recipe, id: jp-securities-basis.basis, package: jp-securities-basis}, {kind: completion, id: inventory.complete, package: jp-securities-basis}]"), "flow")
	if err != nil {
		t.Fatal(err)
	}
	basisPin := EmbeddedDefaultPin("jp-securities-basis")
	src := composedSource{flow.Pin(): flow, basisPin: Embedded()["jp-securities-basis"]}
	contextFor := func(pins ...string) Context {
		t.Helper()
		cfg := book.Config{Region: "JP", Overlays: pins}
		o, _, err := ResolveChecked(cfg, src)
		if err != nil {
			t.Fatal(err)
		}
		return BuildContext(ContextInput{Config: cfg, Overlay: o, Task: "flow.steps"})
	}
	codes := func(c Context, code string) int {
		n := 0
		for _, d := range c.Diagnostics {
			if d.Code == code {
				n++
			}
		}
		return n
	}

	// Not selected: each operation names the package to select; nothing is activated.
	c := contextFor(flow.Pin())
	if c.Task == nil || len(c.Task.Operations) != 2 || codes(c, "task.operation-unselected") != 2 || codes(c, "task.operation-missing") != 0 {
		t.Fatalf("unselected package: %+v", c)
	}
	for _, op := range c.Task.Operations {
		if op.Provider != "unavailable" || op.Package != "jp-securities-basis" || len(op.Inputs) != 0 {
			t.Fatalf("unselected operation: %+v", op)
		}
	}
	if len(c.Enabled) != 1 {
		t.Fatalf("referenced package was activated: %+v", c.Enabled)
	}

	// Selected: the operations resolve to that package, recipe inputs included.
	c = contextFor(flow.Pin(), basisPin)
	if c.Task == nil || codes(c, "task.operation-unselected")+codes(c, "task.operation-missing") != 0 {
		t.Fatalf("selected package: %+v", c)
	}
	recipe, completion := c.Task.Operations[0], c.Task.Operations[1]
	if recipe.Provider != basisPin || len(recipe.Inputs) == 0 || completion.Provider != basisPin {
		t.Fatalf("selected operations: %+v", c.Task.Operations)
	}

	// Selected but the package has no such operation: an error, not a guess.
	flow, err = Load(crossTaskPackage("[{kind: completion, id: no.such, package: jp-securities-basis}]"), "flow")
	if err != nil {
		t.Fatal(err)
	}
	src[flow.Pin()] = flow
	c = contextFor(flow.Pin(), basisPin)
	if codes(c, "task.operation-missing") != 1 || c.Task.Operations[0].Provider != "unavailable" {
		t.Fatalf("missing operation: %+v", c)
	}
}
