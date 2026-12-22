package overlay

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
)

// Every kind of expression a book layer holds is held to the layer's caps,
// and a published package's to none of them.
func TestBookLayerCapsEveryExpression(t *testing.T) {
	const (
		head       = "rules:\n- id: r\n  target: journal\n  message: {en: m}\n"
		recipe     = "id: r\noutput: schedule\ndescription: {en: r}\n"
		step       = "steps:\n- id: s\n  call: declining_table\n"
		derivation = "derivations:\n- id: d\n  target: line\n  field: extra.x\n  message: {en: m}\n"
		provider   = "derivations:\n- id: book.d\n  point: pkg.p\n  point_version: 1\n  target: line\n  message: {en: m}\n"
		completion = "id: c\ndescription: {en: c}\ncall: balance\n"
	)
	// EXPR is where the expression goes; within is one that fits there.
	kinds := []struct {
		name, file, yaml, within string
		scalar                   bool // no comprehension is allowed at all
	}{
		{name: "function", file: "functions.yaml", yaml: "functions:\n- name: f\n  returns: int\n  expr: EXPR\n", within: "1"},
		{name: "field when", file: "fields.yaml", yaml: "fields:\n  line.x:\n    type: string\n    title: {en: x, ja: x}\n    description: {en: x, ja: x}\n    when: EXPR\n", within: "true"},
		{name: "rule when", file: "rules/r.yaml", yaml: head + "  when: EXPR\n  assert: 'true'\n", within: "true"},
		{name: "rule let", file: "rules/r.yaml", yaml: head + "  let: {x: EXPR}\n  assert: 'true'\n", within: "1"},
		{name: "rule assert", file: "rules/r.yaml", yaml: head + "  assert: EXPR\n", within: "true"},
		{name: "rule args", file: "rules/r.yaml", yaml: head + "  assert: 'true'\n  args: {x: EXPR}\n", within: "1"},
		{name: "recipe let", file: "recipes/r.yaml", yaml: recipe + "let: {x: EXPR}\nresult: '[]'\n", within: "1"},
		{name: "recipe with", file: "recipes/r.yaml", yaml: recipe + step + "  with: {ARG: EXPR}\nresult: '[]'\n", within: "1"},
		{name: "recipe while", file: "recipes/r.yaml", yaml: recipe + step + "  while: EXPR\nresult: '[]'\n", within: "true"},
		{name: "recipe result", file: "recipes/r.yaml", yaml: recipe + "result: EXPR\n", within: "[]"},
		{name: "derivation when", file: "derive/d.yaml", yaml: derivation + "  when: EXPR\n  expr: '1'\n", within: "true"},
		{name: "derivation expr", file: "derive/d.yaml", yaml: derivation + "  when: 'true'\n  expr: EXPR\n", within: "1"},
		{name: "point when", file: "derive/d.yaml", yaml: provider + "  when: EXPR\n  expr: '1'\n", within: "true", scalar: true},
		{name: "point expr", file: "derive/d.yaml", yaml: provider + "  when: 'true'\n  expr: EXPR\n", within: "1", scalar: true},
		{name: "completion when", file: "completions/c.yaml", yaml: completion + "when: EXPR\n", within: "true"},
		{name: "completion with", file: "completions/c.yaml", yaml: completion + "when: 'true'\nwith: EXPR\n", within: "{}"},
	}
	parent, err := Load(fstest.MapFS{"pkg/overlay.yaml": {Data: []byte("id: pkg\nversion: 1\n")}}, "pkg")
	if err != nil {
		t.Fatal(err)
	}
	// loops(n) is a condition with n nested loops, written with the spaces
	// CEL allows around a macro's dot.
	loops := func(n int) string {
		return strings.Repeat("[1] . all(i, ", n) + "true" + strings.Repeat(")", n)
	}
	for _, k := range kinds {
		t.Run(k.name, func(t *testing.T) {
			load := func(layer, expr string) error {
				doc := strings.NewReplacer("ARG", "basis", "EXPR", "'"+expr+"'").Replace(k.yaml)
				if layer == "book" {
					_, err := LoadBookLayer(fstest.MapFS{
						book.DirOverlays + "/overlay.yaml": {Data: []byte("id: book\nextends: [pkg@1]\n")},
						book.DirOverlays + "/" + k.file:    {Data: []byte(doc)},
					}, book.DirOverlays, parent)
					return err
				}
				_, err := Load(fstest.MapFS{
					"own/overlay.yaml": {Data: []byte("id: own\nversion: 1\nrequires_bindings: 6\n")},
					"own/" + k.file:    {Data: []byte(strings.ReplaceAll(doc, "book.d", "own.d"))},
				}, "own")
				return err
			}
			nested := func(n int) string { return loops(n) + " ? " + k.within + " : " + k.within }
			long := k.within + strings.Repeat(" ", maxBookLayerExprLen)

			if err := load("book", long); err == nil || !strings.Contains(err.Error(), "bytes, at most 2000") {
				t.Errorf("a book expression over the length cap: %v", err)
			}
			if err := load("book", nested(4)); err == nil || !strings.Contains(err.Error(), "uses 4 comprehensions, at most 3") {
				t.Errorf("a book expression over the comprehension cap: %v", err)
			}
			if err := load("published", long); err != nil {
				t.Errorf("a published expression has no length cap: %v", err)
			}
			if k.scalar {
				return
			}
			if err := load("book", nested(3)); err != nil {
				t.Errorf("a book expression within the caps: %v", err)
			}
			if err := load("published", nested(4)); err != nil {
				t.Errorf("a published expression has no comprehension cap: %v", err)
			}
		})
	}
}
