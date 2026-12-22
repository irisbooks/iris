package overlay

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
)

func storedReferenceFixture() fstest.MapFS {
	return fstest.MapFS{
		"future/overlay.yaml":       {Data: []byte("id: future\nversion: '1'\nrequires_bindings: 999\n")},
		"future/functions.yaml":     {Data: []byte("functions: invalid source : :\n")},
		"future/rules/deny.yaml":    {Data: []byte("rules: [{id: deny, assert: 'unknown_function() && 1 / 0 == 0'}]\n")},
		"future/fields.yaml":        {Data: []byte("fields:\n  book.tax.status:\n    type: string\n    required: true\n    when: unknown_function(book)\n    description: {en: Declared posture, not a verdict}\n  book.evidence:\n    type: int\n  asset.acquisition_cost:\n    type: int\n")},
		"future/tasks.yaml":         {Data: []byte("tasks:\n- id: future.equipment\n  title: Equipment\n  summary: Read declared inputs\n  target: asset\n  fields: [book.tax.status, book.evidence, asset.acquisition_cost]\n  guide: future.help#chosen\n  examples: [tests/example.yaml#case]\n  coverage: [Reference data]\n  judgment: [Eligibility remains unverified]\n")},
		"future/guides/help.md":     {Data: []byte("# Reference\n\n## Chosen\n\nRead only.\n\n## Other\n\nOther text.\n")},
		"future/tests/example.yaml": {Data: []byte("book: {currency: JPY}\ncases:\n- name: base\n  input: &input {amount: 9007199254740993}\n- name: case\n  input: *input\n  expected: {unexecuted: 'unknown_function()'}\n")},
	}
}

func TestStoredReferencesReadFutureThrowingDefinitionsWithoutCompilation(t *testing.T) {
	tree := storedReferenceFixture()
	if _, err := Load(tree, "future"); err == nil {
		t.Fatal("negative control unexpectedly compiles")
	}
	reference, err := ReadStoredReference(tree, "future", "future@1", "hash")
	if err != nil || reference.RequiresBindings != 999 || len(reference.Tasks) != 1 || len(reference.Fields) != 3 || len(reference.Diagnostics) != 0 {
		t.Fatal("reference path used the evaluator", reference, err)
	}
	reading, err := reference.Guide("future.help#chosen")
	if err != nil || !strings.Contains(reading.Content, "Read only.") || strings.Contains(reading.Content, "Other text.") {
		t.Fatal("guide selector mismatch", reading, err)
	}
	cfg := book.Config{BookID: "cloud", FiscalYear: 2026, Overlays: []string{"future@1"}, Extra: map[string]any{"evidence": jsonx.Number("9007199254740993"), "overlay_settings": map[string]any{"future": map[string]any{"amount": jsonx.Number("9007199254740993")}}}}
	out := BuildStoredContext(StoredContextInput{Config: cfg, ConfigKnown: true, References: []StoredReference{reference}, Options: StoredContextOptions{Package: "future@1", Task: "future.equipment", Field: "book.evidence"}})
	if !out.ReferenceData || len(out.Tasks) != 1 || len(out.Fields) != 1 || out.Fields[0].Field.ValueJSON == nil || *out.Fields[0].Field.ValueJSON != "9007199254740993" {
		t.Fatal("stored facts changed", out)
	}
	status := out.Tasks[0].Fields[0]
	if status.Present == nil || *status.Present || status.When != "unknown_function(book)" || !status.DeclaredRequired {
		t.Fatal("absent status became a policy verdict", status)
	}
	if len(out.Capabilities) != 1 || out.Capabilities[0] != "read-stored-reference" || len(out.Unevaluated) < 8 {
		t.Fatal("cloud claimed local execution", out)
	}
	if !strings.Contains(out.StoredSettings["future"], "9007199254740993") {
		t.Fatal("stored settings rounded", out.StoredSettings)
	}
	if len(out.Packages[0].FieldIndex) != 3 {
		t.Fatal("explicit package does not expose declared field selectors", out.Packages)
	}
	example, err := reference.Example("future.equipment", "tests/example.yaml#case")
	if err != nil || !strings.Contains(example.Content, "9007199254740993") || strings.Contains(example.Content, "*input") || strings.Contains(example.Content, "name: base") || !strings.Contains(example.Content, "unknown_function()") {
		t.Fatal("example was executed, rounded or lost its standalone inputs", example, err)
	}
	if _, err := reference.Example("other.task", "tests/example.yaml#case"); err == nil {
		t.Fatal("unreferenced example was readable")
	}
}

func TestStoredReferenceLimitsKeepOtherReferenceTextReadable(t *testing.T) {
	tree := storedReferenceFixture()
	tree["future/fields.yaml"] = &fstest.MapFile{Data: []byte("fields: {book.bad: {type: list, enum: [" + strings.Repeat("[", 20) + "0" + strings.Repeat("]", 20) + "]}}")}
	reference, err := ReadStoredReference(tree, "future", "future@1", "hash")
	if err != nil || len(reference.Diagnostics) == 0 || len(reference.Fields) != 0 {
		t.Fatal("unbounded metadata accepted", reference, err)
	}
	if _, err := reference.Guide("future.help#chosen"); err != nil {
		t.Fatal("metadata failure blocked independent reading", err)
	}
	tree["future/guides/help.md"] = &fstest.MapFile{Data: []byte("# Reference\n\n## Chosen\n\nShort.\n\n## Large\n\n" + strings.Repeat("x", 20<<10))}
	reference, err = ReadStoredReference(tree, "future", "future@1", "hash")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reference.Guide("future.help"); err == nil {
		t.Fatal("unbounded whole guide returned")
	}
	if _, err := reference.Guide("future.help#chosen"); err != nil {
		t.Fatal("bounded guide section unavailable", err)
	}
	tree["future/tests/example.yaml"] = &fstest.MapFile{Data: []byte("cases:\n- name: case\n  input: " + strings.Repeat("[", 20) + "0" + strings.Repeat("]", 20))}
	if _, err := reference.Example("future.equipment", "tests/example.yaml#case"); err == nil {
		t.Fatal("unbounded example nesting accepted")
	}
}

func TestStoredChoiceNumbersRetainSourcePrecision(t *testing.T) {
	tree := storedReferenceFixture()
	tree["future/fields.yaml"] = &fstest.MapFile{Data: []byte("fields:\n  book.numeric:\n    type: double\n    enum:\n    - {value: 90071992547409931234567890123456789012345}\n    - {value: 1e-400}\n    - {value: '1e-400'}\n")}
	reference, err := ReadStoredReference(tree, "future", "future@1", "hash")
	if err != nil || len(reference.Fields) != 1 {
		t.Fatal(reference, err)
	}
	choices := reference.Fields[0].Choices
	if len(choices) != 3 || choices[0].ValueJSON != "90071992547409931234567890123456789012345" || choices[1].ValueJSON != "1e-400" || choices[2].ValueJSON != `"1e-400"` {
		t.Fatal("reference choice values were rounded or coerced", choices)
	}
}

func TestStoredLocalReferenceRetainsIdentityWithoutTrustOrParentExecution(t *testing.T) {
	tree := fstest.MapFS{
		book.DirOverlays + "/overlay.yaml":   {Data: []byte("id: local\nextends: [missing@1]\n")},
		book.DirOverlays + "/functions.yaml": {Data: []byte("this cannot compile [")},
		book.DirOverlays + "/guides/help.md": {Data: []byte("# Saved help\n")},
	}
	reference, err := ReadStoredBookLayer(tree, book.DirOverlays, nil)
	if err != nil || !strings.HasPrefix(reference.Source, "book:") {
		t.Fatal(reference, err)
	}
	if len(reference.Extends) != 1 || reference.Extends[0] != "missing@1" {
		t.Fatal("stored parents were resolved or discarded", reference.Extends)
	}
	hash, files, err := RetainBookLayer(tree, nil)
	if err != nil {
		t.Fatal(err)
	}
	retained := fstest.MapFS{}
	for _, file := range files {
		retained[file.Path] = &fstest.MapFile{Data: file.Content}
	}
	copy, err := ReadStoredRetainedBookLayer(retained, "book:"+hash)
	if err != nil || copy.Source != reference.Source {
		t.Fatal("retained reference used parents/trust", copy, err)
	}
	retained[book.DirOverlayPackages+"/local/"+hash+"/"+book.DirOverlays+"/guides/help.md"].Data = []byte("Changed")
	if _, err := ReadStoredRetainedBookLayer(retained, "book:"+hash); err == nil {
		t.Fatal("changed retained source accepted")
	}
}
