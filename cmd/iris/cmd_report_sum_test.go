package main

import (
	jsonv2 "encoding/json/v2"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// writeFixtureSumBook builds a book with tax-classified journals across
// two months plus one draft, to exercise `iris report sum`
// end-to-end (dotted tax keys, posted-only inclusion, FY windowing).
func writeFixtureSumBook(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	bookPath := filepath.Join(tmp, "book")
	mustMkdir(t, filepath.Join(bookPath, "config"))
	mustMkdir(t, filepath.Join(bookPath, "journals", "2026", "04"))

	mustWrite(t, filepath.Join(bookPath, "config", "book.yaml"), `schema_version: 1
book_id: lb_01arz3ndektsv4rrffq69g5fav
name: SumTest
region: JP
language: ja
currency: JPY
scale: 0
fiscal_start_month: 1
fiscal_year: 2026
created_at: 2026-04-01T00:00:00Z
`)
	mustWrite(t, filepath.Join(bookPath, "journals", "2026", "04", "2026-04-10-sale-01.md"), `---
schema_version: 1
date: 2026-04-10
payee: client-a
status: posted
lines:
  - account: "資産:売掛金"
    debit: 110000
  - account: "収益:売上"
    credit: 110000
    tax:
      category: taxable_sale
      rate: "10"
---
`)
	mustWrite(t, filepath.Join(bookPath, "journals", "2026", "04", "2026-04-20-groceries-01.md"), `---
schema_version: 1
date: 2026-04-20
payee: supermarket
status: posted
lines:
  - account: "費用:仕入"
    debit: 10800
    tax:
      category: taxable_purchase
      rate: "8r"
      invoice: true
  - account: "資産:普通預金"
    credit: 10800
---
`)
	mustWrite(t, filepath.Join(bookPath, "journals", "2026", "04", "2026-04-25-draft-01.md"), `---
schema_version: 1
date: 2026-04-25
payee: draft-payee
status: draft
lines:
  - account: "収益:売上"
    credit: 999999
    tax:
      category: taxable_sale
      rate: "10"
  - account: "資産:売掛金"
    debit: 999999
---
`)
	return bookPath
}

func TestReportSum_DottedTaxKeysJSON(t *testing.T) {
	bookPath := writeFixtureSumBook(t)

	var rc int
	out := captureStdout(t, func(e *env) int {
		rc = cmdReportSum(e, []string{"--by", "tax.category,tax.rate", "--json", bookPath})
		return rc
	})
	if rc != 0 {
		t.Fatalf("cmdReportSum rc = %d\n%s", rc, out)
	}

	var st struct {
		GroupBy []string `json:"groupBy"`
		Rows    []struct {
			Keys   []string `json:"keys"`
			Debit  string   `json:"debit"`
			Credit string   `json:"credit"`
			Lines  int      `json:"lines"`
		} `json:"rows"`
		TotalLines int `json:"totalLines"`
	}
	if err := jsonv2.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, out)
	}
	if len(st.Rows) != 3 {
		t.Fatalf("rows = %d, want 3 (untagged + sale/10 + purchase/8r): %s", len(st.Rows), out)
	}
	// The draft must not contribute: 2 posted journals × 2 lines.
	if st.TotalLines != 4 {
		t.Fatalf("totalLines = %d, want 4 (draft leaked?)", st.TotalLines)
	}
	found := map[string]int64{}
	for _, r := range st.Rows {
		// A JPY book: decimals are whole yen.
		debit, err1 := strconv.ParseInt(r.Debit, 10, 64)
		credit, err2 := strconv.ParseInt(r.Credit, 10, 64)
		if err1 != nil || err2 != nil {
			t.Fatalf("amounts are not whole-yen decimals: %+v", r)
		}
		found[strings.Join(r.Keys, "|")] = debit + credit
	}
	if found["taxable_sale|10"] != 110000 {
		t.Fatalf("sale bucket = %v", found)
	}
	if found["taxable_purchase|8r"] != 10800 {
		t.Fatalf("purchase bucket = %v", found)
	}
	if found["|"] != 110000+10800 {
		t.Fatalf("untagged bucket = %v", found)
	}
}

func TestReportSum_RequiresBy(t *testing.T) {
	bookPath := writeFixtureSumBook(t)
	if rc := cmdReportSum(discard(), []string{"--json", bookPath}); rc != 2 {
		t.Fatalf("rc = %d, want 2 when --by missing", rc)
	}
}

func TestReportSum_YearFlagGetsHint(t *testing.T) {
	bookPath := writeFixtureSumBook(t)
	_, stderr, code := captureCLI(t, []string{"report", "sum", "--json", "--by", "account", "--year", "2026", bookPath})
	if code != 2 || !strings.Contains(stderr, "--year is not needed") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
}
