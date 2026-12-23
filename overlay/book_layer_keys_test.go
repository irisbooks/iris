package overlay

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
)

// A misspelled key in a book's own layer is refused by name. Ignored, it would
// leave a rule that never applies or a setting that does nothing.
func TestBookLayerRefusesUnknownKeys(t *testing.T) {
	const (
		rule   = "rules:\n- id: r\n  target: line\n  when: 'true'\n  assert: 'true'\n  message: {en: r}\n"
		derive = "derivations:\n- id: d\n  target: line\n  field: f\n  when: 'true'\n  expr: '1'\n  message: {en: d}\n"
		recipe = "id: x\noutput: figures\ndescription: {en: x}\nresult: '{\"a\": 1}'\n"
		fn     = "functions:\n- name: f\n  returns: int\n  expr: '1'\n"
		fields = "fields:\n  line.f: {type: int, description: {en: f}}\n"
	)
	published := func(files map[string]string) fstest.MapFS {
		tree := fstest.MapFS{"pkg/overlay.yaml": {Data: []byte("id: pkg\nversion: 1\n")}}
		for name, text := range files {
			tree["pkg/"+name] = &fstest.MapFile{Data: []byte(text)}
		}
		return tree
	}
	parent, err := Load(published(nil), "pkg")
	if err != nil {
		t.Fatal(err)
	}
	layer := func(file, text string) fstest.MapFS {
		return fstest.MapFS{
			book.DirOverlays + "/overlay.yaml": {Data: []byte("id: book\nextends: [pkg@1]\n")},
			book.DirOverlays + "/" + file:      {Data: []byte(text)},
		}
	}
	for _, tc := range []struct{ file, good, bad, key string }{
		{"rules/r.yaml", rule, rule + "  severty: warning\n", "severty"},
		{"rules/r.yaml", rule, strings.Replace(rule, "when:", "whne:", 1), "whne"},
		{"derive/d.yaml", derive, derive + "  parms: []\n", "parms"},
		{"recipes/x.yaml", recipe, recipe + "reprot: {}\n", "reprot"},
		{"functions.yaml", fn, fn + "  parms: []\n", "parms"},
		{"fields.yaml", fields, strings.Replace(fields, "type: int", "type: int, requierd: true", 1), "requierd"},
	} {
		if _, err := LoadBookLayer(layer(tc.file, tc.good), book.DirOverlays, parent); err != nil {
			t.Errorf("%s: %v", tc.file, err)
		}
		if _, err := LoadBookLayer(layer(tc.file, tc.bad), book.DirOverlays, parent); err == nil {
			t.Errorf("%s with %s loaded", tc.file, tc.key)
		} else if got := err.Error(); !strings.HasPrefix(got, "book layer: "+book.DirOverlays+"/"+tc.file+": line ") ||
			!strings.HasSuffix(got, `: unknown key "`+tc.key+`"`) {
			t.Errorf("%s with %s: %v", tc.file, tc.key, err)
		}
		// A released package, and a layer kept for the records made with it,
		// can't be corrected, so both go on loading as they did.
		if _, err := loadBookLayer(layer(tc.file, tc.bad), book.DirOverlays, parent, false); err != nil {
			t.Errorf("retained %s with %s: %v", tc.file, tc.key, err)
		}
		if _, err := Load(published(map[string]string{tc.file: tc.bad}), "pkg"); err != nil {
			t.Errorf("published %s with %s: %v", tc.file, tc.key, err)
		}
	}
	// Unquoted text that YAML ends at a comma leaves its rest as a key.
	cut := recipe + "params:\n- {name: scale, type: int, doc: Decimal digits, 0 to 8.}\n"
	want := "book layer: " + book.DirOverlays + `/recipes/x.yaml: line 6: unknown key "0 to 8." ` +
		"(text with a comma inside {…} needs quotes, or YAML ends it at the comma)"
	if _, err := LoadBookLayer(layer("recipes/x.yaml", cut), book.DirOverlays, parent); err == nil || err.Error() != want {
		t.Errorf("text cut at a comma: got %v, want %s", err, want)
	}
	// A file with nothing in it yet is no error.
	for _, text := range []string{"", "# rules to come\n"} {
		if _, err := LoadBookLayer(layer("rules/r.yaml", text), book.DirOverlays, parent); err != nil {
			t.Errorf("empty rules file: %v", err)
		}
	}
}
