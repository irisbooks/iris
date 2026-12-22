package booktext

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func testDocument(t *testing.T, path, content string) *Document {
	t.Helper()
	d, err := ParseDocument(path, []byte(content))
	if err != nil {
		t.Fatal(err)
	}
	return d
}
func resolvedMap(t *testing.T, d *Document, set ViewSet, view string) map[string]any {
	t.Helper()
	b, err := d.Resolve(set, view)
	if err != nil {
		t.Fatal(err)
	}
	if d.markdown {
		b, _, err = SplitFrontmatter(b)
		if err != nil {
			t.Fatal(err)
		}
	}
	var result map[string]any
	if err := yaml.Unmarshal(b, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestDocumentSeventeenProposalExamples(t *testing.T) {
	// These are source excerpts, not complete accounting fixtures. Domain
	// correctness is exercised by the combined ledger fixture separately.
	for i := 1; i <= 17; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			b, err := os.ReadFile(fmt.Sprintf("testdata/views/%02d.yaml", i))
			if err != nil {
				t.Fatal(err)
			}
			path := "assets/example.md"
			if i == 2 || i == 6 || i == 7 || i == 17 {
				path = ConfigFile
			} else {
				b = append(append([]byte("---\n"), b...), []byte("---\nShared body.\n")...)
			}
			d, err := ParseDocument(path, b)
			if err != nil {
				t.Fatal(err)
			}
			set := ViewSet{Names: []string{"management", "tax"}, Default: "management"}
			if path == ConfigFile {
				set, err = d.BookViews()
				if err != nil {
					t.Fatal(err)
				}
			}
			before := d.Root()
			for _, view := range set.Names {
				root := resolvedMap(t, d, set, view)
				if _, ok := root["views"]; ok {
					t.Fatal("views leaked into effective record")
				}
			}
			if !reflect.DeepEqual(before, d.Root()) {
				t.Fatal("resolution mutated source")
			}
		})
	}
}

func TestDocumentMergeAndRoundTrip(t *testing.T) {
	set := ViewSet{Names: []string{"management", "tax"}, Default: "management"}
	source := "---\nname: Shared\nsettings: {keep: true, count: 3}\nschedule: [1, 2]\nviews:\n  view: tax # selector comment\n  name: Tax label\n  settings: {count: 0, optional: false}\n  schedule: null\n  lines: [{account: replacement}]\n---\n\nOpaque body.\n"
	d := testDocument(t, "assets/example.md", source)
	root := resolvedMap(t, d, set, "tax")
	if root["name"] != "Tax label" || root["schedule"] != nil {
		t.Fatal(root)
	}
	if !reflect.DeepEqual(root["settings"], map[string]any{"keep": true, "count": 0, "optional": false}) {
		t.Fatal(root)
	}
	if len(root["lines"].([]any)) != 1 {
		t.Fatal("array was merged")
	}
	shared := resolvedMap(t, d, set, "management")
	if shared["name"] != "Shared" || len(shared["schedule"].([]any)) != 2 {
		t.Fatal(shared)
	}
	edited, err := d.Edit("tax", []byte("settings: {added: yes}\n"), d.Hash())
	if err != nil {
		t.Fatal(err)
	}
	serialized := edited.Bytes()
	if !strings.Contains(string(serialized), "selector comment") || !strings.HasSuffix(string(serialized), "\n\nOpaque body.\n") || !strings.Contains(string(serialized), "schedule: null") {
		t.Fatal(string(serialized))
	}
	if resolvedMap(t, edited, set, "management")["name"] != "Shared" {
		t.Fatal("editing a payload changed base")
	}
	if _, err := d.Edit("tax", []byte("name: stale"), "stale"); err == nil {
		t.Fatal("stale edit accepted")
	}
	arraySource := strings.Replace(source, "  view: tax # selector comment", "  - view: tax # selector comment", 1)
	arraySource = strings.ReplaceAll(arraySource, "\n  name: Tax label", "\n    name: Tax label")
	for _, key := range []string{"settings: {count", "schedule: null", "lines: [{"} {
		arraySource = strings.Replace(arraySource, "\n  "+key, "\n    "+key, 1)
	}
	array := testDocument(t, "assets/example.md", arraySource)
	if !reflect.DeepEqual(root, resolvedMap(t, array, set, "tax")) {
		t.Fatal("object and singleton array differ")
	}
}

func TestDocumentRejectsAmbiguousViews(t *testing.T) {
	for _, source := range []string{
		"views: []", "views: tax", "views: [tax]", "views: {name: tax}",
		"views: [{view: tax}, {view: tax}]", "views: {view: tax, views: {view: other}}",
		"views: {view: tax, default: false}", "name: x\nname: y",
		"shared: &shared {name: x}\ncopy: *shared", "settings: {1: x}",
	} {
		t.Run(source, func(t *testing.T) {
			if _, err := ParseDocument("assets/example.md", []byte("---\n"+source+"\n---\n")); err == nil {
				t.Fatal("accepted invalid source")
			}
		})
	}
	for _, source := range []string{"views: [{view: tax}, {view: management}]", "views: [{view: tax, default: true}, {view: management, default: true}]"} {
		d := testDocument(t, ConfigFile, source)
		if _, err := d.BookViews(); err == nil {
			t.Fatal("accepted ambiguous default")
		}
	}
	d := testDocument(t, "assets/example.md", "---\nviews: {view: unknown}\n---\n")
	if _, err := d.Resolve(ViewSet{Names: []string{"tax"}, Default: "tax"}, ""); err == nil {
		t.Fatal("unknown local selector accepted")
	}
	for _, source := range []string{"name: simple", "views: {view: tax}", "views: [{view: tax}]"} {
		d := testDocument(t, ConfigFile, source)
		set, err := d.BookViews()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := set.Select(""); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDocumentAddsSparsePayloadWithoutChangingSharedRecord(t *testing.T) {
	d := testDocument(t, "assets/example.md", "---\nname: Shared\n---\nBody.\n")
	edited, err := d.Edit("tax", []byte("name: Different\n"), d.Hash())
	if err != nil {
		t.Fatal(err)
	}
	set := ViewSet{Names: []string{"management", "tax"}, Default: "management"}
	if resolvedMap(t, edited, set, "tax")["name"] != "Different" || resolvedMap(t, edited, set, "management")["name"] != "Shared" {
		t.Fatal("sparse addition changed base")
	}
}
