package main

import (
	jsonv2 "encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/irisbooks/iris/book"
)

// A clean pass and a failing one both say what they read and how far each
// guarantee held, counted from the same findings the pass reports.
func TestValidateSaysWhatItChecked(t *testing.T) {
	root := filepath.Join(t.TempDir(), "business")
	cliAssertionBook(t, root)
	files := map[string]string{
		book.FileChart:                    "schema_version: 1\naccounts:\n- {path: Assets:Cash, type: asset}\n- {path: Equity:Owner, type: equity}\n- {path: Assets:Old, type: asset, closed: 2026-01-10}\n",
		"journals/2026-01/cited.md":       "---\nschema_version: 1\ndate: 2026-01-05\nstatus: posted\nattachments:\n- {path: raw/statement.csv, type: bank_statement}\n- {path: raw/gone.pdf, type: receipt}\nlines:\n- {account: Assets:Cash, debit: 3}\n- {account: Equity:Owner, credit: 3}\n---\n",
		"journals/2026-01/unknown.md":     "---\nschema_version: 1\ndate: 2026-01-06\nstatus: draft\nlines:\n- {account: Assets:Nowhere, debit: 5}\n- {account: Assets:Cash, credit: 5}\n---\n",
		"journals/2026-02/misfiled.md":    "---\nschema_version: 1\ndate: 2026-01-15\nstatus: draft\nlines:\n- {account: Assets:Cash, debit: 7}\n- {account: Equity:Owner, credit: 7}\n---\n",
		"journals/2026-01/off.md":         "---\nschema_version: 1\ndate: 2026-01-16\nstatus: draft\nlines:\n- {account: Assets:Cash, debit: 10}\n- {account: Equity:Owner, credit: 9}\n---\n",
		"journals/2026-01/old-account.md": "---\nschema_version: 1\ndate: 2026-01-20\nstatus: draft\nlines:\n- {account: Assets:Old, debit: 4}\n- {account: Equity:Owner, credit: 4}\n---\n",
	}
	for path, body := range files {
		mustMkdir(t, filepath.Dir(filepath.Join(root, path)))
		mustWrite(t, filepath.Join(root, path), body)
	}
	if _, err := os.Stat(filepath.Join(root, "raw/gone.pdf")); !os.IsNotExist(err) {
		t.Fatal("the missing document exists")
	}

	output := captureStdout(t, func(e *env) int { return cmdValidate(e, []string{"--json", root}) })
	var body validateBody
	if err := jsonv2.Unmarshal([]byte(output), &body); err != nil {
		t.Fatal(err, output)
	}
	checked := body.Checked
	if checked.Lines != 12 || checked.Citations != 2 || checked.Accounts != 3 || checked.ClosedAccounts != 1 {
		t.Fatalf("what was read: %+v", checked)
	}
	holds := map[string]validateHold{}
	for _, hold := range checked.Holds {
		holds[hold.ID] = hold
	}
	for id, want := range map[string]validateHold{
		"balanced":  {ID: "balanced", Of: 6, Unit: "entries", Failing: 1},
		"accounts":  {ID: "accounts", Of: 12, Unit: "lines", Failing: 1},
		"documents": {ID: "documents", Of: 2, Unit: "citations", Failing: 1},
		"months":    {ID: "months", Of: 6, Unit: "entries", Failing: 1},
		"closed":    {ID: "closed", Of: 12, Unit: "lines", Failing: 1},
		"chart":     {ID: "chart", Of: 3, Unit: "accounts", Failing: 0},
	} {
		if holds[id] != want {
			t.Errorf("%s: got %+v, want %+v", id, holds[id], want)
		}
	}
	if len(checked.Reproduced) != 1 {
		t.Fatalf("%+v", checked.Reproduced)
	}
	assertion := checked.Reproduced[0]
	if assertion.Kind != "assertion" || assertion.ID != "bank-close" || assertion.OK || assertion.Expected != "110" || assertion.Evidence != "raw/statement.csv" {
		t.Fatalf("the balance check: %+v", assertion)
	}
	if len(checked.Packages) != 0 {
		t.Fatalf("a book without packages listed some: %+v", checked.Packages)
	}
}

// A recorded schedule is named by its path in the book, as the findings about
// it are, and is not ok when one of them says it couldn't be worked out again.
func TestValidateSaysAScheduleWasNotReproduced(t *testing.T) {
	root := filepath.Join(t.TempDir(), "business")
	cliAssertionBook(t, root)
	const file = "assets/2026/pc.md"
	mustMkdir(t, filepath.Dir(filepath.Join(root, file)))
	mustWrite(t, filepath.Join(root, file), "---\nschema_version: 1\nname: Computer\nacquisition_date: 2026-01-05\nacquisition_cost: 100\nsalvage_value: 0\nuseful_life_months: 12\nmethod: declining_balance\nasset_account: Assets:Cash\ndepreciation_expense_account: Equity:Owner\naccumulated_depreciation_account: Assets:Cash\nschedule:\n- {period: 2026-12, amount: 100}\nschedule_source: {overlay: missing-package@2026.1.1, recipe: missing-package.schedule}\n---\n")

	output := captureStdout(t, func(e *env) int { return cmdValidate(e, []string{"--json", root}) })
	var body validateBody
	if err := jsonv2.Unmarshal([]byte(output), &body); err != nil {
		t.Fatal(err, output)
	}
	for _, replay := range body.Checked.Reproduced {
		if replay.Kind == "schedule" {
			if replay.File != file || replay.OK {
				t.Fatalf("a schedule with no package to replay it: %+v\n%s", replay, output)
			}
			return
		}
	}
	t.Fatalf("the schedule isn't listed: %s", output)
}
