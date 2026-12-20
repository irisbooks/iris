package overlay

import (
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/accounting/autocomplete"
	"github.com/irisbooks/iris/book"
)

// fixtureFS copies a testdata tree so a test can change a few of its files.
func fixtureFS(t *testing.T, root string, edits map[string]func(string) string) fstest.MapFS {
	t.Helper()
	out := fstest.MapFS{}
	src := os.DirFS(root)
	err := fs.WalkDir(src, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}
		if edit := edits[p]; edit != nil {
			raw = []byte(edit(string(raw)))
		}
		out[p] = &fstest.MapFile{Data: raw}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A published package names its completion and describes its inventory policy
// under bindings 7, and the result carries both for a host to show.
func TestPackagesNameCompletionsAndDescribePolicies(t *testing.T) {
	const name = "name: {en: Shares sold, ja: 株式の売却}\n"
	const description = "description: {en: Average cost per share, rounded up to the yen and pooled across accounts., ja: 1株当たりの平均取得価額。円未満を切り上げ、口座をまとめて計算します。}\n"
	edits := map[string]func(string) string{
		"jp-securities-basis/completions/disposal.yaml": func(s string) string { return s + name },
		"jp-securities-basis/inventory/shares.yaml":     func(s string) string { return s + description },
	}
	if _, err := Load(fixtureFS(t, "testdata/investments", edits), "jp-securities-basis"); err == nil || !strings.Contains(err.Error(), "bindings 7") {
		t.Fatal("bindings 6 accepted a name or description:", err)
	}
	edits["jp-securities-basis/overlay.yaml"] = func(s string) string {
		return strings.Replace(s, "requires_bindings: 6", "requires_bindings: 7", 1)
	}
	files := fixtureFS(t, "testdata/investments", edits)
	src := composedSource{}
	var parts []*Overlay
	for _, id := range []string{"jp-securities-basis", "jp-rsu", "jp-foreign-currency"} {
		o, err := Load(files, id)
		if err != nil {
			t.Fatal(id, err)
		}
		src[o.Pin()] = o
		parts = append(parts, o)
	}
	o, err := Compose("JP", parts, src)
	if err != nil {
		t.Fatal(err)
	}
	cfg, chart := investmentBook(t)
	vest, err := o.AutocompleteJournal(autocomplete.Input{Config: cfg, Chart: chart, Journal: investmentJournal(t, cfg, "journals/05-vest.md", "2026-05-01", vestLines)})
	if err != nil {
		t.Fatal(err)
	}
	vest.Result.Journal.Status = book.StatusPosted
	sale := investmentJournal(t, cfg, "journals/06-sale.md", "2026-06-01", `
  - {account: 'Assets:AMZN', credit: null, quantity: 40, unit: AMZN}
  - {account: 'Assets:USD', debit: 696000, quantity: 4800, unit: USD}
`)
	got, err := o.AutocompleteJournal(autocomplete.Input{Config: cfg, Chart: chart, Journal: sale, Journals: []book.Journal{vest.Result.Journal}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name["ja"] != "株式の売却" || got.Policy != "jp-securities-basis.shares" || !strings.HasPrefix(got.PolicyDescription["en"], "Average cost per share") || got.SourceName != nil {
		t.Fatalf("name %v, policy %q %v, source name %v", got.Name, got.Policy, got.PolicyDescription, got.SourceName)
	}
	listed := false
	for _, item := range o.CompletionMetadata() {
		if item["id"] == "inventory.complete" {
			listed = item["name"].(map[string]string)["en"] == "Shares sold"
		}
	}
	if !listed {
		t.Fatal("discovery lost the completion's name")
	}
}

// A book's own layer may name itself and its completions, and give posting
// reasons, under any bindings: only the binary at hand evaluates it. The same
// reasons in a package need bindings 7.
func TestBookLayersNameThemselvesAndExplainPostings(t *testing.T) {
	const fee = "id: bank.fee\ncall: postings\nwhen: 'true'\nname: {en: Bank fee}\nwith: \"{'amounts': [{'line': 1, 'side': 'credit', 'amount': 110, 'reason': {'en': 'The bank keeps 10 of each 100.'}}]}\"\ndescription: {en: Records the bank's fee}\n"
	parentFiles := fstest.MapFS{"test/overlay.yaml": {Data: []byte("id: test\nversion: 1\nrequires_bindings: 6\n")}}
	parent, err := Load(parentFiles, "test")
	if err != nil {
		t.Fatal(err)
	}
	in := completionInput()
	in.Journal.Lines = []book.JournalLine{{Account: "Assets:Cash", Side: book.SideDebit}, {Account: "Income:Sales", Side: book.SideCredit}}

	layer := fstest.MapFS{
		"config/overlays/overlay.yaml":              {Data: []byte("extends: test@1\nname: {en: Our own rules, ja: この帳簿のルール}\n")},
		"config/overlays/completions/bank-fee.yaml": {Data: []byte(fee)},
	}
	o, err := LoadBookLayer(layer, "config/overlays", parent)
	if err != nil {
		t.Fatal(err)
	}
	got, err := o.AutocompleteJournal(in)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name["en"] != "Bank fee" || got.SourceName["ja"] != "この帳簿のルール" || got.Result.Reasons[1]["en"] != "The bank keeps 10 of each 100." || got.Result.Journal.Lines[0].Debit != 110 {
		t.Fatalf("name %v, source %v, reasons %v, lines %+v", got.Name, got.SourceName, got.Result.Reasons, got.Result.Journal.Lines)
	}

	packaged := fstest.MapFS{
		"test/overlay.yaml":              {Data: []byte("id: test\nversion: 1\nrequires_bindings: 6\n")},
		"test/completions/bank-fee.yaml": {Data: []byte(strings.Replace(fee, "name: {en: Bank fee}\n", "", 1))},
	}
	p, err := Load(packaged, "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.AutocompleteJournal(in); err == nil || !strings.Contains(err.Error(), "bindings 7") {
		t.Fatal("a bindings 6 package gave posting reasons:", err)
	}
	bad := fstest.MapFS{
		"config/overlays/overlay.yaml":              {Data: []byte("extends: test@1\nname: {ja: 英語がない}\n")},
		"config/overlays/completions/bank-fee.yaml": {Data: []byte(fee)},
	}
	if _, err := LoadBookLayer(bad, "config/overlays", parent); err == nil || !strings.Contains(err.Error(), "English") {
		t.Fatal("a book layer name without English was accepted:", err)
	}
}
