package main

import (
	jsonv2 "encoding/json/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
)

func TestAnalyticsLocalExportIndependentAnnualBooks(t *testing.T) {
	if _, err := exec.LookPath("duckdb"); err != nil {
		t.Skip("native DuckDB required for CLI artifact integration")
	}
	isolateCredentials(t)
	previous := yearendTestBook(t)
	if code := runYearend(t, previous); code != 0 {
		t.Fatal(code)
	}
	next := nextBook(previous)
	configPath := filepath.Join(next, book.FileBook)
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "previous_book_id:") || strings.Contains(string(raw), "series_id:") {
		t.Fatal("annual relationship written")
	}
	output := filepath.Join(t.TempDir(), "portfolio.duckdb")
	if code := silence(t, func(e *env) int {
		return cmdAnalytics(e, []string{"export", "--books-dir", filepath.Dir(previous), "--out", output})
	}); code != 0 {
		t.Fatalf("export=%d", code)
	}
	result, err := exec.Command("duckdb", "-readonly", "-json", output, "-c", "SELECT sum(valuation)::BIGINT AS value, sum(cost)::BIGINT AS cost FROM portfolio_at('2026-01-01','JPY',0)").CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v", result, err)
	}
	var rows []struct {
		Value int64 `json:"value"`
		Cost  int64 `json:"cost"`
	}
	if err = jsonv2.Unmarshal(result, &rows); err != nil || len(rows) != 1 || rows[0].Value != 130000 || rows[0].Cost != 130000 {
		t.Fatalf("%s %v", result, err)
	}
	// Exporting the new year alone must preserve the same opening amounts.
	standalone := filepath.Join(t.TempDir(), "standalone.duckdb")
	if code := silence(t, func(e *env) int { return cmdAnalytics(e, []string{"export", "--out", standalone, next}) }); code != 0 {
		t.Fatal(code)
	}
	alone, err := exec.Command("duckdb", "-readonly", "-json", standalone, "-c", "SELECT sum(valuation)::BIGINT AS value, sum(cost)::BIGINT AS cost FROM portfolio_at('2026-01-01','JPY',0)").CombinedOutput()
	if err != nil || string(alone) != string(result) {
		t.Fatalf("standalone=%s combined=%s err=%v", alone, result, err)
	}
}

// An export leaves out entries dated after their book's year, and says how many.
func TestAnalyticsExportCountsEntriesAfterTheYear(t *testing.T) {
	if _, err := exec.LookPath("duckdb"); err != nil {
		t.Skip("native DuckDB required for CLI artifact integration")
	}
	isolateCredentials(t)
	root := yearendTestBook(t)
	writeJournal(t, filepath.Join(root, "journals/2026-01/early.md"), strings.ReplaceAll(lateExpense2025, "2025-12-20", "2026-01-05"))
	out := captureStdout(t, func(e *env) int {
		return cmdAnalytics(e, []string{"export", "--json", "--out", filepath.Join(t.TempDir(), "facts.duckdb"), root})
	})
	var got struct {
		EntriesAfterYear int `json:"entriesAfterYear"`
	}
	if err := jsonv2.Unmarshal([]byte(out), &got); err != nil || got.EntriesAfterYear != 1 {
		t.Fatalf("%v\n%s", err, out)
	}
}
