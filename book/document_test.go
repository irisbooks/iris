package book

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
				path = FileBook
			} else {
				b = append(append([]byte("---\n"), b...), []byte("---\nShared body.\n")...)
			}
			d, err := ParseDocument(path, b)
			if err != nil {
				t.Fatal(err)
			}
			set := ViewSet{Names: []string{"management", "tax"}, Default: "management"}
			if path == FileBook {
				set, err = d.BookViews()
				if err != nil {
					t.Fatal(err)
				}
			}
			before, err := d.Serialize()
			if err != nil {
				t.Fatal(err)
			}
			for _, view := range set.Names {
				root := resolvedMap(t, d, set, view)
				if _, ok := root["views"]; ok {
					t.Fatal("views leaked into effective record")
				}
			}
			after, _ := d.Serialize()
			if string(before) != string(after) {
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
	serialized, _ := edited.Serialize()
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
		d := testDocument(t, FileBook, source)
		if _, err := d.BookViews(); err == nil {
			t.Fatal("accepted ambiguous default")
		}
	}
	d := testDocument(t, "assets/example.md", "---\nviews: {view: unknown}\n---\n")
	if _, err := d.Resolve(ViewSet{Names: []string{"tax"}, Default: "tax"}, ""); err == nil {
		t.Fatal("unknown local selector accepted")
	}
	for _, source := range []string{"name: simple", "views: {view: tax}", "views: [{view: tax}]"} {
		d := testDocument(t, FileBook, source)
		set, err := d.BookViews()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := set.Select(""); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUnresolvedViewsCannotReachTypedWriters(t *testing.T) {
	if _, err := ParseConfigBytes([]byte("views: {view: tax}")); err == nil {
		t.Fatal("unresolved config accepted")
	}
	content := []byte("---\nviews: {view: tax}\nlines: [{account: A, debit: 1}, {account: B, credit: 1}]\n---\n")
	if _, err := ParseJournalBytes("journals/example.md", content, 0, Units{}); err == nil {
		t.Fatal("unresolved journal accepted")
	}
	if _, err := ParseAssetBytes("assets/example.md", content, 0); err == nil {
		t.Fatal("unresolved asset accepted")
	}
}

func TestTypedReadersCannotDiscardDirectOrMergedViewPayloads(t *testing.T) {
	readers := map[string]func([]byte) error{
		"config/book.yaml":              func(raw []byte) error { _, err := ParseConfigBytes(raw); return err },
		"config/chart-of-accounts.yaml": func(raw []byte) error { _, err := ParseChartBytes(raw); return err },
		"config/rules.yaml":             func(raw []byte) error { _, err := ParseRulesBytes(raw); return err },
		"journals/2026/source.md": func(raw []byte) error {
			_, err := ParseJournalBytes("journals/2026/source.md", raw, 0, Units{})
			return err
		},
		"assets/2026/source.md": func(raw []byte) error { _, err := ParseAssetBytes("assets/2026/source.md", raw, 0); return err },
	}
	for path, read := range readers {
		for name, text := range map[string]string{
			"direct": "views: {view: alternate, currency: USD}\n",
			"merged": "template: &template\n  views: {view: alternate, currency: USD}\n<<: *template\n",
			"null":   "views: null\n",
		} {
			t.Run(path+"/"+name, func(t *testing.T) {
				if strings.HasPrefix(path, DirJournals+"/") {
					text = "date: 2026-10-24\nstatus: draft\nlines:\n- {account: Assets:Cash, debit: 1000}\n- {account: Expenses:Other, credit: 1000}\n" + text
				}
				if strings.HasSuffix(path, ".md") {
					text = "---\n" + text + "---\n"
				}
				err := read([]byte(text))
				if strings.HasPrefix(path, DirJournals+"/") && name == "merged" {
					// Journals refuse merge keys outright, before views are read.
					if err == nil || !strings.Contains(err.Error(), "merge keys") {
						t.Fatal("journal accepted a merged view payload", err)
					}
					return
				}
				if err == nil || !strings.Contains(err.Error(), "resolve accounting views") {
					t.Fatal("typed decode did not refuse unresolved views", err)
				}
			})
		}
	}
}

func TestAccountingViewPresenceCheckDoesNotResolveOrRewrite(t *testing.T) {
	for _, test := range []struct {
		source string
		want   bool
	}{
		{"views: {view: alternate, when: 'unknown_function()'}\n", true},
		{"views: null\n", true},
		{"template: &template {views: {view: alternate}}\n<<: *template\n", true},
		{"evidence: {views: {value: reference}}\n", false},
		{"payee: Ordinary source\n", false},
	} {
		source := []byte("---\n" + test.source + "---\nShared body.\n")
		before := string(source)
		got, err := HasAccountingViews("journals/2026/source.md", source)
		if err != nil || got != test.want || string(source) != before {
			t.Fatal(got, test.want, err)
		}
	}
	if _, err := HasAccountingViews("config/book.yaml", []byte(strings.Repeat("x", MaxConfigBytes+1))); err == nil {
		t.Fatal("unbounded presence read")
	}
}

func TestJournalLotRoundTrip(t *testing.T) {
	content := []byte("---\nschema_version: 1\ndate: 2026-12-31\nstatus: draft\nlines: [{account: Assets:Shares, credit: 12.34, quantity: 0.25, unit: FUND, lot: A}, {account: Assets:Cash, debit: 12.34}]\n---\n")
	units := Units{Units: []UnitDef{{Symbol: "FUND", Scale: 2}}}
	j, err := ParseJournalBytes("journals/example.md", content, 2, units)
	if err != nil {
		t.Fatal(err)
	}
	if j.Lines[0].Credit != 1234 || j.Lines[0].Quantity != 25 || j.Lines[0].Lot != "A" || j.Lines[0].Side != SideCredit {
		t.Fatal(j.Lines)
	}
	b, err := SerializeJournal(j, 2, units)
	if err != nil {
		t.Fatal(err)
	}
	again, err := ParseJournalBytes("journals/example.md", b, 2, units)
	if err != nil || !reflect.DeepEqual(j, again) {
		t.Fatalf("journal did not round trip: %v\n%s", err, b)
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
