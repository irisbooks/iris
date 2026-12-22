package overlay

import (
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
)

// B4: a book's own recipe is book.<id>, and a book recipe replaces a
// package's only by naming it in full, whichever packages are selected and
// whichever of them the composition is based on.
func TestBookLayerRecipeIDsIgnoreTheSelection(t *testing.T) {
	recipe := func(id, from string) []byte {
		return []byte("id: " + id + "\noutput: figures\ndescription: {en: " + from + "}\nresult: \"{'from': '" + from + "'}\"\n")
	}
	load := func(id string, recipes ...string) *Overlay {
		t.Helper()
		tree := fstest.MapFS{id + "/overlay.yaml": {Data: []byte("id: " + id + "\nversion: 1\n")}}
		for _, name := range recipes {
			tree[id+"/recipes/"+name+".yaml"] = &fstest.MapFile{Data: recipe(name, id)}
		}
		o, err := Load(tree, id)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	alpha, beta, aardvark := load("alpha", "x"), load("beta-two", "x"), load("aardvark")
	layer := func(parts []*Overlay, recipes map[string]string) (*Overlay, error) {
		t.Helper()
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
		tree := fstest.MapFS{book.DirOverlays + "/overlay.yaml": {Data: []byte("id: owner\nextends: [" + strings.Join(pins, ", ") + "]\n")}}
		for file, id := range recipes {
			tree[book.DirOverlays+"/recipes/"+file+".yaml"] = &fstest.MapFile{Data: recipe(id, "book")}
		}
		return LoadBookLayer(tree, book.DirOverlays, parent)
	}

	for _, parts := range [][]*Overlay{{alpha, beta}, {beta, alpha}, {aardvark, alpha, beta}} {
		o, err := layer(parts, map[string]string{"new": "new", "over": "beta-two.x"})
		if err != nil {
			t.Fatalf("%d packages: %v", len(parts), err)
		}
		// layer/owner (the settings key)/what the recipe computes
		for id, want := range map[string]string{"book.new": "book/book/book", "beta-two.x": "book/beta-two/book", "alpha.x": "published/alpha/alpha"} {
			r := o.Recipe(id)
			if r == nil {
				t.Errorf("%d packages: no recipe %s", len(parts), id)
				continue
			}
			res, err := o.RunRecipe(id, nil, RunContext{})
			if err != nil {
				t.Fatal(err)
			}
			if got := r.Layer + "/" + r.Owner + "/" + res.Figures["from"].(string); got != want {
				t.Errorf("%d packages: %s is %s, want %s", len(parts), id, got, want)
			}
		}
		for _, r := range o.Recipes {
			if r.Layer == "book" && r.ID != "book.new" && r.ID != "beta-two.x" {
				t.Errorf("%d packages: book recipe %s", len(parts), r.ID)
			}
		}
	}

	// A qualified id must name a selected package's recipe: it never makes a
	// new one, and book.<id> is no package's.
	for _, id := range []string{"alpha.missing", "gamma.x", "book.new"} {
		_, err := layer([]*Overlay{alpha, beta}, map[string]string{"new": "new", "z": id})
		if err == nil || !strings.Contains(err.Error(), "no selected package has this recipe") {
			t.Errorf("%s: %v", id, err)
		}
	}
}
