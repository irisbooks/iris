package accounting

import (
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

func newJournal(lines ...book.JournalLine) book.Journal {
	return book.Journal{
		SchemaVersion: 1,
		Date:          book.NewDate(2026, 4, 16),
		Status:        book.StatusPosted,
		Lines:         lines,
	}
}

func TestValidateJournal_Balanced(t *testing.T) {
	j := newJournal(
		book.JournalLine{Account: "Expenses:Office:Supplies", Debit: 5000},
		book.JournalLine{Account: "Assets:Bank:Primary", Credit: 5000},
	)
	errs := ValidateJournal(j, nil)
	if len(errs) != 0 {
		t.Fatalf("expected no errors; got %v", errs)
	}
}

func TestValidateJournal_Imbalanced(t *testing.T) {
	j := newJournal(
		book.JournalLine{Account: "Expenses:Office:Supplies", Debit: 5000},
		book.JournalLine{Account: "Assets:Bank:Primary", Credit: 4000},
	)
	errs := ValidateJournal(j, nil)
	if len(errs) == 0 {
		t.Fatal("expected imbalance error")
	}
}

func TestValidateJournal_BothDebitAndCredit(t *testing.T) {
	j := newJournal(
		book.JournalLine{Account: "Expenses:Office:Supplies", Debit: 5000, Credit: 5000},
		book.JournalLine{Account: "Assets:Bank:Primary", Credit: 0, Debit: 5000},
	)
	errs := ValidateJournal(j, nil)
	found := false
	for _, e := range errs {
		if e.Field == "lines[0]" && e.Message == "cannot have both debit and credit on one line" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected error about both-sides; got %v", errs)
	}
}

func TestValidateJournal_MissingStatus(t *testing.T) {
	j := newJournal(
		book.JournalLine{Account: "Expenses:Office:Supplies", Debit: 5000},
		book.JournalLine{Account: "Assets:Bank:Primary", Credit: 5000},
	)
	j.Status = ""
	errs := ValidateJournal(j, nil)
	found := false
	for _, e := range errs {
		if e.Field == "status" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected status error; got %v", errs)
	}
}

func TestValidateJournal_UnknownAccount(t *testing.T) {
	chart, err := NewChart(book.ChartOfAccounts{
		SchemaVersion: 1,
		Accounts: []book.Account{
			{Path: "Assets:Bank:Primary", Type: book.AccountAsset},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	j := newJournal(
		book.JournalLine{Account: "Expenses:Nonexistent", Debit: 5000},
		book.JournalLine{Account: "Assets:Bank:Primary", Credit: 5000},
	)
	errs := ValidateJournal(j, chart)
	found := false
	for _, e := range errs {
		if e.Field == "lines[0].account" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected unknown-account error; got %v", errs)
	}
}

func TestValidateJournal_TooFewLines(t *testing.T) {
	j := newJournal(book.JournalLine{Account: "Assets:Bank:Primary", Debit: 5000})
	errs := ValidateJournal(j, nil)
	found := false
	for _, e := range errs {
		if e.Field == "lines" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected lines error; got %v", errs)
	}
}

// A journal names an account by its path. A chart written when accounts
// could carry aliases still parses and validates (the key is ignored), and a
// line naming the account by an old alias or by its code is not in the chart.
func TestAccountsResolveByPathOnly(t *testing.T) {
	chartFile, err := book.ParseChartBytes([]byte("schema_version: 1\naccounts:\n  - path: Assets:Bank\n    code: \"1020\"\n    type: asset\n    aliases: [bank]\n  - path: Equity:Capital\n    type: equity\n"))
	if err != nil {
		t.Fatal(err)
	}
	if errs := ValidateChart(chartFile); len(errs) != 0 {
		t.Fatalf("chart with a leftover aliases key: %v", errs)
	}
	chart, err := NewChart(chartFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"bank", "1020", "assets:bank"} {
		j := newJournal(
			book.JournalLine{Account: name, Debit: 100},
			book.JournalLine{Account: "Equity:Capital", Credit: 100},
		)
		notInChart := false
		for _, e := range ValidateJournal(j, chart) {
			notInChart = notInChart || e.MsgCode == bookmsg.AccountNotInChart
		}
		if !notInChart {
			t.Errorf("%q resolved to a listed account", name)
		}
	}
}

func TestValidatePath(t *testing.T) {
	valid := []string{
		"Assets:Bank:Primary", // English
		"Expenses:Office:Supplies",
		"資産:銀行", // Japanese (language-agnostic)
		"費用:事業費:備品",
		"foo:bar:baz", // any root allowed — chart membership is the real check
	}
	for _, p := range valid {
		if err := ValidatePath(p); err != nil {
			t.Errorf("ValidatePath(%q) = %v; want nil", p, err)
		}
	}
	invalid := []string{
		"",                      // empty
		"Assets",                // single segment
		"Assets::Empty:Segment", // empty segment between colons
		":LeadingColon",         // empty leading
	}
	for _, p := range invalid {
		if err := ValidatePath(p); err == nil {
			t.Errorf("ValidatePath(%q) = nil; want error", p)
		}
	}
}

// A chart account's closed date flags lines dated after it, not on it,
// and the chart file carries it (with a description) as plain YAML.
func TestClosedAccountLines(t *testing.T) {
	chartFile, err := book.ParseChartBytes([]byte(`schema_version: 1
accounts:
  - path: Assets:Bank:Old
    type: asset
    description: The account we closed when we moved banks.
    closed: 2026-04-15
  - path: Assets:Bank:Primary
    type: asset
  - path: Expenses:Fees
    type: expense
`))
	if err != nil {
		t.Fatal(err)
	}
	old := chartFile.Accounts[0]
	if old.Description != "The account we closed when we moved banks." || old.Closed.Format("2006-01-02") != "2026-04-15" {
		t.Fatalf("parsed account = %+v", old)
	}
	chart, err := NewChart(chartFile)
	if err != nil {
		t.Fatal(err)
	}
	j := newJournal( // dated 2026-04-16
		book.JournalLine{Account: "Expenses:Fees", Debit: 100},
		book.JournalLine{Account: "Assets:Bank:Old", Credit: 100},
	)
	got := ClosedAccountLines(j, chart)
	if len(got) != 1 || got[0].Field != "lines[1].account" || got[0].MsgCode != bookmsg.AccountClosed {
		t.Fatalf("ClosedAccountLines = %+v, want one issue on lines[1].account", got)
	}
	if want := "account Assets:Bank:Old was closed on 2026-04-15, before this entry's date 2026-04-16"; got[0].Message[:len(want)] != want {
		t.Errorf("message = %q", got[0].Message)
	}
	j.Date = book.NewDate(2026, 4, 15)
	if got := ClosedAccountLines(j, chart); len(got) != 0 {
		t.Errorf("a line on the closed date itself: %+v, want none", got)
	}
	if errs := ValidateJournal(newJournal(
		book.JournalLine{Account: "Expenses:Fees", Debit: 100},
		book.JournalLine{Account: "Assets:Bank:Old", Credit: 100},
	), chart); len(errs) != 0 {
		t.Errorf("ValidateJournal reports a closed account as an error: %+v", errs)
	}
}

func TestUnlistedAccounts(t *testing.T) {
	chart, err := NewChart(book.ChartOfAccounts{Accounts: []book.Account{{Path: "Assets:Bank", Type: book.AccountAsset}}})
	if err != nil {
		t.Fatal(err)
	}
	j := book.Journal{Lines: []book.JournalLine{
		{Account: "Assets:Bank", Credit: 30},
		{Account: "費用:会議費:珈琲", Debit: 10},
		{Account: "Misc:Thing", Debit: 10},
		{Account: "費用:会議費:珈琲", Debit: 10},
	}}
	warnings, refusals := UnlistedAccounts(j, chart)
	if len(warnings) != 1 || warnings[0].Field != "lines[1].account" || warnings[0].MsgCode != bookmsg.UnknownAccountLenient {
		t.Errorf("warnings = %+v, want one lenient warning at the account's first line", warnings)
	}
	if len(refusals) != 1 || refusals[0].Field != "lines[2].account" || refusals[0].MsgCode != bookmsg.UnknownAccountNoPrefix {
		t.Errorf("refusals = %+v, want one no-prefix refusal", refusals)
	}
	if w, r := UnlistedAccounts(j, nil); len(w) != 2 || len(r) != 1 {
		t.Errorf("a nil chart lists nothing: warnings %d refusals %d", len(w), len(r))
	}
}
