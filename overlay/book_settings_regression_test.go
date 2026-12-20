package overlay

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
)

func TestNewBookDefinitionsHaveStableSettingsOwner(t *testing.T) {
	parts := map[string]*Overlay{"jp-small-asset-deduction": Embedded()["jp-small-asset-deduction"]}
	for _, id := range []string{"alpha", "beta"} {
		o, err := Load(fstest.MapFS{id + "/overlay.yaml": {Data: []byte("id: " + id + "\nversion: 1\n")}}, id)
		if err != nil {
			t.Fatal(err)
		}
		parts[id] = o
	}
	for _, ids := range [][]string{{"alpha"}, {"beta"}, {"alpha", "beta"}, {"alpha", "jp-small-asset-deduction"}} {
		selected := []*Overlay{}
		for _, id := range ids {
			selected = append(selected, parts[id])
		}
		parent, err := Compose("JP", selected, nil)
		if err != nil {
			t.Fatal(err)
		}
		tree := fstest.MapFS{
			book.DirOverlays + "/overlay.yaml":       {Data: []byte("id: house\nextends: [" + strings.Join(parent.Pins(), ", ") + "]\n")},
			book.DirOverlays + "/rules/local.yaml":   {Data: []byte("rules:\n- id: local.memo\n  target: line\n  params: [{name: memo, type: string}]\n  assert: line.memo == params.memo\n  message: {en: Memo differs}\n")},
			book.DirOverlays + "/derive/local.yaml":  {Data: []byte("derivations:\n- id: local.channel\n  target: line\n  params: [{name: channel, type: string}]\n  when: '!has(line.sales)'\n  field: sales.channel\n  expr: params.channel\n  message: {en: Channel proposal}\n")},
			book.DirOverlays + "/recipes/local.yaml": {Data: []byte("id: local\noutput: figures\ndescription: {en: Local figures}\nparams: [{name: memo, type: string}]\nresult: >-\n  {'memo': memo}\n")},
		}
		merged, err := LoadBookLayer(tree, book.DirOverlays, parent)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := book.ParseConfigBytes([]byte(`overlay_settings:
  book:
    rules:
      local.memo: {params: {memo: invoice}}
    derivations:
      local.channel: {params: {channel: store}}
    recipes:
      local: {params: {memo: invoice}}
`))
		if err != nil {
			t.Fatal(err)
		}
		if err := merged.ValidateSettings(cfg); err != nil {
			t.Fatalf("pins %v changed settings key: %v", ids, err)
		}
		issues := merged.ValidateJournal(cfg, book.Journal{Lines: []book.JournalLine{{Memo: "other"}}}, "x")
		if len(issues) != 1 || issues[0].Code != "local.memo" {
			t.Fatalf("pins %v: %v", ids, issues)
		}
		res, err := merged.RunRecipe(parent.ID+".local", nil, RunContext{Book: cfg})
		if err != nil || res.Figures["memo"] != "invoice" {
			t.Fatalf("local recipe defaults: %v %v", res, err)
		}
	}
}

func TestPublishedBookIDIsReserved(t *testing.T) {
	_, err := Load(fstest.MapFS{"book/overlay.yaml": {Data: []byte("id: book\nversion: 1\n")}}, "book")
	if err == nil {
		t.Fatal("published package can shadow the book settings namespace")
	}
}

func TestWithheldBookSettingsStillRejectNativeDates(t *testing.T) {
	cfg, err := book.ParseConfigBytes([]byte("overlay_settings:\n  book:\n    rules:\n      local.date: {params: {cutoff: 2026-09-01}}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := Embedded()["jp-small-asset-deduction"].ValidatePublishedSettings(cfg); err == nil || !strings.Contains(err.Error(), "quote") {
		t.Fatalf("withheld layer allowed projection to change a date: %v", err)
	}
}
