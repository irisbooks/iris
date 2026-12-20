package autocomplete

import (
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
)

func TestPostingProposalGuardsAreIndependentOfOverlays(t *testing.T) {
	in := Input{Config: book.Config{FiscalYear: 2026}, Journal: book.Journal{
		Status: book.StatusDraft, Date: book.Date{Time: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)},
		Lines: []book.JournalLine{{Account: "Assets:Stock", Side: book.SideDebit, Unit: "STOCK", Quantity: 10, Extra: map[string]any{"evidence": "kept"}}, {Account: "Income:Award", Side: book.SideCredit}},
	}}
	// Exercise the proposal boundary directly; chart/type validation is also
	// performed by Call for every native completion, even with no Overlay.
	patch := func(index int64, side string, amount any) any {
		return map[string]any{"line": index, "side": side, "amount": amount}
	}
	good := map[string]any{"amounts": []any{patch(0, "debit", int64(100)), patch(1, "credit", int64(100))}}
	result, err := completePostings(in, good)
	if err != nil || result.Journal.Lines[0].Debit != 100 || result.Journal.Lines[1].Credit != 100 || result.Journal.Lines[0].Extra["evidence"] != "kept" || in.Journal.Lines[0].Debit != 0 {
		t.Fatal(result, err)
	}
	for _, params := range []map[string]any{
		{"amounts": []any{patch(0, "debit", float64(100))}},
		{"amounts": []any{patch(-1, "debit", int64(100))}},
		{"amounts": []any{patch(0, "debit", int64(100)), patch(0, "debit", int64(100))}},
		{"amounts": []any{patch(0, "credit", int64(100))}},
		{"amounts": []any{patch(0, "debit", int64(-100))}},
		{"amounts": []any{patch(0, "debit", int64(100)), patch(1, "credit", int64(90))}},
		{"amounts": []any{}, "status": "posted"},
		{"amounts": []any{map[string]any{"line": int64(0), "side": "debit", "amount": int64(100), "account": "other"}}},
		{"amounts": []any{}, "append": []any{map[string]any{"account": "Income:Award", "side": "credit", "amount": float64(100)}}},
	} {
		before := in.Journal
		if _, err := completePostings(in, params); err == nil || !reflect.DeepEqual(before, in.Journal) {
			t.Fatalf("accepted or mutated input: %#v, %v", params, err)
		}
	}
	in.Journal = result.Journal
	good["amounts"] = []any{patch(0, "debit", int64(101)), patch(1, "credit", int64(101))}
	if _, err := completePostings(in, good); err == nil {
		t.Fatal("overwrote an existing balanced value")
	}
	// Overflow across individually representable appended amounts still fails.
	in.Journal.Lines = []book.JournalLine{{Account: "a", Side: book.SideDebit, Debit: math.MaxInt64}, {Account: "b", Side: book.SideCredit, Credit: math.MaxInt64}}
	if _, err := completePostings(in, map[string]any{"amounts": []any{}, "append": []any{map[string]any{"account": "a", "side": "debit", "amount": int64(1)}}}); err == nil {
		t.Fatal("accepted total overflow")
	}
}
