package reconciliation

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
)

func reconciliationBook(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		book.FileBook:                 "schema_version: 1\nbook_id: local\nname: Reconciliation\nregion: JP\nlanguage: en\ncurrency: JPY\nfiscal_year: 2026\nfiscal_start_month: 1\noverlays: []\n",
		book.FileChart:                "schema_version: 1\naccounts:\n- {path: Assets:Cash, type: asset}\n- {path: Equity:Owner, type: equity}\n",
		"journals/2026-01/opening.md": "---\nschema_version: 1\ndate: 2026-01-01\nstatus: posted\nlines:\n- {account: Assets:Cash, debit: 100}\n- {account: Equity:Owner, credit: 100}\n---\nOpening.\n",
		"raw/statement.csv":           "date,closing\n2026-01-31,100\n",
	}
	files[book.FileBalanceAssertions] = fmt.Sprintf("schema_version: 1\nassertions:\n- id: bank-close\n  date: 2026-01-31\n  account: Assets:Cash\n  measure: amount\n  unit: JPY\n  expected: 100\n  evidence: {path: raw/statement.csv, sha: %s, locator: 'row 2 closing'}\n", book.ContentSha("raw/statement.csv", []byte(files["raw/statement.csv"])))
	for path, body := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, path), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestReadBookBindsActualEvidenceWithoutWritesOrPolicy(t *testing.T) {
	root := reconciliationBook(t)
	t.Setenv("IRIS_NOW", "2020-01-01")
	first, err := ReadBook(root)
	if err != nil || !first.OK || len(first.Results) != 1 || len(first.Revision) != 64 || first.Source != "local-files" || first.Results[0].Actual != "100" {
		t.Fatal(first, err)
	}
	if _, err := os.Stat(filepath.Join(root, ".iris")); !os.IsNotExist(err) {
		t.Fatal("read-only check created machine state", err)
	}
	path := filepath.Join(root, "raw/statement.csv")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("date,closing\n2026-01-31,101\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	changed, err := ReadBook(root)
	if err != nil || changed.OK || changed.Results[0].EvidenceStatus != "changed" || changed.Results[0].Difference != "0" || changed.Revision == first.Revision {
		t.Fatal("same-size/mtime evidence replacement was trusted", changed, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	missing, err := ReadBook(root)
	if err != nil || missing.OK || missing.Results[0].EvidenceStatus != "missing" {
		t.Fatal("missing evidence became a verified balance", missing, err)
	}
}

func TestReadBookWithoutAssertionsFileChecksNothing(t *testing.T) {
	root := reconciliationBook(t)
	if err := os.Remove(filepath.Join(root, book.FileBalanceAssertions)); err != nil {
		t.Fatal(err)
	}
	report, err := ReadBook(root)
	if err != nil || !report.OK || len(report.Results) != 0 || len(report.Revision) != 64 {
		t.Fatal(report, err)
	}
	if err := os.WriteFile(filepath.Join(root, book.FileBalanceAssertions), []byte("schema_version: 1\nassertions: []\n"), 0600); err != nil {
		t.Fatal(err)
	}
	empty, err := ReadBook(root)
	if err != nil || !empty.OK || empty.Revision == report.Revision {
		t.Fatal("an added assertions file must change the revision", empty, err)
	}
}

func TestReadBookRefusesEscapingEvidenceSymlink(t *testing.T) {
	root := reconciliationBook(t)
	outside := filepath.Join(t.TempDir(), "statement.csv")
	if err := os.WriteFile(outside, []byte("date,closing\n2026-01-31,100\n"), 0600); err != nil {
		t.Fatal(err)
	}
	evidence := filepath.Join(root, "raw/statement.csv")
	if err := os.Remove(evidence); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, evidence); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadBook(root); err == nil {
		t.Fatal("reconciliation followed evidence outside the selected Book")
	}
}

func TestCompleteBalanceAssertionExample(t *testing.T) {
	result, err := ReadBook("testdata/basic")
	if err != nil || !result.OK || result.Results[0].Actual != "990" || result.Results[0].Evidence.Locator != "line 2 closing_balance" {
		t.Fatal("documented example and physical source disagree", result, err)
	}
	root := t.TempDir()
	err = filepath.WalkDir("testdata/basic", func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, _ := filepath.Rel("testdata/basic", path)
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(path, "supplies.md") {
			body = []byte(strings.ReplaceAll(string(body), ": 10}", ": 20}"))
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, rel)), 0700); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(root, rel), body, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	wrong, err := ReadBook(root)
	if err != nil || wrong.OK || wrong.Results[0].Actual != "980" || wrong.Results[0].Expected != "990" || wrong.Results[0].Difference != "-10" {
		t.Fatal("balanced ten-yen source error was not detected", wrong, err)
	}
}

func TestDocumentedBalanceAssertionExample(t *testing.T) {
	want, err := os.ReadFile("testdata/basic/config/balance-assertions.yaml")
	if err != nil {
		t.Fatal(err)
	}
	wantEvidence, err := os.ReadFile("testdata/basic/raw/statement.csv")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../../manual/en/book-format-reference.md", "../../manual/ja/book-format-reference.md"} {
		raw, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			t.Skip("canonical manual is outside a standalone iris source release")
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range []struct{ id, language, source string }{
			{"balance-assertions-basic", "yaml", string(want)},
			{"balance-assertions-evidence", "csv", string(wantEvidence)},
		} {
			_, example, ok := strings.Cut(string(raw), "<!-- executable-example: "+spec.id+" -->")
			if !ok {
				t.Fatal("manual removed the executable source", path, spec.id)
			}
			_, example, ok = strings.Cut(example, "```"+spec.language+"\n")
			if !ok {
				t.Fatal("manual source fence is missing", path, spec.id)
			}
			example, _, ok = strings.Cut(example, "\n```")
			if !ok || strings.TrimSpace(example) != strings.TrimSpace(spec.source) {
				t.Fatal("manual source diverges from the numerical fixture", path, spec.id)
			}
		}
	}
}

func TestReadBookDoesNotSkipSymlinkedJournalTree(t *testing.T) {
	root := reconciliationBook(t)
	original := filepath.Join(root, "journals")
	relocated := filepath.Join(root, "actual-journals")
	if err := os.Rename(original, relocated); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(relocated, original); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadBook(root); err == nil {
		t.Fatal("journal tree silently became an empty ledger")
	}
}
