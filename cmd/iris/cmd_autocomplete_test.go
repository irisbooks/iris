package main

import (
	jsonv2 "encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
)

const autocompleteSale = "journals/2026-03/2026-03-01-sale.md"
const autocompleteBuy = "journals/2026-01/2026-01-01-buy.md"

func autocompleteBook(t *testing.T, root string) {
	t.Helper()
	for _, dir := range []string{"config", "journals/2026-01", "journals/2026-03"} {
		mustMkdir(t, filepath.Join(root, dir))
	}
	mustWrite(t, filepath.Join(root, book.FileBook), `schema_version: 1
book_id: lb_01arz3ndektsv4rrffq69g5fav
name: Autocomplete
region: US
overlays: [journal-balance@2026.10.1, inventory-disposal@2026.10.1]
language: en
currency: JPY
scale: 0
fiscal_year: 2026
fiscal_start_month: 1
units: [{symbol: FUND, scale: 0}]
inventory:
  params: {gain_account: Income:Gain}
`)
	seedTestOverlay(t, root, "journal-balance@2026.10.1", "inventory-disposal@2026.10.1")
	mustWrite(t, filepath.Join(root, book.FileChart), `schema_version: 1
accounts:
  - {path: Assets:Fund, type: asset}
  - {path: Assets:Cash, type: asset}
  - {path: Income:Gain, type: income}
`)
	mustWrite(t, filepath.Join(root, autocompleteBuy), `---
schema_version: 1
date: 2026-01-01
status: posted
lines:
  - {account: Assets:Fund, debit: 100000, quantity: 10, unit: FUND}
  - {account: Assets:Cash, credit: 100000}
---
`)
	mustWrite(t, filepath.Join(root, autocompleteSale), `---
schema_version: 1
date: 2026-03-01
status: draft
# Keep this evidence comment.
lines:
  - {account: Assets:Cash, debit: 120000, custom: {receipt: original}}
  - account: Assets:Fund
    credit: null # calculate cost
    quantity: 5
    unit: FUND
    memo: Sold five units
---

Evidence **must remain**.
`)
}

func autocompleteRead(t *testing.T, root, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func autocompleteRun(t *testing.T, root string, args ...string) (autocompletePreview, int) {
	t.Helper()
	code := -1
	raw := captureStdout(t, func(e *env) int { code = cmdAutocompleteAt(e, withJSON(args), root); return code })
	var got autocompletePreview
	if code == 0 {
		if err := jsonv2.Unmarshal([]byte(raw), &got); err != nil {
			t.Fatal(err, raw)
		}
	}
	return got, code
}

func TestAutocompletePreviewApplyAndIdempotence(t *testing.T) {
	isolateCredentials(t)
	root := filepath.Join(t.TempDir(), "book")
	autocompleteBook(t, root)
	before := autocompleteRead(t, root, autocompleteSale)
	preview, code := autocompleteRun(t, root, autocompleteSale)
	if code != 0 || !preview.Changed || preview.Applied || preview.Completion != "inventory.complete" || len(preview.Revision) != 64 {
		t.Fatalf("preview: %+v code=%d", preview, code)
	}
	if autocompleteRead(t, root, autocompleteSale) != before {
		t.Fatal("preview wrote source")
	}
	for _, want := range []string{"credit: 50000", "credit: 70000", "Income:Gain", "# calculate cost", "# Keep this evidence comment.", "custom: {receipt: original}", "Evidence **must remain**."} {
		if !strings.Contains(preview.Proposal, want) {
			t.Errorf("proposal lost %q: %s", want, preview.Proposal)
		}
	}
	if strings.Contains(preview.Proposal, "lot:") || strings.Contains(preview.Proposal, "method:") {
		t.Fatal("completion added inventory metadata to source")
	}
	if preview.Allocations[0]["method"] != "fifo" {
		t.Fatal(preview.Allocations)
	}
	applied, code := autocompleteRun(t, root, "--apply", "--revision", preview.Revision, autocompleteSale)
	if code != 0 || !applied.Applied || autocompleteRead(t, root, autocompleteSale) != preview.Proposal {
		t.Fatalf("apply: %+v %d", applied, code)
	}
	if !strings.Contains(applied.Proposal, "status: draft") {
		t.Fatal("completion posted journal")
	}
	again, code := autocompleteRun(t, root, "--apply", autocompleteSale)
	if code != 0 || again.Changed || again.Proposal != applied.Proposal {
		t.Fatalf("not idempotent: %+v %d", again, code)
	}
}

// Posting permissions and seals govern posted entries, so completion applies to
// one as it does to a draft and leaves its status alone.
func TestAutocompleteGenericBalanceOnDraftAndPosted(t *testing.T) {
	isolateCredentials(t)
	root := t.TempDir()
	autocompleteBook(t, root)
	source := `---
schema_version: 1
date: 2026-03-01
status: draft
lines:
  - {account: Assets:Cash, debit: 300}
  - {account: Income:Gain, credit: null}
---
`
	mustWrite(t, filepath.Join(root, autocompleteSale), source)
	preview, code := autocompleteRun(t, root, autocompleteSale)
	if code != 0 || preview.Completion != "journal.balance" || !strings.Contains(preview.Proposal, "credit: 300") {
		t.Fatalf("generic balance: %+v %d", preview, code)
	}
	mustWrite(t, filepath.Join(root, autocompleteSale), strings.Replace(source, "status: draft", "status: posted", 1))
	posted, code := autocompleteRun(t, root, autocompleteSale)
	if code != 0 || !posted.Changed || !strings.Contains(posted.Proposal, "credit: 300") {
		t.Fatalf("posted preview: %+v %d", posted, code)
	}
	applied, code := autocompleteRun(t, root, "--apply", "--revision", posted.Revision, autocompleteSale)
	if code != 0 || !applied.Applied || autocompleteRead(t, root, autocompleteSale) != posted.Proposal || !strings.Contains(posted.Proposal, "status: posted") {
		t.Fatalf("posted apply: %+v %d\n%s", applied, code, autocompleteRead(t, root, autocompleteSale))
	}
}
