package overlay

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
)

// B4: a book layer calls every selected package's functions by the
// package's namespace, and its own functions by name. Which packages are
// selected, and which of them the composition is based on, changes neither.
func TestBookLayerCallsEveryPackagesFunctions(t *testing.T) {
	load := func(id, functions string) *Overlay {
		t.Helper()
		tree := fstest.MapFS{id + "/overlay.yaml": {Data: []byte("id: " + id + "\nversion: 1\n")}}
		if functions != "" {
			tree[id+"/functions.yaml"] = &fstest.MapFile{Data: []byte(functions)}
		}
		o, err := Load(tree, id)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	// alpha's fa calls alpha's own inner, which the book also declares.
	alpha := load("alpha", "functions:\n- name: inner\n  returns: int\n  expr: '10'\n- name: fa\n  returns: int\n  expr: 'inner() + 1'\n")
	// beta-two's count calls the engine's sum, which the book overloads.
	beta := load("beta-two", "functions:\n- name: fb\n  params: [{name: x, type: int}]\n  returns: int\n  expr: 'x * 2'\n- name: count\n  returns: int\n  expr: 'sum([1, 2, 3])'\n")
	// aardvark sorts first, so it becomes the composition's base, and it has
	// an fa of its own.
	aardvark := load("aardvark", "functions:\n- name: fa\n  returns: int\n  expr: '500'\n")
	plain := load("plain", "")

	layer := func(parts []*Overlay, result string) (*Overlay, error) {
		src := composedSource{}
		var pins []string
		for _, p := range parts {
			src[p.Pin()] = p
			pins = append(pins, p.Pin())
		}
		sort.Strings(pins)
		parent, err := Compose("JP", parts, src)
		if err != nil {
			t.Fatal(err)
		}
		tree := fstest.MapFS{
			book.DirOverlays + "/overlay.yaml":   {Data: []byte("id: book\nextends: [" + strings.Join(pins, ", ") + "]\n")},
			book.DirOverlays + "/functions.yaml": {Data: []byte("functions:\n- name: inner\n  returns: int\n  expr: '99'\n- name: twice\n  params: [{name: x, type: int}]\n  returns: int\n  expr: 'beta_two.fb(x)'\n- name: sum\n  params: [{name: x, type: int}]\n  returns: int\n  expr: 'x'\n")},
			book.DirOverlays + "/recipes/r.yaml": {Data: []byte("id: r\noutput: figures\ndescription: {en: r}\nresult: \"" + result + "\"\n")},
		}
		return LoadBookLayer(tree, book.DirOverlays, parent)
	}
	run := func(o *Overlay) map[string]any {
		t.Helper()
		for _, r := range o.Recipes {
			if r.Layer == "book" {
				res, err := o.RunRecipe(r.ID, nil, RunContext{})
				if err != nil {
					t.Fatal(err)
				}
				return res.Figures
			}
		}
		t.Fatal("no book recipe")
		return nil
	}

	const calls = "{'a': alpha.fa(), 'b': beta_two.fb(3), 'twice': twice(4), 'inner': inner(), 'n': beta_two.count()}"
	want := map[string]any{"a": int64(11), "b": int64(6), "twice": int64(8), "inner": int64(99), "n": int64(6)}
	for _, parts := range [][]*Overlay{{alpha, beta}, {beta, alpha, plain}, {alpha, beta, aardvark}, {aardvark, alpha, beta, plain}} {
		o, err := layer(parts, calls)
		if err != nil {
			t.Fatalf("%d packages: %v", len(parts), err)
		}
		if got := run(o); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%d packages: %v, want %v", len(parts), got, want)
		}
	}

	o, err := layer([]*Overlay{alpha, beta, aardvark}, "{'a': alpha.fa(), 'z': aardvark.fa()}")
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(run(o)); got != "map[a:11 z:500]" {
		t.Errorf("two packages' fa: %s", got)
	}
	// A package's function without its namespace is no name at all, and the
	// error says which name works.
	for _, parts := range [][]*Overlay{{alpha, beta}, {alpha, beta, aardvark}} {
		_, err := layer(parts, "{'b': fb(3)}")
		if err == nil || !strings.Contains(err.Error(), "call it beta_two.fb") {
			t.Errorf("%d packages: fb(3): %v", len(parts), err)
		}
	}
}
