package overlay

import (
	"bytes"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

type changingLocalSource struct {
	fs.FS
	tree  fstest.MapFS
	reads int
}

func (s *changingLocalSource) Open(name string) (fs.File, error) {
	if name == book.DirOverlays+"/overlay.yaml" {
		s.reads++
		if s.reads == 2 {
			s.tree[name].Data = append(s.tree[name].Data, []byte("# edited during retention\n")...)
		}
	}
	return s.FS.Open(name)
}

func TestRetainBookLayerRefusesChangingSource(t *testing.T) {
	tree := fstest.MapFS{book.DirOverlays + "/overlay.yaml": {Data: []byte("id: owner\nextends: example@1\n")}}
	source := &changingLocalSource{FS: tree, tree: tree}
	if _, files, err := RetainBookLayer(source, nil); err == nil || len(files) != 0 {
		t.Fatal("retention labelled changed bytes with the original identity", files, err)
	}
}

func snapshotFS(t *testing.T, pins ...string) fstest.MapFS {
	t.Helper()
	files, err := EmbeddedSeedFiles(pins)
	if err != nil {
		t.Fatal(err)
	}
	tree := fstest.MapFS{}
	for _, f := range files {
		tree[f.Path] = &fstest.MapFile{Data: f.Content}
	}
	return tree
}

func TestBookSnapshotExclusiveResolutionAndActivation(t *testing.T) {
	jp := EmbeddedDefaultPin("jp-small-asset-deduction")
	tree := snapshotFS(t, jp, EmbeddedDefaultPin("journal-balance"))
	source := BookSource{FS: tree}
	for _, pins := range [][]string{nil, {}} {
		o, issues, err := ResolveChecked(book.Config{Region: "JP", Overlays: pins}, source)
		if o != nil || len(issues) != 0 || err != nil {
			t.Fatalf("off: %v %v %v", o, issues, err)
		}
		if len(o.CompletionMetadata()) != 0 {
			t.Fatal("off invoked default completion")
		}
	}
	o, issues, err := ResolveChecked(book.Config{Region: "JP", Overlay: jp}, source)
	if err != nil || len(issues) != 0 || o.SnapshotSHA == "" || len(o.CompletionMetadata()) != 0 {
		t.Fatalf("explicit regional selection: %v %v", o, err)
	}
	before := len(tree)
	delete(tree, book.DirOverlayPackages+"/"+jp+".tar.gz")
	if _, _, err := ResolveChecked(book.Config{Region: "JP", Overlay: jp}, source); err == nil {
		t.Fatal("missing Book bytes fell back to embedded")
	}
	if len(tree) != before-1 {
		t.Fatal("read installed a package")
	}
	if _, err := Pinned(jp, nil); !errors.Is(err, ErrPinUnavailable) {
		t.Fatal("nil source executed embedded policy", err)
	}
}

func TestSnapshotChangedOrCompetingIdentityFails(t *testing.T) {
	pin := EmbeddedDefaultPin("jp-small-asset-deduction")
	tree := snapshotFS(t, pin)
	name := book.DirOverlayPackages + "/" + pin + ".tar.gz"
	tree[name].Data = append(append([]byte{}, tree[name].Data...), 0)
	if _, err := (BookSource{FS: tree}).Lookup(pin); err == nil || !strings.Contains(err.Error(), "hash changed") {
		t.Fatal("changed copy accepted", err)
	}
	// Even a rewritten checksum cannot relabel edited bytes as the official release.
	snap, _ := EmbeddedSnapshot(pin)
	id, _ := ParsePin(pin)
	changed, err := extractBundle(snap.Bundle, id)
	if err != nil {
		t.Fatal(err)
	}
	changed[id+"/overlay.yaml"].Data = append(changed[id+"/overlay.yaml"].Data, []byte("\n# Changed published source.\n")...)
	var buffer bytes.Buffer
	if err := WriteBundle(&buffer, changed, id); err != nil {
		t.Fatal(err)
	}
	snap.Bundle, snap.SHA256 = buffer.Bytes(), digest(buffer.Bytes())
	files, _ := snap.Files()
	for _, f := range files {
		tree[f.Path] = &fstest.MapFile{Data: f.Content}
	}
	if _, err := (BookSource{FS: tree}).Lookup(pin); err == nil || !strings.Contains(err.Error(), "differs") {
		t.Fatal("forged embedded identity accepted", err)
	}
}

func TestRetainedLocalDefinitionKeepsOriginalParents(t *testing.T) {
	pin := EmbeddedDefaultPin("jp-small-asset-deduction")
	tree := snapshotFS(t, pin)
	tree[book.DirOverlays+"/overlay.yaml"] = &fstest.MapFile{Data: []byte("id: local\nextends: " + pin + "\n")}
	tree[book.DirOverlays+"/recipes/example.yaml"] = &fstest.MapFile{Data: []byte("id: example\noutput: figures\ndescription: {en: Retained example}\nresult: \"{'amount': 42}\"\n")}
	sha, files, err := RetainBookLayer(tree, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		tree[f.Path] = &fstest.MapFile{Data: f.Content}
	}
	tree[book.DirOverlays+"/overlay.yaml"].Data = []byte("id: local\nextends: changed@1\n")
	source := BookSource{FS: tree, TrustedLocal: func(s string) bool { return s == sha }}
	o, err := source.Lookup("book:" + sha)
	if err != nil {
		t.Fatal(err)
	}
	res, err := o.RunRecipe("book.example", nil, RunContext{})
	if err != nil || res.Source.Overlay != "book:"+sha {
		t.Fatalf("historical local recipe: %v %v", res, err)
	}
	delete(tree, book.DirOverlayPackages+"/"+pin+".json")
	if _, err = source.Lookup("book:" + sha); err == nil {
		t.Fatal("historical parent missing but replay loaded embedded")
	}
}

func TestSnapshotBytesRemainOpaqueBookContent(t *testing.T) {
	s, err := EmbeddedSnapshot(EmbeddedDefaultPin("jp-small-asset-deduction"))
	if err != nil {
		t.Fatal(err)
	}
	files, _ := s.Files()
	for _, f := range files {
		if !book.IsSyncable(f.Path) || !book.IsBinaryPath(f.Path) {
			t.Fatalf("snapshot excluded from Book transport: %s", f.Path)
		}
	}
	other, _ := EmbeddedSnapshot(s.Pin)
	if !bytes.Equal(s.Bundle, other.Bundle) {
		t.Fatal("static snapshot copying is nondeterministic")
	}
}

func TestDependencyCyclesRejectedBeforeExecution(t *testing.T) {
	a := &Overlay{ID: "a", Version: "1", RequiresOverlays: map[string][]string{"b": {"1"}}}
	b := &Overlay{ID: "b", Version: "1", RequiresOverlays: map[string][]string{"a": {"1"}}}
	for _, parts := range [][]*Overlay{{a, b}, {b, a}} {
		if _, err := Compose("", parts, nil); err == nil || !strings.Contains(err.Error(), "cycle") {
			t.Fatal("dependency cycle accepted", err)
		}
	}
}

func TestDisabledPackageReplaysOnlyRecordedOutput(t *testing.T) {
	src := BookSource{FS: snapshotFS(t, EmbeddedDefaultPin("jp-declining-balance"))}
	o, err := src.Lookup(EmbeddedDefaultPin("jp-declining-balance"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := o.RunRecipe("jp-declining-balance.teiritsu", o.Recipe("jp-declining-balance.teiritsu").FillOnlyValues(map[string]any{"cost": 1000000.0, "life": 8.0, "rate": 0.25, "guarantee": 0.07909, "revised": 0.334, "start": "2027-03"}), RunContext{})
	if err != nil {
		t.Fatal(err)
	}
	a := book.Asset{FilePath: "assets/2026/machine.md", Schedule: res.Rows, ScheduleSource: &res.Source, Extra: map[string]any{"toku_rei": "deliberately-invalid-active-policy"}}
	if issues := ReplayAssetFrom(src, book.Config{Overlays: []string{}}, a); len(issues) != 0 {
		t.Fatal("historical replay enabled prospective rules", issues)
	}
	a.Schedule[0].Amount++
	issues := ReplayAssetFrom(src, book.Config{Overlays: []string{}}, a)
	if len(issues) != 1 || issues[0].MsgCode != bookmsg.OverlayReplayMismatch {
		t.Fatal("disabled package lost exact replay", issues)
	}
}
