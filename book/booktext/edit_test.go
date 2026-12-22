package booktext

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// An edit whose file wouldn't read back as asked is refused, naming the
// place, whichever way the file would be written.
func TestEditsThatDoNotReadBackAreRefused(t *testing.T) {
	d := testDocument(t, "journals/2026-01/x.md", "---\npayee: Shop\nlines:\n  - {account: A, debit: 100}\n---\nBody.\n")
	for name, tc := range map[string]struct {
		edit func(*Revision) error
		want string
	}{
		"a key written twice": {func(r *Revision) error {
			r.Root.Content = append(r.Root.Content, StringNode("payee"), StringNode("Cafe"))
			return nil
		}, "payee"},
		"a file past its size limit": {func(r *Revision) error {
			r.Body = []byte(strings.Repeat("x", MaxJournalBytes))
			return nil
		}, "exceeds"},
	} {
		if next, err := d.Rewrite(tc.edit); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want an error naming %q", name, err, tc.want)
		} else if next != nil {
			t.Errorf("%s: a refused edit returned a document", name)
		}
	}
	if got := MappingValue(d.Root(), "payee").Value; got != "Shop" {
		t.Errorf("a refused edit changed its source: payee %q", got)
	}
}

// revise takes the first rendering that reads back as the edit asked, so a
// rendering that drops or changes something else is passed over.
func TestReviseSkipsARenderingThatChangesSomethingElse(t *testing.T) {
	d := testDocument(t, ConfigFile, "name: Shop\nregion: JP\n")
	want := d.revision()
	want.Set("name", StringNode("Cafe"))
	text := func(s string) func(*Revision) ([]byte, error) {
		return func(*Revision) ([]byte, error) { return []byte(s), nil }
	}
	next, err := d.revise(want, text("name: Cafe\n"), text("name: Cafe\nregion: US\n"), text("name: Cafe\nregion: JP\nextra: 1\n"), text("region: JP\nname: Cafe # kept\n"))
	if err != nil || string(next.Bytes()) != "region: JP\nname: Cafe # kept\n" {
		t.Fatalf("got %v, %v", next, err)
	}
	if _, err := d.revise(want, text("name: Cafe\n")); err == nil || !strings.Contains(err.Error(), "region") {
		t.Fatalf("a dropped key: %v", err)
	}
}

func TestSetScalarsKeepsTheRestAsWritten(t *testing.T) {
	d := testDocument(t, ConfigFile, "name:   Shop   # ours\n'book_id': old # id\nunits:\n    - {symbol: BTC}\n")
	next, err := d.SetScalars(Scalar{Key: "book_id", Text: QuoteText("new")}, Scalar{Key: "year", Text: "2027", After: "name"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(next.Bytes()), "name:   Shop   # ours\nyear: 2027\nbook_id: new # id\nunits:\n    - {symbol: BTC}\n"; got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	var held map[string]any
	if err := yaml.Unmarshal(next.Bytes(), &held); err != nil || held["year"] != 2027 {
		t.Fatal(held, err)
	}
}

// What a document hands out is a copy: changing it changes no document.
func TestRootAndBytesAreCopies(t *testing.T) {
	d := testDocument(t, ConfigFile, "name: Shop\n")
	MappingValue(d.Root(), "name").Value = "Cafe"
	d.Bytes()[0] = 'X'
	if got := MappingValue(d.Root(), "name").Value; got != "Shop" || string(d.Bytes()) != "name: Shop\n" {
		t.Fatalf("the document changed: %q, %q", got, d.Bytes())
	}
}
