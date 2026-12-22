package book

import (
	"fmt"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book/booktext"
)

// windowsSaved is content as Notepad and other Windows editors save it: a
// UTF-8 byte order mark first, and CRLF line endings.
func windowsSaved(s string) []byte {
	return []byte("\xef\xbb\xbf" + strings.ReplaceAll(s, "\n", "\r\n"))
}

// TestBookFilesSavedOnWindowsRead reads every kind of book file with a byte
// order mark and CRLF line endings, and gets what the same file without
// them gives.
func TestBookFilesSavedOnWindowsRead(t *testing.T) {
	journal := "---\nschema_version: 1\ndate: 2026-01-13\nstatus: posted\nlines:\n  - account: Expenses:Rent\n    debit: 100\n  - account: Assets:Bank\n    credit: 100\n---\nRent for January.\n"
	asset := "---\nschema_version: 1\nname: Laptop\nacquisition_date: 2026-03-15\nacquisition_cost: 2400\nsalvage_value: 0\nuseful_life_months: 36\nmethod: straight_line\nasset_account: Assets:Equipment\ndepreciation_expense_account: Expenses:Depreciation\naccumulated_depreciation_account: Assets:AccumulatedDepreciation\n---\n"
	config := "schema_version: 1\nbook_id: lb_bom00000000000000000000000\nname: BOM\nregion: US\nlanguage: en\ncurrency: USD\nscale: 2\nfiscal_start_month: 1\nfiscal_year: 2026\n"
	chart := "schema_version: 1\naccounts:\n  - {path: 'Assets:Bank', type: asset}\n  - {path: 'Expenses:Rent', type: expense}\n"
	rules := "schema_version: 1\n"
	assertions := "schema_version: 1\nassertions: []\n"

	check := func(name string, parse func([]byte) (any, error), plain string) {
		t.Helper()
		want, err := parse([]byte(plain))
		if err != nil {
			t.Fatalf("%s without a byte order mark: %v", name, err)
		}
		got, err := parse(windowsSaved(plain))
		if err != nil {
			t.Errorf("%s saved on Windows: %v", name, err)
			return
		}
		if gs, ws := strings.TrimSpace(sprint(got)), strings.TrimSpace(sprint(want)); gs != ws {
			t.Errorf("%s saved on Windows reads as\n%s\nwant\n%s", name, gs, ws)
		}
	}
	check("journal", func(b []byte) (any, error) { return ParseJournalBytes("journals/2026-01/rent.md", b, 2, Units{}) }, journal)
	check("journal template", func(b []byte) (any, error) {
		return ParseJournalTemplateBytes("journals/2026-01/rent.md", b, 2, Units{})
	}, journal)
	check("asset", func(b []byte) (any, error) { return ParseAssetBytes("assets/laptop.md", b, 2) }, asset)
	check("document", func(b []byte) (any, error) {
		d, err := booktext.ParseDocument("journals/2026-01/rent.md", b)
		if err != nil {
			return nil, err
		}
		again, err := d.Rewrite(func(*booktext.Revision) error { return nil })
		if err != nil {
			return nil, err
		}
		return again.Bytes(), nil
	}, journal)
	check("book.yaml", func(b []byte) (any, error) { return ParseConfigBytes(b) }, config)
	check("chart", func(b []byte) (any, error) { return ParseChartBytes(b) }, chart)
	check("rules", func(b []byte) (any, error) { return ParseRulesBytes(b) }, rules)
	check("balance assertions", func(b []byte) (any, error) { return ParseBalanceAssertionsBytes(b) }, assertions)
}

// TestTheByteOrderMarkStaysInTheHash keeps a file's hash the hash of its
// bytes: a file saved with a byte order mark is a different file to sync
// and to an evidence reference, though it reads the same.
func TestTheByteOrderMarkStaysInTheHash(t *testing.T) {
	plain := []byte("---\nschema_version: 1\n---\n")
	if HashBytes(append([]byte("\xef\xbb\xbf"), plain...)) == HashBytes(plain) {
		t.Fatal("the byte order mark was dropped from the hash")
	}
}

func sprint(v any) string {
	if b, ok := v.([]byte); ok {
		return string(b)
	}
	return fmt.Sprintf("%+v", v)
}
