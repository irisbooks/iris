package main

import (
	jsonv2 "encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func sharedViewBook(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "book")
	if err := os.CopyFS(path, os.DirFS("../../accounting/ledger/testdata/shared")); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReportSelectedViewComparison(t *testing.T) {
	path := sharedViewBook(t)
	before, err := os.ReadFile(filepath.Join(path, "journals/2026-12/sale.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		view   string
		profit int64
	}{{"management", -290000}, {"tax", -171000}} {
		var code int
		out := captureStdout(t, func(e *env) int {
			code = cmdReport(e, []string{"pl", "--json", "--view", tc.view, "--mode", "comparison", "--from", "2026-01-01", "--to", "2026-12-31", path})
			return code
		})
		if code != 0 {
			t.Fatalf("%s: exit %d: %s", tc.view, code, out)
		}
		var response struct {
			Net       string `json:"net"`
			Selection struct {
				Views                []string                `json:"views"`
				Mode                 string                  `json:"mode"`
				InputHorizon         string                  `json:"inputHorizon"`
				ViewConflicts        string                  `json:"viewConflicts"`
				DraftSourcesIncluded bool                    `json:"draftSourcesIncluded"`
				InventoryMethods     []reportInventoryMethod `json:"inventoryMethods"`
			} `json:"selection"`
		}
		if err := jsonv2.Unmarshal([]byte(out), &response); err != nil {
			t.Fatal(err)
		}
		if response.Net != fmt.Sprint(tc.profit) || !reflect.DeepEqual(response.Selection.Views, []string{tc.view}) || response.Selection.ViewConflicts != "error" || response.Selection.Mode != "comparison" || response.Selection.InputHorizon != "2026-12-31" || response.Selection.DraftSourcesIncluded {
			t.Fatal(out)
		}
		method := "fifo"
		if tc.view == "tax" {
			method = "moving-average"
		}
		if !reflect.DeepEqual(response.Selection.InventoryMethods, []reportInventoryMethod{{Account: "Assets:Investments", Unit: "FUND-A", Method: method}}) {
			t.Fatal(out)
		}
	}
	after, _ := os.ReadFile(filepath.Join(path, "journals/2026-12/sale.md"))
	if string(before) != string(after) {
		t.Fatal("comparison rewrote source sale")
	}
	for _, args := range [][]string{{"pl", "--view", "tax", path}, {"pl", "--mode", "unknown", path}, {"pl", "--view", "missing", "--mode", "comparison", path}} {
		if code := silence(t, func(e *env) int { return cmdReport(e, withJSON(args)) }); code == 0 {
			t.Fatal("invalid/unapproved selection succeeded", args)
		}
	}
}

func TestReportComparisonMetadataPreservesLargeInteger(t *testing.T) {
	var code int
	out := captureStdout(t, func(e *env) int {
		rc := reportCtx{}
		code = rc.emit(e, struct {
			Amount int64 `json:"amount"`
		}{9007199254740993})
		return code
	})
	if code != 0 || !strings.Contains(out, "9007199254740993") {
		t.Fatal(out)
	}
}

func draftReportTestBook(t *testing.T) string {
	t.Helper()
	path := reportTestBook(t)
	mustWrite(t, filepath.Join(path, "config/chart-of-accounts.yaml"), `accounts:
  - {path: "資産:普通預金", type: asset}
  - {path: "費用:消耗品費", type: expense}
  - {path: "収益:売上高", type: income}
`)
	return path
}

func TestReportsIncludeDraftsWithoutMode(t *testing.T) {
	path := draftReportTestBook(t)
	before := receiptSourceSnapshot(t, path)
	for _, report := range []struct {
		args             []string
		field            string
		approved, drafts string
	}{
		{[]string{"tb", "--as-of", "2026-12-31"}, "totalDebit", "35000", "134999"},
		{[]string{"pl", "--from", "2026-01-01", "--to", "2026-12-31"}, "net", "25000", "-74999"},
		{[]string{"bs", "--as-of", "2026-12-31"}, "totalAssets", "25000", "-74999"},
		// 残高式: the drafts leave 普通預金 74,999 on the credit side (closingBalanceSide).
		{[]string{"ledger", "--account", "資産:普通預金", "--as-of", "2026-12-31"}, "closingBalance", "25000", "74999"},
		{[]string{"sum", "--by", "account", "--from", "2026-01-01", "--to", "2026-12-31"}, "totalDebit", "35000", "134999"},
	} {
		t.Run(report.args[0], func(t *testing.T) {
			for _, tc := range []struct {
				flags  []string
				mode   string
				drafts bool
			}{
				{nil, "approved", false},
				{[]string{"--include-drafts=false"}, "approved", false},
				{[]string{"--mode", "comparison"}, "comparison", false},
				{[]string{"--include-drafts"}, "comparison", true},
				{[]string{"--mode", "comparison", "--include-drafts"}, "comparison", true},
			} {
				args := append(append(append([]string{}, report.args...), tc.flags...), path)
				var code int
				out := captureStdout(t, func(e *env) int {
					code = cmdReport(e, withJSON(args))
					return code
				})
				var response map[string]any
				if err := jsonv2.Unmarshal([]byte(out), &response); err != nil || code != 0 {
					t.Fatalf("%v: exit %d, %v: %s", args, code, err, out)
				}
				want := report.approved
				if tc.drafts {
					want = report.drafts
				}
				selection := response["selection"].(map[string]any)
				if response[report.field] != want || selection["mode"] != tc.mode || selection["draftSourcesIncluded"] != tc.drafts {
					t.Fatalf("%v: %s", args, out)
				}
			}
		})
	}
	for _, mode := range []string{"approved", "unknown"} {
		if code := silence(t, func(e *env) int {
			return cmdReport(e, []string{"pl", "--json", "--mode", mode, "--include-drafts", path})
		}); code == 0 {
			t.Fatal("explicit incompatible mode accepted", mode)
		}
	}
	if !reflect.DeepEqual(before, receiptSourceSnapshot(t, path)) {
		t.Fatal("report changed Book files")
	}
}

func TestNamedViewDraftPreviewWithoutAcceptance(t *testing.T) {
	path := sharedViewBook(t)
	mustWrite(t, filepath.Join(path, "journals/2026-12/draft.md"), `---
schema_version: 1
date: 2026-12-31
status: draft
lines:
  - {account: Assets:Bank, debit: 100}
  - {account: Income:Gain, credit: 100}
---
`)
	before := receiptSourceSnapshot(t, path)
	out, code := captureBoth(t, func(e *env) int {
		return cmdReport(e, []string{"pl", "--json", "--view", "management", "--include-drafts", "--from", "2026-01-01", "--to", "2026-12-31", path})
	})
	if code != 0 || !strings.Contains(out, `"net": "-289900"`) || !strings.Contains(out, `"mode": "comparison"`) || !strings.Contains(out, `"draftSourcesIncluded": true`) || strings.Contains(out, `"generation"`) {
		t.Fatal(code, out)
	}
	if code := silence(t, func(e *env) int { return cmdReport(e, []string{"pl", "--json", "--view", "management", path}) }); code == 0 {
		t.Fatal("an approved report of a book with views did not refuse")
	}
	if !reflect.DeepEqual(before, receiptSourceSnapshot(t, path)) {
		t.Fatal("preview changed Book files")
	}
}

// --from gives the trial balance its period form and starts the ledger
// listing there, carrying earlier postings in.
func TestReportFromGivesPeriodForms(t *testing.T) {
	path := draftReportTestBook(t)
	run := func(args ...string) map[string]any {
		t.Helper()
		var code int
		out := captureStdout(t, func(e *env) int { code = cmdReport(e, withJSON(append(args, path))); return code })
		var response map[string]any
		if err := jsonv2.Unmarshal([]byte(out), &response); err != nil || code != 0 {
			t.Fatalf("%v: exit %d, %v: %s", args, code, err, out)
		}
		return response
	}
	tb := run("tb", "--from", "2026-05-01", "--as-of", "2026-12-31")
	rows := tb["rows"].([]any)
	first := rows[0].(map[string]any)
	if tb["from"] != "2026-05-01" || first["account"] != "資産:普通預金" || first["opening"] != "-5000" || first["debits"] != "30000" || first["closing"] != "25000" || tb["balanced"] != true {
		t.Fatalf("period trial balance: %v", tb)
	}
	ledger := run("ledger", "--account", "資産:普通預金", "--from", "2026-05-01", "--as-of", "2026-12-31")
	if ledger["from"] != "2026-05-01" || ledger["openingBalance"] != "5000" || ledger["openingBalanceSide"] != "credit" || len(ledger["entries"].([]any)) != 1 || ledger["closingBalance"] != "25000" {
		t.Fatalf("ledger from: %v", ledger)
	}
	// A parent path rolls up its sub-accounts.
	parent := run("ledger", "--account", "資産", "--as-of", "2026-12-31")
	if len(parent["entries"].([]any)) != 2 || parent["entries"].([]any)[0].(map[string]any)["account"] != "資産:普通預金" {
		t.Fatalf("parent ledger: %v", parent)
	}
}

func TestReportTrendByMonth(t *testing.T) {
	path := draftReportTestBook(t)
	var code int
	out := captureStdout(t, func(e *env) int {
		code = cmdReport(e, []string{"trend", "--json", "--from", "2026-04-01", "--to", "2026-05-31", path})
		return code
	})
	var response map[string]any
	if err := jsonv2.Unmarshal([]byte(out), &response); err != nil || code != 0 {
		t.Fatalf("exit %d, %v: %s", code, err, out)
	}
	net := response["netIncome"].(map[string]any)
	if fmt.Sprint(response["months"]) != "[2026-04 2026-05]" || fmt.Sprint(net["values"]) != "[-5000 30000]" || net["total"] != "25000" || response["balanced"] != true {
		t.Fatalf("trend: %s", out)
	}
}
