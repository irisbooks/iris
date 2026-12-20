package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// captureBoth runs fn with both stdout and stderr captured. The two
// streams are interleaved into one string so the caller can scan for
// any expected substring regardless of which stream the producer chose.
func captureBoth(t *testing.T, fn func() int) (string, int) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout = w
	os.Stderr = w
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	code := fn()
	w.Close()
	os.Stdout = oldOut
	os.Stderr = oldErr
	return <-done, code
}

// TestValidate_UnknownAccountFlagged is the regression for "Needs
// Attention shows orphaned accounts but `iris validate` doesn't." A
// chart missing the journal's account paths must produce a non-zero
// exit and an "is not in the chart" message.
func TestValidate_UnknownAccountFlagged(t *testing.T) {
	tmp := t.TempDir()
	bookPath := filepath.Join(tmp, "book")

	if code := silence(t, func() int { return cmdInit([]string{"--region", "JP", bookPath}) }); code != 0 {
		t.Fatalf("init: %d", code)
	}

	// Replace the starter chart with one that DOES NOT contain
	// 費用:消耗品費 nor 資産:普通預金 — only one unrelated account.
	chartPath := filepath.Join(bookPath, "config", "chart-of-accounts.yaml")
	if err := os.WriteFile(chartPath, []byte(`schema_version: 1
accounts:
  - path: 資本:元入金
    type: equity
`), 0o644); err != nil {
		t.Fatal(err)
	}

	writeJournal(t, filepath.Join(bookPath, "journals/2026-04/j001.md"), `---
schema_version: 1
date: 2026-04-16
payee: Amazon
status: draft
lines:
  - account: 費用:消耗品費
    debit: 5000
  - account: 資産:普通預金
    credit: 5000
---
USB-C cable.
`)

	out, code := captureBoth(t, func() int { return cmdValidate([]string{bookPath}) })
	if code == 0 {
		t.Fatalf("expected non-zero exit; output:\n%s", out)
	}
	if !strings.Contains(out, "費用:消耗品費") {
		t.Errorf("expected '費用:消耗品費' in output (the orphaned account); got:\n%s", out)
	}
	if !strings.Contains(out, "勘定科目表") && !strings.Contains(out, "not in the chart") {
		t.Errorf("expected 'not in chart' / '勘定科目表' message; got:\n%s", out)
	}
}

// The imbalance message states amounts the way the journal file writes them
// (32.40), not in minor units (3240), in both the text and JSON reports.
func TestValidate_ImbalanceInBookCurrency(t *testing.T) {
	bookPath := filepath.Join(t.TempDir(), "book")
	if code := silence(t, func() int {
		return cmdInit([]string{"--region", "US", "--fiscal-year", "2026", bookPath})
	}); code != 0 {
		t.Fatalf("init: %d", code)
	}
	writeJournal(t, filepath.Join(bookPath, "journals/2026-04/2026-04-18-coffee-01.md"), `---
schema_version: 1
date: 2026-04-18
payee: Coffee
status: draft
lines:
  - account: Expenses:OfficeSupplies
    debit: 32.40
  - account: Assets:Cash
    credit: 23.40
---
Team coffee.
`)
	const want = "debits=32.40, credits=23.40 (diff=9.00)"
	for _, args := range [][]string{{bookPath}, {"--json", bookPath}} {
		out, code := captureBoth(t, func() int { return cmdValidate(args) })
		if code == 0 || !strings.Contains(out, want) {
			t.Errorf("validate %v: exit %d, want %q in:\n%s", args, code, want, out)
		}
	}
}
