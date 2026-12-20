package overlay

import (
	"context"
	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"reflect"
	"testing"
	"time"
)

func TestRecipeStreamingSumsPreservesAccountSelection(t *testing.T) {
	ov := demoSet(t)
	cfg := book.Config{Region: "JP"}
	journals := []book.Journal{{Date: book.NewDate(2026, 6, 1), Status: book.StatusPosted, Lines: []book.JournalLine{{Account: "Income:Sales", Credit: 100}, {Account: "Income:Other", Credit: 50}, {Account: "Bank", Debit: 150}}}}
	params := map[string]any{"accounts": map[string]any{"exact": []any{"Income:Sales"}}, "from": "2026-01-01", "to": "2026-12-31"}
	want, err := ov.RunRecipe("jp-sales-demo.monthly-sales", params, RunContext{Book: cfg, Journals: journals})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	got, err := ov.RunRecipe("jp-sales-demo.monthly-sales", params, RunContext{Book: cfg, Sums: func(keys []string, from, to time.Time, selectors []map[string]any) (accounting.SumStatement, error) {
		calls++
		acc := accounting.NewSumAccumulator(keys, from, to)
		for _, j := range journals {
			if err := acc.Add(context.Background(), SelectJournalAccounts(j, selectors), accounting.SumLimits{}); err != nil {
				return accounting.SumStatement{}, err
			}
		}
		return acc.Statement(), nil
	}})
	if err != nil || calls != 1 || !reflect.DeepEqual(want.Figures, got.Figures) {
		t.Fatalf("streamed account selection changed figures: got=%+v want=%+v calls=%d err=%v", got, want, calls, err)
	}
	if issues := ov.ValidateFilingWithContext(book.Filing{Source: want.Source, Figures: want.Figures}, "filings/sales.md", RunContext{Book: cfg, Sums: func(keys []string, from, to time.Time, selectors []map[string]any) (accounting.SumStatement, error) {
		js := []book.Journal{}
		for _, j := range journals {
			js = append(js, SelectJournalAccounts(j, selectors))
		}
		return accounting.SumBy(js, keys, from, to), nil
	}}); len(issues) > 0 {
		t.Fatalf("streamed filing did not replay: %+v", issues)
	}
}
