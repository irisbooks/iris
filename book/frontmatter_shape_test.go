package book

import (
	"errors"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book/bookmsg"
)

// TestParse_AttachmentAsString_ReportsShape locks in the user-reported
// case: a journal whose `attachments:` list contains string entries
// instead of objects. Before the shape walker, the user saw yaml.v3's
// "cannot unmarshal !!str into book.Attachment". After, they should
// see a FrontmatterError with a field-named, example-bearing issue.
func TestParse_AttachmentAsString_ReportsShape(t *testing.T) {
	content := `---
schema_version: 1
date: 2026-05-04
status: draft
attachments:
  - raw/2026/05/example-com-invoice-01.pdf
lines:
  - account: Expenses:Office
    debit: 1000
  - account: Assets:Cash
    credit: 1000
---
`
	_, err := ParseJournalBytes("journals/2026/05/example-com-invoice-01.md",
		[]byte(content), 0, Units{})
	if err == nil {
		t.Fatal("expected FrontmatterError, got nil")
	}

	var fe *FrontmatterError
	if !errors.As(err, &fe) {
		t.Fatalf("expected *FrontmatterError, got %T: %v", err, err)
	}
	if len(fe.Issues) != 1 {
		t.Fatalf("expected 1 issue, got %d: %+v", len(fe.Issues), fe.Issues)
	}
	got := fe.Issues[0]
	if got.Field != "attachments[0]" {
		t.Errorf("Field = %q; want %q", got.Field, "attachments[0]")
	}
	if got.Got.For("en") != "a string" {
		t.Errorf("Got(en) = %q; want %q", got.Got.For("en"), "a string")
	}
	en := got.Localize("en")
	if !strings.Contains(en, "`attachments[0]`") {
		t.Errorf("EN render missing field name: %q", en)
	}
	if !strings.Contains(en, "Example:") {
		t.Errorf("EN render missing example block: %q", en)
	}
	if !strings.Contains(en, "path: raw/") {
		t.Errorf("EN render missing example body: %q", en)
	}
	ja := got.Localize("ja")
	if !strings.Contains(ja, "オブジェクト") {
		t.Errorf("JA render missing localized 'object': %q", ja)
	}
	if !strings.Contains(ja, "正しい例") {
		t.Errorf("JA render missing localized 'Example:': %q", ja)
	}
}

// TestFrontmatterShapeIssue_ToIssue_LocalizesDescriptors guards the
// regression where the book.Issue built from a shape issue froze the
// expected/got descriptors to EN — so Localize("ja") produced a JA template
// with English "a string" fragments inside it. The descriptors are now
// late-bound (stored as bilingual localText in Args), so they render JA too,
// while the got-sample (the user's own value) stays verbatim.
func TestFrontmatterShapeIssue_ToIssue_LocalizesDescriptors(t *testing.T) {
	si := FrontmatterShapeIssue{
		Field:     "attachments[0]",
		Line:      6,
		Expected:  descAttachObject,
		Got:       gotString,
		GotSample: ` ("raw/x.pdf")`,
		Example:   "attachments:\n  - path: raw/x.pdf",
	}
	iss := si.ToIssue("journals/x.md")
	if iss.MsgCode != bookmsg.FrontmatterFieldShape {
		t.Fatalf("Code = %q; want %q", iss.MsgCode, bookmsg.FrontmatterFieldShape)
	}
	// EN Message is pre-rendered at construction and must equal Localize(en).
	if iss.Message != iss.Localize("en") {
		t.Errorf("pre-rendered Message %q != Localize(en) %q", iss.Message, iss.Localize("en"))
	}
	ja := iss.Localize("ja")
	if !strings.Contains(ja, gotString.ja) { // the descriptor localizes ...
		t.Errorf("JA render missing localized 'got' descriptor %q: %q", gotString.ja, ja)
	}
	if !strings.Contains(ja, `"raw/x.pdf"`) { // ... the sample stays verbatim.
		t.Errorf("JA render dropped the got-sample: %q", ja)
	}
	if strings.Contains(ja, "a string") { // ... and no EN descriptor leaks.
		t.Errorf("JA render still contains EN descriptor 'a string': %q", ja)
	}
}

// TestParse_LinesMissing_ReportsShape confirms a missing `lines:` key
// is caught upfront as a single tidy issue rather than letting the
// typed unmarshal produce an empty slice that accounting.ValidateJournal
// would later flag with a less specific message.
func TestParse_LinesMissing_ReportsShape(t *testing.T) {
	content := `---
schema_version: 1
date: 2026-05-04
status: draft
---
`
	_, err := ParseJournalBytes("journals/x.md", []byte(content), 0, Units{})
	if err == nil {
		t.Fatal("expected FrontmatterError, got nil")
	}
	var fe *FrontmatterError
	if !errors.As(err, &fe) {
		t.Fatalf("expected *FrontmatterError, got %T: %v", err, err)
	}
	found := false
	for _, iss := range fe.Issues {
		if iss.Field == "lines" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("no `lines` issue in: %+v", fe.Issues)
	}
}
