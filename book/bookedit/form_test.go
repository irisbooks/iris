package bookedit

import (
	"reflect"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
)

const formSource = `---
schema_version: 1
date: 2026-05-01 # booked on delivery
status: draft
payee: Coffee # as the receipt spells it
tags: [travel]
attachments:
  - {path: raw/receipt.pdf, type: receipt}
calculation_source: {overlay: 'book:old'}
lines:
  # the purchase
  - {account: 'Expenses:Meals', debit: 500, memo: Lunch, tax: {category: taxable_purchase}} # keep me
  - account: Assets:Fund
    credit: 300
    quantity: 3
    unit: FUND
    lot: L1
  - {account: 'Assets:Cash', credit: 200}
---

Evidence **and comments** remain.
`

var formUnits = book.Config{Units: []book.UnitDef{{Symbol: "FUND", Scale: 0}}}.UnitTable()

func formDocument(t *testing.T, source string) *booktext.Document {
	t.Helper()
	doc, err := booktext.ParseDocument("journals/2026-05/x.md", []byte(source))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func unchangedForm() JournalForm {
	return JournalForm{
		Date: "2026-05-01", Payee: "Coffee", Tags: []string{"travel"}, Body: "Evidence **and comments** remain.",
		Lines: []JournalFormLine{
			{Source: 0, Account: "Expenses:Meals", Side: book.SideDebit, Amount: 500, Memo: "Lunch"},
			{Source: 1, Account: "Assets:Fund", Side: book.SideCredit, Amount: 300},
			{Source: 2, Account: "Assets:Cash", Side: book.SideCredit, Amount: 200},
		},
	}
}

func applied(t *testing.T, doc *booktext.Document, form JournalForm, scale int) string {
	t.Helper()
	updated, err := ApplyJournalForm(doc, form, scale)
	if err != nil {
		t.Fatal(err)
	}
	raw := updated.Bytes()
	return string(raw)
}

func TestFormWithNoChangesLeavesTheSourceAlone(t *testing.T) {
	doc := formDocument(t, formSource)
	want := doc.Bytes()
	if got := applied(t, doc, unchangedForm(), 0); got != string(want) {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestFormLeavesAnUnusuallySpacedBodyAlone(t *testing.T) {
	source := strings.Replace(formSource, "\nEvidence **and comments** remain.\n", "\n\n    Evidence **and comments** remain.\n\n\n", 1)
	doc := formDocument(t, source)
	want := doc.Bytes()
	if got := applied(t, doc, unchangedForm(), 0); got != string(want) {
		t.Fatalf("got\n%q\nwant\n%q", got, want)
	}
}

func TestFormChangesOnlyWhatItNames(t *testing.T) {
	form := unchangedForm()
	form.Date, form.Payee = "2026-05-02", "Tea"
	form.Lines[0].Amount, form.Lines[0].Account, form.Lines[0].Memo = 700, "Expenses:Travel", ""
	got := applied(t, formDocument(t, formSource), form, 0)
	for _, want := range []string{
		"date: 2026-05-02 # booked on delivery", "payee: Tea # as the receipt spells it", "tags: [travel]",
		"{path: raw/receipt.pdf, type: receipt}", "calculation_source: {overlay: 'book:old'}", "# the purchase",
		"{account: 'Expenses:Travel', debit: 700, tax: {category: taxable_purchase}} # keep me",
		"quantity: 3", "unit: FUND", "lot: L1", "Evidence **and comments** remain.",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("lost %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "Lunch") {
		t.Fatalf("kept a removed memo:\n%s", got)
	}
}

func TestFormLeavesAReorderedLineItsOwnFields(t *testing.T) {
	form := unchangedForm()
	form.Lines[0], form.Lines[1] = form.Lines[1], form.Lines[0]
	got := applied(t, formDocument(t, formSource), form, 0)
	fund, meals := strings.Index(got, "Assets:Fund"), strings.Index(got, "Expenses:Meals")
	if fund < 0 || fund > meals || !strings.Contains(got, "tax: {category: taxable_purchase}") || !strings.Contains(got, "quantity: 3") {
		t.Fatal(got)
	}
}

func TestFormAddsAndRemovesLines(t *testing.T) {
	form := unchangedForm()
	form.Lines = []JournalFormLine{form.Lines[0], {Source: -1, Account: "Assets:Bank", Side: book.SideCredit, Amount: 500, Memo: "Paid"}}
	got := applied(t, formDocument(t, formSource), form, 0)
	if strings.Contains(got, "Assets:Fund") || strings.Contains(got, "Assets:Cash") {
		t.Fatalf("kept a removed line:\n%s", got)
	}
	j, err := book.ParseJournalBytes("journals/2026-05/x.md", []byte(got), 0, formUnits)
	if err != nil {
		t.Fatal(err)
	}
	if len(j.Lines) != 2 || j.Lines[1].Credit != 500 || j.Lines[1].Memo != "Paid" {
		t.Fatalf("%+v", j.Lines)
	}
}

func TestFormSwitchesASideInPlace(t *testing.T) {
	form := unchangedForm()
	form.Lines[0].Side = book.SideCredit
	got := applied(t, formDocument(t, formSource), form, 0)
	if !strings.Contains(got, "{account: 'Expenses:Meals', credit: 500, memo: Lunch, tax: {category: taxable_purchase}}") {
		t.Fatal(got)
	}
}

func TestFormLeavesABlankAmountForCompletion(t *testing.T) {
	form := unchangedForm()
	form.Lines[2].Amount = 0
	got := applied(t, formDocument(t, formSource), form, 0)
	if !strings.Contains(got, "credit: null") {
		t.Fatal(got)
	}
	j, err := book.ParseJournalBytes("journals/2026-05/x.md", []byte(got), 0, formUnits)
	if err != nil {
		t.Fatal(err)
	}
	if j.Lines[2].Side != book.SideCredit || j.Lines[2].Credit != 0 {
		t.Fatalf("%+v", j.Lines[2])
	}
}

// A row added in the form and left empty isn't a line yet. A line the form shows
// as empty can still hold what it doesn't show, and that line stays.
func TestBlankLinesDropOnlyWhenTheyHoldNothing(t *testing.T) {
	form := unchangedForm()
	form.Lines = append(form.Lines, JournalFormLine{Source: -1, Side: book.SideDebit})
	form.Lines[1].Account, form.Lines[1].Amount = "", 0
	source := applied(t, formDocument(t, formSource), form, 0) + "\n"
	source = strings.Replace(source, "lines:\n", "lines:\n  - {account: '', credit: null} # fill in later\n", 1)
	got, dropped, err := WithoutBlankLines("journals/2026-05/x.md", []byte(source))
	if err != nil || !reflect.DeepEqual(dropped, []int{4}) {
		t.Fatal(dropped, err)
	}
	j, err := book.ParseJournalBytes("journals/2026-05/x.md", got, 0, formUnits)
	if err != nil {
		t.Fatal(err)
	}
	if len(j.Lines) != 4 || j.Lines[0].Account != "" || j.Lines[2].Unit != "FUND" || j.Lines[3].Account != "Assets:Cash" {
		t.Fatalf("%s", got)
	}
	if !strings.Contains(string(got), "# keep me") {
		t.Fatalf("lost a comment:\n%s", got)
	}
	unchanged, dropped, err := WithoutBlankLines("journals/2026-05/x.md", []byte(formSource))
	if err != nil || dropped != nil || string(unchanged) != formSource {
		t.Fatalf("reformatted source with no blank line:\n%s", unchanged)
	}
}

func TestFormWritesAmountsAtTheBooksScale(t *testing.T) {
	source := "---\nschema_version: 1\ndate: 2026-05-01\nstatus: draft\nlines:\n  - {account: Expenses:Meals, debit: 1.00}\n---\n"
	got := applied(t, formDocument(t, source), JournalForm{Date: "2026-05-01", Lines: []JournalFormLine{{Source: 0, Account: "Expenses:Meals", Side: book.SideDebit, Amount: 1234}}}, 2)
	if !strings.Contains(got, "debit: 12.34") {
		t.Fatal(got)
	}
}

func TestFormQuotesTextThatLooksLikeSomethingElse(t *testing.T) {
	form := unchangedForm()
	form.Payee, form.Lines[0].Memo = "12: true # no", "null"
	j, err := book.ParseJournalBytes("journals/2026-05/x.md", []byte(applied(t, formDocument(t, formSource), form, 0)), 0, formUnits)
	if err != nil {
		t.Fatal(err)
	}
	if j.Payee != "12: true # no" || j.Lines[0].Memo != "null" {
		t.Fatalf("%q %q", j.Payee, j.Lines[0].Memo)
	}
}

func TestFormEditsTheBodyOnlyWhenItChanges(t *testing.T) {
	form := unchangedForm()
	form.Body = "  Evidence **and comments** remain.\n\n"
	if got := applied(t, formDocument(t, formSource), form, 0); !strings.HasSuffix(got, "---\n\nEvidence **and comments** remain.\n") {
		t.Fatal(got)
	}
	form.Body = "Rewritten."
	if got := applied(t, formDocument(t, formSource), form, 0); !strings.HasSuffix(got, "---\n\nRewritten.\n") {
		t.Fatal(got)
	}
	form.Body = ""
	if got := applied(t, formDocument(t, formSource), form, 0); !strings.HasSuffix(got, "---\n") {
		t.Fatal(got)
	}
}

func TestFormSetsReplacesAndRemovesDeclaredFields(t *testing.T) {
	form := unchangedForm()
	form.Lines[0].Fields = map[string]any{"tax.amount": 50, "tax.category": nil}
	got := applied(t, formDocument(t, formSource), form, 0)
	if !strings.Contains(got, "tax: {amount: 50}") {
		t.Fatal(got)
	}
	form.Lines[0].Fields = map[string]any{"tax.amount": 60}
	if got := applied(t, formDocument(t, got), form, 0); !strings.Contains(got, "amount: 60") {
		t.Fatal(got)
	}
}

func TestFormEditsAPostedEntryAndKeepsItPosted(t *testing.T) {
	posted := strings.Replace(formSource, "status: draft", "status: posted", 1)
	if got := applied(t, formDocument(t, posted), unchangedForm(), 0); !strings.Contains(got, "status: posted") {
		t.Fatal(got)
	}
}

func TestFormRefusesWhatItMustNotChange(t *testing.T) {
	unknown := strings.Replace(formSource, "status: draft", "status: pending", 1)
	if _, err := ApplyJournalForm(formDocument(t, unknown), unchangedForm(), 0); err == nil {
		t.Fatal("edited an entry with no known status")
	}
	views := strings.Replace(formSource, "lines:\n", "views:\n  - {view: tax}\nlines:\n", 1)
	if _, err := ApplyJournalForm(formDocument(t, views), unchangedForm(), 0); err == nil {
		t.Fatal("a form can't keep accounting views")
	}
	for name, breakIt := range map[string]func(*JournalForm){
		"bad date":         func(f *JournalForm) { f.Date = "tomorrow" },
		"no side":          func(f *JournalForm) { f.Lines[0].Side = "" },
		"unknown source":   func(f *JournalForm) { f.Lines[0].Source = 9 },
		"core field":       func(f *JournalForm) { f.Lines[0].Fields = map[string]any{"quantity": 1} },
		"lifecycle field":  func(f *JournalForm) { f.Lines[0].Fields = map[string]any{"status": "posted"} },
		"nested lifecycle": func(f *JournalForm) { f.Lines[0].Fields = map[string]any{"line.status": "posted"} },
		"empty path":       func(f *JournalForm) { f.Lines[0].Fields = map[string]any{"tax..amount": 1} },
	} {
		form := unchangedForm()
		breakIt(&form)
		if _, err := ApplyJournalForm(formDocument(t, formSource), form, 0); err == nil {
			t.Fatal(name, "was accepted")
		}
	}
}

func TestCorrectionSwapsSidesAndStartsAsADraft(t *testing.T) {
	posted := strings.Replace(formSource, "status: draft", "status: posted", 1)
	correction, err := CorrectionDraft(formDocument(t, posted), "Corrects journals/2026-05/x.md.")
	if err != nil {
		t.Fatal(err)
	}
	raw := correction.Bytes()
	got := string(raw)
	for _, want := range []string{
		"status: draft", "{account: 'Expenses:Meals', credit: 500, memo: Lunch, tax: {category: taxable_purchase}}",
		"debit: 300", "{account: 'Assets:Cash', debit: 200}", "{path: raw/receipt.pdf, type: receipt}", "Corrects journals/2026-05/x.md.",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "calculation_source") || strings.Contains(got, "Evidence") {
		t.Fatalf("kept what belongs to the original:\n%s", got)
	}
	views := strings.Replace(posted, "lines:\n", "views:\n  - {view: tax}\nlines:\n", 1)
	if _, err := CorrectionDraft(formDocument(t, views), "x"); err == nil {
		t.Fatal("derived a correction from accounting views")
	}
}
