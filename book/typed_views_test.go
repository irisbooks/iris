package book

import (
	"reflect"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book/booktext"
)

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
	if _, err := HasAccountingViews("config/book.yaml", []byte(strings.Repeat("x", booktext.MaxConfigBytes+1))); err == nil {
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
