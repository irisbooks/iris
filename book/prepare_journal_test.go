package book

import (
	"reflect"
	"strings"
	"testing"
)

func TestPreparedFieldEditPreservesOtherViewsAndSourceFacts(t *testing.T) {
	source := strings.Replace(approvalSource, "custom: {evidence: original}", "custom: {evidence: original}\n    lines: [{account: Assets:Fund, debit: 1234, tax: {rate: '10'}}, {account: Assets:Cash, credit: 1234}]", 1)
	doc := testDocument(t, "journals/2026-10/item.md", source)
	set := ViewSet{Names: []string{"tax", "management"}, Default: "tax"}
	before := resolvedMap(t, doc, set, "management")
	prepared, err := doc.PrepareJournalFields("tax", []JournalFieldEdit{{Line: 0, Field: "tax.amount", Value: int64(100)}, {Line: 0, Field: "preparation_source.tax.amount", Value: map[string]any{"point": "policy.amount", "inputs": map[string]any{"line.debit": 1234}}}}, doc.Hash())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, resolvedMap(t, prepared, set, "management")) {
		t.Fatal("preparation changed another view or shared source")
	}
	selected := resolvedMap(t, prepared, set, "tax")["lines"].([]any)[0].(map[string]any)
	if selected["tax"].(map[string]any)["amount"] != 100 || selected["preparation_source"] == nil {
		t.Fatal("selected view lost field/source", selected)
	}
	raw, err := prepared.Serialize()
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"# Keep the review note.", "9007199254740993", "Evidence **and comments** remain.", "lot: {source: original}"} {
		if !strings.Contains(string(raw), text) {
			t.Fatal("source text lost", text)
		}
	}
	if _, err := doc.PrepareJournalFields("tax", nil, "stale"); err == nil {
		t.Fatal("stale source accepted")
	}
	for _, field := range []string{"debit", "tax.approved_by", "tax.rate", "tax.rate.invalid"} {
		if _, err := doc.PrepareJournalFields("tax", []JournalFieldEdit{{Line: 0, Field: field, Value: 0}}, doc.Hash()); err == nil {
			t.Fatal("core/recorded field replaced", field)
		}
	}
}
