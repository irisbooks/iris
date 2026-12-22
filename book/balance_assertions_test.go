package book

import (
	"strings"
	"testing"

	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/book/booktext"
)

func TestBalanceAssertionSourceContract(t *testing.T) {
	raw := "schema_version: 1\nassertions:\n- id: bank-close\n  date: 2026-10-24\n  account: Assets:Cash\n  measure: amount\n  unit: JPY\n  expected: 0\n  evidence:\n    path: raw/statement.csv\n    sha: sha256:" + strings.Repeat("a", 64) + "\n    locator: row 31\n"
	parsed, err := ParseBalanceAssertionsBytes([]byte(raw))
	if err != nil || len(parsed.Assertions) != 1 || parsed.Assertions[0].Expected != "0" || !IsSyncable(FileBalanceAssertions) {
		t.Fatal(parsed, err)
	}
	for _, bad := range []string{
		"schema_version: 1\n",
		"schema_version: 1\nassertions: null\n",
		strings.Replace(raw, "schema_version: 1", "schema_version: 2", 1),
		strings.Replace(raw, "expected: 0", "expectd: 0", 1),
		strings.Replace(raw, "expected: 0", "expected: null", 1),
		strings.Replace(raw, "expected: 0", "expected: 1e3", 1),
		strings.Replace(raw, "measure: amount", "measure: shares", 1),
		strings.Replace(raw, "unit: JPY", "unit: JPY\n  scope: closed", 1),
		strings.Replace(raw, "raw/statement.csv", "raw/../statement.csv", 1),
		strings.Replace(raw, "raw/statement.csv", "raw/.hidden.csv", 1),
		strings.Replace(raw, "sha256:", "sha512:", 1),
		strings.Replace(raw, "locator: row 31", "locator: ''", 1),
		raw + "---\nnull\n",
		raw + "views: {view: tax}\n",
	} {
		if _, err := ParseBalanceAssertionsBytes([]byte(bad)); err == nil {
			t.Fatal("invalid source accepted", bad)
		}
	}
	parsed.Assertions = append(parsed.Assertions, parsed.Assertions[0])
	if err := ValidateBalanceAssertions(parsed); err == nil {
		t.Fatal("duplicate observation identity accepted")
	}
	parsed.Assertions = make([]BalanceAssertion, MaxBalanceAssertions+1)
	if err := ValidateBalanceAssertions(parsed); err == nil {
		t.Fatal("unbounded observation count accepted")
	}
	if _, err := ParseBalanceAssertionsBytes([]byte(strings.Repeat(" ", booktext.MaxConfigBytes+1))); err == nil {
		t.Fatal("unbounded source bytes accepted")
	}
	message := bookmsg.Format(bookmsg.BalanceAssertionMismatch, map[string]any{"id": "bank", "account": "Assets:Cash", "date": "2026-10-24", "scope": "posted", "unit": "JPY", "actual": "100", "expected": "110", "difference": "-10"}, "en")
	if !strings.Contains(message, "actual 100, expected 110, difference -10") {
		t.Fatal("numeric result was not rendered", message)
	}
}
