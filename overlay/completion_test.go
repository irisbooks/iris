package overlay

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/irisbooks/iris/accounting/autocomplete"
	"github.com/irisbooks/iris/book"
)

func completionInput() autocomplete.Input {
	return autocomplete.Input{Config: book.Config{Currency: "JPY", SchemaVersion: 1, FiscalYear: 2026, FiscalStartMonth: 1}, Chart: book.ChartOfAccounts{Accounts: []book.Account{{Path: "Assets:Cash", Type: book.AccountAsset}, {Path: "Income:Sales", Type: book.AccountIncome}}}, Journal: book.Journal{SchemaVersion: 1, Status: book.StatusDraft, Date: book.Date{Time: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}, Lines: []book.JournalLine{{Account: "Assets:Cash", Side: book.SideDebit, Debit: 100}, {Account: "Income:Sales"}}}}
}

func TestBuiltinGenericCompletionAndDiscovery(t *testing.T) {
	o := Embedded()["journal-balance"]
	got, err := o.AutocompleteJournal(completionInput())
	if err != nil || got.ID != "journal.balance" || got.Source != Embedded()["journal-balance"].Pin() || got.Result.Journal.Lines[1].Credit != 100 {
		t.Fatalf("builtin completion: %+v %v", got, err)
	}
	if len(o.CompletionMetadata()) != 1 {
		t.Fatal(o.CompletionMetadata())
	}
}

func TestCustomCompletionReplacesBuiltinAndConflictsFail(t *testing.T) {
	files := fstest.MapFS{"test/overlay.yaml": {Data: []byte("id: test\nversion: 1\nrequires_bindings: 3\n")}, "test/completions/balance.yaml": {Data: []byte("id: journal.balance\ncall: balance\nwhen: 'true'\ndescription: {en: Custom completion}\n")}}
	o, err := Load(files, "test")
	if err != nil {
		t.Fatal(err)
	}
	got, err := o.AutocompleteJournal(completionInput())
	if err != nil || got.Source != "test@1" {
		t.Fatalf("custom completion: %+v %v", got, err)
	}
	files["test/completions/bad.yaml"] = &fstest.MapFile{Data: []byte("id: other\ncall: balance\nwhen: 'true'\nwith: \"{'unexpected': true}\"\ndescription: {en: Invalid parameters}\n")}
	o, err = Load(files, "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = o.AutocompleteJournal(completionInput()); err == nil || !strings.Contains(err.Error(), "parameters") {
		t.Fatalf("invalid completion silently skipped: %v", err)
	}
}

func TestCompletionProposalConflict(t *testing.T) {
	in := completionInput()
	in.Config.Units = []book.UnitDef{{Symbol: "FUND", Scale: 0}}
	in.Chart.Accounts = append(in.Chart.Accounts, book.Account{Path: "Assets:Fund", Type: book.AccountAsset})
	in.Journal.Date.Time = in.Journal.Date.AddDate(0, 1, 0)
	in.Journal.FilePath = "journals/2026-02/2026-02-01-sale.md"
	in.Journal.Lines = []book.JournalLine{{Account: "Assets:Cash", Side: book.SideDebit, Debit: 100}, {Account: "Assets:Fund", Side: book.SideCredit, Quantity: 1, Unit: "FUND"}}
	in.Config.Extra = map[string]any{"inventory": map[string]any{"params": map[string]any{"gain_account": "Income:Sales"}}}
	in.Journals = []book.Journal{{SchemaVersion: 1, FilePath: "journals/2026-01/2026-01-01-buy.md", Date: book.Date{Time: in.Journal.Date.AddDate(0, -1, 0)}, Status: book.StatusPosted, Lines: []book.JournalLine{{Account: "Assets:Fund", Side: book.SideDebit, Debit: 10, Quantity: 1, Unit: "FUND"}, {Account: "Assets:Fund", Side: book.SideDebit, Debit: 20, Quantity: 1, Unit: "FUND"}}}}
	files := fstest.MapFS{"test/overlay.yaml": {Data: []byte("id: test\nversion: 1\nrequires_bindings: 3\n")}, "test/completions/average.yaml": {Data: []byte("id: other.average\ncall: inventory\nwhen: 'true'\nwith: \"{'gain_account': 'Income:Sales', 'method': 'moving-average'}\"\ndescription: {en: Average completion}\n")}}
	o, err := Load(files, "test")
	if err != nil {
		t.Fatal(err)
	}
	o, err = Compose("", []*Overlay{o, Embedded()["inventory-disposal"]}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = o.AutocompleteJournal(in)
	var conflict ConflictingCompletionsError
	if !errors.As(err, &conflict) || !errors.Is(err, ErrConflictingCompletions) || !strings.Contains(err.Error(), "conflicting") {
		t.Fatal("different proposals accepted", err)
	}
	// A host shows each proposal with what its completion says it does.
	ids := map[string]string{}
	for _, choice := range conflict.Choices {
		ids[choice.ID] = choice.Description["en"]
	}
	if len(conflict.Choices) != 2 || ids["other.average"] != "Average completion" || ids["inventory.complete"] == "" || conflict.Choices[0].Result.Journal.Lines[1].Credit == conflict.Choices[1].Result.Journal.Lines[1].Credit {
		t.Fatalf("%+v", conflict.Choices)
	}
}

// On an entry that is already whole, the balancing rule changes nothing. A rule
// that adds lines is then the only proposal, not one side of a disagreement.
func TestAnUnchangedEntryIsNotAProposal(t *testing.T) {
	in := completionInput()
	in.Journal.Lines[1].Side, in.Journal.Lines[1].Credit = book.SideCredit, 100
	in.Chart.Accounts = append(in.Chart.Accounts, book.Account{Path: "Expenses:Fees", Type: book.AccountExpense})
	files := fstest.MapFS{"test/overlay.yaml": {Data: []byte("id: test\nversion: 1\nrequires_bindings: 6\n")}, "test/completions/fee.yaml": {Data: []byte("id: bank.fee\ncall: postings\nwhen: '!journal.lines.exists(l, l.account == \"Expenses:Fees\")'\nwith: \"{'amounts': [], 'append': [{'account': 'Expenses:Fees', 'side': 'debit', 'amount': 10}, {'account': 'Assets:Cash', 'side': 'credit', 'amount': 10}]}\"\ndescription: {en: Adds the bank fee}\n")}}
	fee, err := Load(files, "test")
	if err != nil {
		t.Fatal(err)
	}
	o, err := Compose("", []*Overlay{fee, Embedded()["journal-balance"]}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := o.AutocompleteJournal(in)
	if err != nil || got.ID != "bank.fee" || len(got.Result.Journal.Lines) != 4 {
		t.Fatalf("%+v %v", got, err)
	}
	only, err := Embedded()["journal-balance"].AutocompleteJournal(in)
	if err != nil || only.ID != "journal.balance" || !reflect.DeepEqual(only.Result.Journal.Lines, in.Journal.Lines) {
		t.Fatalf("an unchanged entry still answers with no change: %+v %v", only, err)
	}
}

func TestBookCompletionSettingsAndInvalidDefinitions(t *testing.T) {
	parent, err := Load(fstest.MapFS{"test/overlay.yaml": {Data: []byte("id: test\nversion: 1\nrequires_bindings: 3\n")}}, "test")
	if err != nil {
		t.Fatal(err)
	}
	tree := fstest.MapFS{
		book.DirOverlays + "/overlay.yaml":             {Data: []byte("id: book\nextends: test@1\n")},
		book.DirOverlays + "/completions/balance.yaml": {Data: []byte("id: journal.balance\ncall: balance\nwhen: params.enabled == true\nparams: [{name: enabled, type: bool}]\ndescription: {en: Book balance}\n")},
	}
	merged, err := LoadBookLayer(tree, book.DirOverlays, parent)
	if err != nil {
		t.Fatal(err)
	}
	in := completionInput()
	in.Config.Extra = map[string]any{"overlay_settings": map[string]any{"book": map[string]any{"completions": map[string]any{"journal.balance": map[string]any{"params": map[string]any{"enabled": true}}}}}}
	if err := merged.ValidateSettings(in.Config); err != nil {
		t.Fatal(err)
	}
	got, err := merged.AutocompleteJournal(in)
	if err != nil || !strings.HasPrefix(got.Source, "book:") || got.Result.Journal.Lines[1].Credit != 100 {
		t.Fatalf("book completion: %+v %v", got, err)
	}
	if len(parent.Completions) != 0 {
		t.Fatal("book layer mutated published parent")
	}
	for _, definition := range []string{
		"id: local\ncall: unknown\nwhen: 'true'\ndescription: {en: Bad primitive}\n",
		"id: local\ncall: balance\nwhen: '17'\ndescription: {en: Nonboolean guard}\n",
		"id: local\ncall: balance\nwhen: 'true'\nwiht: '{}'\ndescription: {en: Misspelled input}\n",
	} {
		tree[book.DirOverlays+"/completions/balance.yaml"] = &fstest.MapFile{Data: []byte(definition)}
		if _, err := LoadBookLayer(tree, book.DirOverlays, parent); err == nil {
			t.Fatal("invalid completion accepted", definition)
		}
	}
}

func TestExplicitCompletionPinDoesNotMixImplicitVersions(t *testing.T) {
	old, err := Load(fstest.MapFS{
		"journal-balance/overlay.yaml":             {Data: []byte("id: journal-balance\nversion: 2026.09.1\nrequires_bindings: 3\n")},
		"journal-balance/completions/balance.yaml": {Data: []byte("id: journal.balance\ncall: balance\nwhen: 'true'\ndescription: {en: Older balancing function}\n")},
	}, "journal-balance")
	if err != nil {
		t.Fatal(err)
	}
	selected, err := Compose("US", []*Overlay{old}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := selected.AutocompleteJournal(completionInput())
	if err != nil || got.Source != old.Pin() || len(selected.CompletionMetadata()) != 1 {
		t.Fatalf("pinned completion mixed with implicit version: %+v %v", got, err)
	}
	special, err := Load(fstest.MapFS{
		"special/overlay.yaml":             {Data: []byte("id: special\nversion: 1\nrequires_bindings: 3\n")},
		"special/completions/balance.yaml": {Data: []byte("id: journal.balance\ncall: balance\nwhen: 'true'\ndescription: {en: Specialist override}\n")},
	}, "special")
	if err != nil {
		t.Fatal(err)
	}
	combined, err := Compose("US", []*Overlay{special, old}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err = combined.AutocompleteJournal(completionInput())
	if err != nil || got.Source != special.Pin() || len(combined.CompletionMetadata()) != 1 {
		t.Fatalf("balancing override: %+v %v", got, err)
	}
	if len(old.Completions) != 1 || old.Completions[0].Owner != "journal-balance" {
		t.Fatal("composition mutated balancing package")
	}
}
