package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

func cliAssertionBook(t *testing.T, root string) {
	t.Helper()
	files := map[string]string{
		book.FileBook:                 "schema_version: 1\nbook_id: local\nname: Reconciliation\nregion: JP\nlanguage: en\ncurrency: JPY\nfiscal_year: 2026\nfiscal_start_month: 1\noverlays: []\n",
		book.FileChart:                "schema_version: 1\naccounts:\n- {path: Assets:Cash, type: asset}\n- {path: Equity:Owner, type: equity}\n",
		"journals/2026-01/opening.md": "---\nschema_version: 1\ndate: 2026-01-01\nstatus: posted\nlines:\n- {account: Assets:Cash, debit: 100}\n- {account: Equity:Owner, credit: 100}\n---\nOpening.\n",
		"raw/statement.csv":           "date,closing\n2026-01-31,110\n",
	}
	files[book.FileBalanceAssertions] = fmt.Sprintf("schema_version: 1\nassertions:\n- id: bank-close\n  date: 2026-01-31\n  account: Assets:Cash\n  measure: amount\n  unit: JPY\n  expected: 110\n  evidence: {path: raw/statement.csv, sha: %s, locator: 'row 2 closing'}\n", book.ContentSha("raw/statement.csv", []byte(files["raw/statement.csv"])))
	for path, body := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, path), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestYearendDoesNotReusePriorYearBalanceAssertions(t *testing.T) {
	isolateCredentials(t)
	root := yearendTestBook(t)
	path := filepath.Join(root, book.FileBalanceAssertions)
	if err := os.WriteFile(path, []byte("schema_version: 1\nassertions: []\n"), 0600); err != nil {
		t.Fatal(err)
	}
	next := filepath.Join(t.TempDir(), "acme-2026")
	if code := silence(t, func(e *env) int { return cmdYearend(e, []string{"--local", "--to", next, root}) }); code != 0 {
		t.Fatal("yearend failed", code)
	}
	if _, err := os.Stat(filepath.Join(next, book.FileBalanceAssertions)); !os.IsNotExist(err) {
		t.Fatal("successor reused prior-year observed balances", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("prior-year evidence declaration was removed", err)
	}
}

// Each account used gets at most one hint: the section hint when the
// statements can't place it, else, in a lenient book, the unlisted hint. A
// strict book's unlisted accounts are errors on the journals instead, and an
// account with no recognized prefix is never hinted at.
func TestAccountHints(t *testing.T) {
	plain := []book.Account{{Path: "資産:現金", Type: book.AccountAsset}}
	used := []string{"資産:現金", "資産:暗号資産:BTC", "雑:不明"}
	got := accountHints(plain, used, false)
	if len(got) != 1 || got[0].MsgCode != bookmsg.AccountUnlisted || got[0].Args["account"] != "資産:暗号資産:BTC" || got[0].Severity != "hint" {
		t.Fatalf("lenient, no sections: %+v", got)
	}
	if got := accountHints(plain, used, true); len(got) != 0 {
		t.Fatalf("strict: %+v", got)
	}
	sectioned := []book.Account{{Path: "資産:現金", Type: book.AccountAsset, Section: book.SectionCurrent}, {Path: "資産:暗号資産", Type: book.AccountAsset, Section: book.SectionCurrent}}
	if got := accountHints(sectioned, used, false); len(got) != 1 || got[0].MsgCode != bookmsg.AccountUnlisted {
		t.Fatalf("lenient, placed by a listed parent's section: %+v", got)
	}
	if got := accountHints(sectioned[:1], used, false); len(got) != 1 || got[0].MsgCode != bookmsg.AccountNoSectionUnlisted {
		t.Fatalf("lenient, unplaced: %+v", got)
	}
}
