package overlay

import (
	"errors"
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
)

func TestWorkflowBindingsAreVersionedAndRejectLegacyExpressions(t *testing.T) {
	if BindingsVersion < 4 {
		t.Fatal("workflow contract must be explicitly versioned", BindingsVersion)
	}
	for _, expr := range []string{
		"journal.status == 'draft'", "has(journal.status)", "journal['status'] == 'posted'",
		"journal.lines.exists(l, has(l.evidence.approval))", "book.source.journal.closed",
		"{'status': 'posted'} == {}", "{'source': {'posted_by': 'owner'}} == {}",
	} {
		_, err := Load(mini("rules:\n- id: legacy\n  target: journal\n  assert: \""+expr+"\"\n  message: {en: Legacy workflow input}\n", ""), "t")
		if !errors.Is(err, ErrIncompatibleBindings) {
			t.Fatalf("%s: expected compatibility diagnostic, got %v", expr, err)
		}
	}
	_, err := Load(mini("", "functions:\n- name: workflow\n  params: [{name: j, type: map}]\n  returns: string\n  expr: j.status\n"), "t")
	if !errors.Is(err, ErrIncompatibleBindings) {
		t.Fatal("helper body bypassed compatibility diagnostic", err)
	}
}

func TestWorkflowFactsAreAbsentRecursivelyWithoutChangingSource(t *testing.T) {
	extra := map[string]any{
		"status": "posted", "approval": map[string]any{"by": "owner"},
		"source":          map[string]any{"closed_at": "2026-10-24", "journal": map[string]any{"status": "draft", "payee": "Shop"}},
		"records":         []any{map[string]any{"posted_by": "owner", "amount": int64(250000)}},
		"consumption_tax": map[string]any{"status": "taxable"}, "tax": map[string]any{"status": "exempt"},
		"registration": map[string]any{"status": "registered"},
	}
	want := map[string]any{
		"source":          map[string]any{"journal": map[string]any{"payee": "Shop"}},
		"records":         []any{map[string]any{"amount": int64(250000)}},
		"consumption_tax": map[string]any{"status": "taxable"}, "tax": map[string]any{"status": "exempt"},
		"registration": map[string]any{"status": "registered"},
	}
	if got := recordFacts(extra, ""); !reflect.DeepEqual(got, want) {
		t.Fatalf("facts: %#v", got)
	}
	if extra["status"] != "posted" || extra["approval"] == nil {
		t.Fatal("source metadata was mutated")
	}
	record := recordFacts(map[string]any{"evidence": map[string]any{"status": "posted", "date": "2026-10-24", "lines": []any{}}}, "").(map[string]any)["evidence"].(map[string]any)
	if _, present := record["status"]; present {
		t.Fatal("structural journal representation exposed lifecycle", record)
	}
	mixed := recordFacts(map[any]any{1: "fact", "status": "posted", "source": map[any]any{"approval": true, "amount": 10}}, "").(map[any]any)
	if _, present := mixed["status"]; present || mixed[1] != "fact" || mixed["source"].(map[any]any)["approval"] != nil {
		t.Fatal("mixed-key YAML mapping exposed workflow metadata", mixed)
	}
	for _, status := range []book.JournalStatus{book.StatusDraft, book.StatusPosted} {
		j := completionInput().Journal
		j.Status = status
		j.Lines[0].Extra = extra
		bound := bindJournal(j)
		if _, present := bound["status"]; present {
			t.Fatal("journal status exposed")
		}
		line := bound["lines"].([]any)[0].(map[string]any)
		if _, present := line["status"]; present || line["approval"] != nil {
			t.Fatal("nested lifecycle exposed", line)
		}
	}
	// Even computed keys cannot expose the hidden record status. Domain facts
	// remain readable, including literal indexing into consumption_tax.
	o, err := Load(mini("rules:\n- id: facts\n  target: journal\n  assert: \"!('sta' + 'tus' in journal) && book.consumption_tax['status'] == 'taxable' && line_count(journal) == 2\"\n  message: {en: Missing domain facts}\n", "functions:\n- name: line_count\n  params: [{name: j, type: map}]\n  returns: int\n  expr: size(j.lines)\n"), "t")
	if err != nil {
		t.Fatal(err)
	}
	if issues := o.ValidateJournal(book.Config{Extra: extra}, completionInput().Journal, "journal.md"); len(issues) != 0 {
		t.Fatal(issues)
	}
}

func TestWorkflowCannotBeAnOutputTarget(t *testing.T) {
	for _, field := range []string{"status", "source.approval", "nested.closed_at"} {
		files := mini("", "")
		files["t/fields.yaml"] = &fstest.MapFile{Data: []byte("fields:\n  line." + field + ": {type: string}\n")}
		if _, err := Load(files, "t"); !errors.Is(err, ErrIncompatibleBindings) {
			t.Fatal("workflow field declared", field, err)
		}
		delete(files, "t/fields.yaml")
		files["t/derive/d.yaml"] = &fstest.MapFile{Data: []byte("derivations:\n- id: lifecycle\n  target: line\n  field: " + field + "\n  when: 'true'\n  expr: \"'posted'\"\n  message: {en: Lifecycle}\n")}
		if _, err := Load(files, "t"); !errors.Is(err, ErrIncompatibleBindings) {
			t.Fatal("workflow derivation declared", field, err)
		}
	}
	if err := checkWorkflowValue(map[string]any{"status": "posted"}, ""); !errors.Is(err, ErrIncompatibleBindings) {
		t.Fatal("computed output key bypassed boundary", err)
	}
}

func TestJournalProposalIsIndependentOfCandidateWorkflowStatus(t *testing.T) {
	o := Embedded()["journal-balance"]
	in := completionInput()
	want, err := o.AutocompleteJournal(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []book.JournalStatus{book.StatusPosted, "closed", "reviewed"} {
		in.Journal.Status = status
		got, err := o.AutocompleteJournal(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("proposal changed for %s: %#v %v", status, got, err)
		}
	}
}
