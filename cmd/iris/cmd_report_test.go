package main

import (
	jsonv2 "encoding/json/v2"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/irisbooks/iris/accounting"
)

// reportTestBook inits a book and writes two posted journals plus one
// draft entry (which reports exclude by default). Uses the JP-ja default
// chart seeded by `iris init`; accounts are prefix-classifiable.
func reportTestBook(t *testing.T) string {
	t.Helper()
	bookPath := filepath.Join(t.TempDir(), "book")
	if code := silence(t, func(e *env) int {
		return cmdInit(e, []string{"--region", "JP", "--name", "Reports", bookPath})
	}); code != 0 {
		t.Fatalf("init: %d", code)
	}
	writeJournal(t, filepath.Join(bookPath, "journals/2026-04/j001.md"), `---
schema_version: 1
date: 2026-04-16
payee: Amazon
status: posted
lines:
  - account: 費用:消耗品費
    debit: 5000
  - account: 資産:普通預金
    credit: 5000
---
Supplies.
`)
	writeJournal(t, filepath.Join(bookPath, "journals/2026-05/j002.md"), `---
schema_version: 1
date: 2026-05-10
payee: Client
status: posted
lines:
  - account: 資産:普通預金
    debit: 30000
  - account: 収益:売上高
    credit: 30000
---
Sale.
`)
	// Working entry — excluded from reports by default.
	writeJournal(t, filepath.Join(bookPath, "journals/2026-06/j003.md"), `---
schema_version: 1
date: 2026-06-01
payee: Draft
status: draft
lines:
  - account: 費用:消耗品費
    debit: 99999
  - account: 資産:普通預金
    credit: 99999
---
Draft, not posted.
`)
	return bookPath
}

func TestReportPL_JSONExcludesWorking(t *testing.T) {
	bookPath := reportTestBook(t)
	out := captureStdout(t, func(e *env) int { return cmdReport(e, []string{"pl", "--json", bookPath}) })
	var pl accounting.PLStatement
	if err := unmarshalReport(out, &pl); err != nil {
		t.Fatalf("unmarshal PL json: %v\noutput:\n%s", err, out)
	}
	if pl.TotalIncome != 30000 {
		t.Errorf("TotalIncome = %d; want 30000", pl.TotalIncome)
	}
	if pl.TotalExpense != 5000 {
		t.Errorf("TotalExpense = %d; want 5000 (draft j003 must be excluded)", pl.TotalExpense)
	}
	if pl.Net != 25000 {
		t.Errorf("Net = %d; want 25000", pl.Net)
	}
}

func TestReportBS_JSONBalances(t *testing.T) {
	bookPath := reportTestBook(t)
	out := captureStdout(t, func(e *env) int { return cmdReport(e, []string{"bs", "--as-of", "2026-12-31", "--json", bookPath}) })
	var bs accounting.BSStatement
	if err := unmarshalReport(out, &bs); err != nil {
		t.Fatalf("unmarshal BS json: %v\noutput:\n%s", err, out)
	}
	// Bank: -5000 +30000 = 25000; earnings = income 30000 - expense 5000.
	if bs.TotalAssets != 25000 {
		t.Errorf("TotalAssets = %d; want 25000", bs.TotalAssets)
	}
	if bs.CurrentEarnings != 25000 {
		t.Errorf("CurrentEarnings = %d; want 25000", bs.CurrentEarnings)
	}
	if !bs.Balanced {
		t.Errorf("balance sheet should balance: %+v", bs)
	}
}

// Without --json the output is still JSON — the flag is a compatibility
// no-op; there is no text-table rendering.
func TestReportTB_JSONOutput(t *testing.T) {
	bookPath := reportTestBook(t)
	var code int
	out := captureStdout(t, func(e *env) int {
		code = cmdReport(e, []string{"tb", "--json", "--as-of", "2026-12-31", bookPath})
		return code
	})
	if code != 0 {
		t.Errorf("report tb exit = %d; want 0 (balanced)", code)
	}
	var st struct {
		AsOf     string `json:"asOf"`
		Balanced bool   `json:"balanced"`
		Rows     []struct {
			Account string `json:"account"`
		} `json:"rows"`
	}
	if err := jsonv2.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("default output is not JSON: %v\n%s", err, out)
	}
	if st.AsOf != "2026-12-31" || !st.Balanced {
		t.Errorf("asOf=%q balanced=%v; want 2026-12-31/true", st.AsOf, st.Balanced)
	}
	found := false
	for _, r := range st.Rows {
		if r.Account == "資産:普通預金" {
			found = true
		}
	}
	if !found {
		t.Errorf("missing account row in output:\n%s", out)
	}
}

func TestReportLedger_JSONRunningBalance(t *testing.T) {
	bookPath := reportTestBook(t)
	out := captureStdout(t, func(e *env) int {
		return cmdReport(e, []string{"ledger", "--account", "資産:普通預金", "--json", bookPath})
	})
	var led accounting.Ledger
	if err := unmarshalReport(out, &led); err != nil {
		t.Fatalf("unmarshal ledger json: %v\noutput:\n%s", err, out)
	}
	// j001 credit 5000 then j002 debit 30000 → balance 25000; draft j003 excluded.
	if len(led.Entries) != 2 {
		t.Fatalf("entries = %d; want 2 (draft excluded)", len(led.Entries))
	}
	if led.ClosingBalance != 25000 {
		t.Errorf("balance = %d; want 25000", led.ClosingBalance)
	}
	if !strings.HasPrefix(led.Entries[0].FilePath, "journals/") {
		t.Errorf("entry path should be book-relative, got %q", led.Entries[0].FilePath)
	}
}

func TestReportLedger_RequiresAccount(t *testing.T) {
	bookPath := reportTestBook(t)
	if code := silence(t, func(e *env) int { return cmdReport(e, []string{"ledger", "--json", bookPath}) }); code != 2 {
		t.Errorf("missing --account exit = %d; want 2", code)
	}
}

func TestReport_UnknownStatement(t *testing.T) {
	if code := silence(t, func(e *env) int { return cmdReport(e, []string{"xyz"}) }); code != 2 {
		t.Errorf("unknown statement exit = %d; want 2", code)
	}
}

func TestReport_BadDate(t *testing.T) {
	bookPath := reportTestBook(t)
	if code := silence(t, func(e *env) int { return cmdReport(e, []string{"bs", "--json", "--as-of", "not-a-date", bookPath}) }); code != 2 {
		t.Errorf("bad date exit = %d; want 2", code)
	}
}

// Report amounts are minor units, so every report says which currency and
// scale they are in: a $98.00 entry reports as 9800 at currencyScale 2.
func TestReportJSONStatesCurrencyAndScale(t *testing.T) {
	bookPath := filepath.Join(t.TempDir(), "book")
	if code := silence(t, func(e *env) int {
		return cmdInit(e, []string{"--region", "US", "--name", "Units", bookPath})
	}); code != 0 {
		t.Fatalf("init: %d", code)
	}
	for _, args := range [][]string{
		{"report", "tb", "--json", bookPath},
		{"report", "pl", "--json", bookPath},
		{"report", "bs", "--json", bookPath},
		{"report", "sum", "--by", "account", "--json", bookPath},
	} {
		out, stderr, code := captureCLI(t, args)
		if code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, stderr)
		}
		var got struct {
			Currency      string `json:"currency"`
			CurrencyScale *int   `json:"currencyScale"`
		}
		if err := jsonv2.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if got.Currency != "USD" || got.CurrencyScale == nil || *got.CurrencyScale != 2 {
			t.Errorf("%v: currency=%q scale=%v; want USD at 2", args, got.Currency, got.CurrencyScale)
		}
	}
}

// Entries dated after the book's year wait for `iris yearend`, as validate
// says. Until then every report still gives the year's figures and names them.
func TestReport_LeavesOutEntriesAfterTheYear(t *testing.T) {
	bookPath := yearendTestBook(t)
	args := map[string][]string{
		"pl": nil, "bs": nil, "tb": nil, "cf": nil, "trend": nil, "sum": {"--by", "account"}, "ledger": {"--account", "資産:普通預金"},
	}
	run := func(statement string) map[string]any {
		t.Helper()
		var code int
		out := captureStdout(t, func(e *env) int {
			code = cmdReport(e, append(append([]string{statement, "--json"}, args[statement]...), bookPath))
			return code
		})
		var got map[string]any
		if err := jsonv2.Unmarshal([]byte(out), &got); err != nil || code != 0 {
			t.Fatalf("report %s: exit %d, %v\n%s", statement, code, err, out)
		}
		return got
	}
	before := map[string]map[string]any{}
	for statement := range args {
		before[statement] = run(statement)
	}
	rel := "journals/2026-01/early.md"
	writeJournal(t, filepath.Join(bookPath, rel), strings.ReplaceAll(lateExpense2025, "2025-12-20", "2026-01-05"))
	for statement := range args {
		got := run(statement)
		diagnostics, _ := got["diagnostics"].([]any)
		if len(diagnostics) == 0 {
			t.Errorf("report %s says nothing of %s", statement, rel)
			continue
		}
		last, _ := diagnostics[len(diagnostics)-1].(map[string]any)
		if message, _ := last["message"].(string); last["code"] != accounting.DiagEntriesAfterYear || !strings.Contains(message, rel) {
			t.Errorf("report %s: diagnostic %v", statement, last)
		}
		if got["diagnostics"] = diagnostics[:len(diagnostics)-1]; len(diagnostics) == 1 {
			delete(got, "diagnostics")
		}
		if !reflect.DeepEqual(got, before[statement]) {
			t.Errorf("report %s: the year's figures changed\n%v\n%v", statement, before[statement], got)
		}
	}
	if out, _ := captureBoth(t, func(e *env) int { return cmdReport(e, []string{"pl", bookPath}) }); !strings.Contains(out, rel) {
		t.Errorf("the text report doesn't name %s:\n%s", rel, out)
	}
	// An entry from before the year is still a mistake in this book.
	writeJournal(t, filepath.Join(bookPath, "journals/2024-12/old.md"), strings.ReplaceAll(lateExpense2025, "2025-12-20", "2024-12-20"))
	if code := silence(t, func(e *env) int { return cmdReport(e, []string{"pl", bookPath}) }); code != 1 {
		t.Errorf("an entry before the year: exit %d; want 1", code)
	}
}

// A range that ends before it starts is a mistake in the command, not an
// empty period.
func TestReport_RefusesAReversedRange(t *testing.T) {
	bookPath := reportTestBook(t)
	for _, statement := range [][]string{{"pl"}, {"sum", "--by", "account"}, {"trend"}, {"cf"}} {
		out, code := captureBoth(t, func(e *env) int {
			return cmdReport(e, append(statement, "--from", "2026-06-01", "--to", "2026-05-01", bookPath))
		})
		if code != 2 || !strings.Contains(out, "--from 2026-06-01 is after --to 2026-05-01") {
			t.Errorf("report %s: exit %d\n%s", statement[0], code, out)
		}
	}
}
