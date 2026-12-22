package validate

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/book/booktext"
	"github.com/irisbooks/iris/clock"
)

// freezeNow fixes the clock for the test's lifetime so the warning timing
// (past/future date) is deterministic regardless of when the suite runs.
func freezeNow(t *testing.T, at time.Time) {
	t.Helper()
	t.Cleanup(clock.Freeze(at))
}

// canonicalNow is the assumed "today" for tests using the canonical
// journal date 2026-04-19. Pinned 16 days after so the date itself
// does not trigger past/future warnings.
var canonicalNow = time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC)

const canonicalJournal = `---
schema_version: 1
date: 2026-04-19
payee: Amazon
status: posted
attachments:
  - path: raw/receipts/amazon-2026-04-19.pdf
    type: receipt
lines:
  - account: "費用:会議費"
    debit: 1500
  - account: "資産:銀行"
    credit: 1500
---

Monthly office supplies.
`

func TestValidateJournal_Valid(t *testing.T) {
	freezeNow(t, canonicalNow)
	pp, err := ValidatePath("journals/2026-04/001.md", []byte(canonicalJournal), "", 0)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if pp.Kind != KindJournal {
		t.Fatalf("kind = %q, want journal", pp.Kind)
	}
	if pp.Journal == nil || len(pp.Journal.Lines) != 2 {
		t.Fatalf("parsed journal malformed: %+v", pp.Journal)
	}
	if len(pp.Warnings) != 0 {
		t.Fatalf("canonical journal should produce no warnings, got %+v", pp.Warnings)
	}
}

func TestValidateJournal_MissingFrontmatter(t *testing.T) {
	_, err := ValidatePath("journals/2026-04/nofm.md", []byte("just a body\n"), "", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %v", err)
	}
	if !strings.Contains(ve.Issues[0].Message, "missing") {
		t.Fatalf("unexpected message: %s", ve.Issues[0].Message)
	}
}

func TestValidateJournal_WrongExtension(t *testing.T) {
	// A non-.md journal is rejected at the write boundary: the sync walker
	// (IsSyncable) only enumerates journals/**/*.md, so accepting one here
	// would create a server-only ghost no synced working copy ever sees.
	_, err := ValidatePath("journals/2026-04/001.txt", []byte(canonicalJournal), "", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %v", err)
	}
	found := false
	for _, iss := range ve.Issues {
		if iss.Class == "JOURNAL_EXTENSION" && iss.Severity != SeverityWarning {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected JOURNAL_EXTENSION error, got %+v", ve.Issues)
	}
}

func TestValidateJournal_BadStatus(t *testing.T) {
	body := strings.Replace(canonicalJournal, "status: posted", "status: approved", 1)
	_, err := ValidatePath("journals/2026-04/bad.md", []byte(body), "", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %v", err)
	}
	found := false
	for _, iss := range ve.Issues {
		if strings.Contains(iss.Field, "status") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected status issue, got %+v", ve.Issues)
	}
}

func TestValidateJournal_BothDebitAndCredit(t *testing.T) {
	bad := `---
schema_version: 1
date: 2026-04-19
status: posted
lines:
  - account: "費用:会議費"
    debit: 1500
    credit: 1500
  - account: "資産:銀行"
    credit: 1500
---

bad line.
`
	_, err := ValidatePath("journals/2026-04/both.md", []byte(bad), "", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %v", err)
	}
	found := false
	for _, iss := range ve.Issues {
		if iss.MsgCode == bookmsg.LineBothSides {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected both-sides issue, got %+v", ve.Issues)
	}
}

// A negative amount beside a positive one still puts two amounts on one
// line; its side (and so its 相手勘定) would be undefined.
func TestValidateJournal_NegativeAndPositiveIsBothSides(t *testing.T) {
	bad := `---
schema_version: 1
date: 2026-04-19
status: posted
lines:
  - account: "費用:会議費"
    debit: -100
    credit: 50
  - account: "資産:銀行"
    debit: 150
---
`
	_, err := ValidatePath("journals/2026-04/mixed.md", []byte(bad), "", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %v", err)
	}
	for _, iss := range ve.Issues {
		if iss.MsgCode == bookmsg.LineBothSides {
			return
		}
	}
	t.Fatalf("expected both-sides issue, got %+v", ve.Issues)
}

func TestValidateJournal_NeitherDebitNorCredit(t *testing.T) {
	bad := `---
schema_version: 1
date: 2026-04-19
status: draft
lines:
  - account: "費用:会議費"
---

empty line.
`
	_, err := ValidatePath("journals/2026-04/empty.md", []byte(bad), "", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %v", err)
	}
	found := false
	for _, iss := range ve.Issues {
		if strings.Contains(iss.Message, "either debit or credit") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected either-side issue, got %+v", ve.Issues)
	}
}

func TestValidateJournal_TooManyLines(t *testing.T) {
	var b strings.Builder
	b.WriteString("---\nschema_version: 1\ndate: 2026-04-19\nstatus: draft\nlines:\n")
	for i := 0; i < book.MaxJournalLines+5; i++ {
		fmt.Fprintf(&b, "  - account: \"資産:銀行\"\n    debit: 1\n")
	}
	b.WriteString("---\n\nhuge.\n")
	_, err := ValidatePath("journals/2026-04/huge.md", []byte(b.String()), "", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %v", err)
	}
	found := false
	for _, iss := range ve.Issues {
		if strings.Contains(iss.Message, "too many lines") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected too-many-lines issue, got %+v", ve.Issues)
	}
}

func TestValidateJournal_TooLarge(t *testing.T) {
	// Oversized input is rejected before the YAML parser runs. The byte cap
	// lives in book.ParseJournalBytes, so this server path and `iris
	// validate` reject identically. A binary/garbage blob with a .md
	// extension lands here too — never reaching the parser.
	body := strings.Repeat("a", booktext.MaxJournalBytes+1)
	_, err := ValidatePath("journals/2026-04/huge.md", []byte(body), "", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %v", err)
	}
	found := false
	for _, iss := range ve.Issues {
		if iss.Field == "body" && strings.Contains(iss.Message, "parse limit") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected oversized-journal issue, got %+v", ve.Issues)
	}
}

// A negative amount is refused in a draft too: written on the other side it
// is the same entry, and a reversal is an entry with the sides swapped.
func TestValidateJournal_NegativeIsRefused(t *testing.T) {
	for _, status := range []string{"draft", "posted"} {
		bad := `---
schema_version: 1
date: 2026-04-19
status: ` + status + `
lines:
  - account: "費用:会議費"
    debit: -100
  - account: "資産:銀行"
    credit: -100
---
`
		_, err := ValidatePath("journals/2026-04/neg.md", []byte(bad), "", 0)
		var ve *Error
		if !errors.As(err, &ve) {
			t.Fatalf("%s: a negative amount was accepted: %v", status, err)
		}
		var fields []string
		for _, iss := range ve.Issues {
			if iss.MsgCode != bookmsg.LineNegative || !iss.IsError() {
				t.Errorf("%s: unexpected issue %+v", status, iss)
			}
			fields = append(fields, iss.Field)
		}
		if got := strings.Join(fields, " "); got != "frontmatter.lines[0].debit frontmatter.lines[1].credit" {
			t.Errorf("%s: fields = %s", status, got)
		}
	}
}

func TestValidateJournal_PostedNoSourceWarning(t *testing.T) {
	freezeNow(t, canonicalNow)
	body := `---
schema_version: 1
date: 2026-04-19
payee: Amazon
status: posted
lines:
  - account: "費用:会議費"
    debit: 1500
  - account: "資産:銀行"
    credit: 1500
---

Office supplies, no receipt linked yet.
`
	pp, err := ValidatePath("journals/2026-04/x.md", []byte(body), "", 0)
	if err != nil {
		t.Fatalf("missing source.ref should not block, got %v", err)
	}
	found := false
	for _, w := range pp.Warnings {
		if w.Field == "frontmatter.attachments" && w.Severity == SeverityWarning {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected attachments warning, got %+v", pp.Warnings)
	}
}

func TestValidateJournal_WorkingDraftNoSourceNoWarning(t *testing.T) {
	freezeNow(t, canonicalNow)
	// Drafts are in-flight; missing source/payee should not warn yet.
	body := `---
schema_version: 1
date: 2026-04-19
status: draft
lines:
  - account: "費用:会議費"
    debit: 1500
  - account: "資産:銀行"
    credit: 1500
---
`
	pp, err := ValidatePath("journals/2026-04/draft.md", []byte(body), "", 0)
	if err != nil {
		t.Fatalf("draft should validate, got %v", err)
	}
	for _, w := range pp.Warnings {
		if strings.Contains(w.Field, "source") || strings.Contains(w.Field, "payee") {
			t.Errorf("draft should not warn about audit fields, got %+v", w)
		}
	}
}

func TestValidateJournal_PostedNoPayeeNoBodyWarning(t *testing.T) {
	freezeNow(t, canonicalNow)
	body := `---
schema_version: 1
date: 2026-04-19
status: posted
attachments:
  - type: receipt
    path: raw/x.pdf
lines:
  - account: "費用:会議費"
    debit: 1500
  - account: "資産:銀行"
    credit: 1500
---
`
	pp, err := ValidatePath("journals/2026-04/x.md", []byte(body), "", 0)
	if err != nil {
		t.Fatalf("missing payee+body should not block, got %v", err)
	}
	found := false
	for _, w := range pp.Warnings {
		if w.Field == "frontmatter.payee" && w.Severity == SeverityWarning {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected payee/body audit warning, got %+v", pp.Warnings)
	}
}

func TestValidateJournal_PayeeOrBodyPresentNoWarning(t *testing.T) {
	freezeNow(t, canonicalNow)
	// Payee present, body empty → no audit warning (description is in payee).
	body := `---
schema_version: 1
date: 2026-04-19
payee: ABC Cafe
status: posted
attachments:
  - type: receipt
    path: raw/x.pdf
lines:
  - account: "費用:会議費"
    debit: 1500
  - account: "資産:銀行"
    credit: 1500
---
`
	pp, _ := ValidatePath("journals/2026-04/x.md", []byte(body), "", 0)
	for _, w := range pp.Warnings {
		if w.Field == "frontmatter.payee" {
			t.Errorf("payee present should not warn, got %+v", w)
		}
	}
}

func TestValidateJournal_FarPastDateWarning(t *testing.T) {
	freezeNow(t, time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC))
	// 2025-12-01 is more than 90 days before 2026-05-05.
	body := `---
schema_version: 1
date: 2025-12-01
payee: Old vendor
status: posted
attachments:
  - type: receipt
    path: raw/x.pdf
lines:
  - account: "費用:会議費"
    debit: 1500
  - account: "資産:銀行"
    credit: 1500
---
`
	pp, err := ValidatePath("journals/2025-12/x.md", []byte(body), "", 0)
	if err != nil {
		t.Fatalf("far past date should not block, got %v", err)
	}
	found := false
	for _, w := range pp.Warnings {
		if w.Field == "frontmatter.date" && strings.Contains(w.Message, "past") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected past-date warning, got %+v", pp.Warnings)
	}
}

func TestValidateJournal_FutureDateWarning(t *testing.T) {
	freezeNow(t, time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC))
	body := `---
schema_version: 1
date: 2026-06-15
payee: Prepaid rent
status: draft
lines:
  - account: "費用:家賃"
    debit: 100000
  - account: "資産:銀行"
    credit: 100000
---
`
	pp, err := ValidatePath("journals/2026-06/x.md", []byte(body), "", 0)
	if err != nil {
		t.Fatalf("future date should not block, got %v", err)
	}
	found := false
	for _, w := range pp.Warnings {
		if w.Field == "frontmatter.date" && strings.Contains(w.Message, "future") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected future-date warning, got %+v", pp.Warnings)
	}
}

// TestValidateJournal_DateWarningsReadTheBooksToday pins the clock at 08:00
// in Tokyo (23:00 UTC the day before). A JP book's today is the Tokyo date,
// so an entry dated today is not forward-dated and the 90-day window counts
// back from it; a book with no region reads today in UTC.
func TestValidateJournal_DateWarningsReadTheBooksToday(t *testing.T) {
	freezeNow(t, time.Date(2026, 12, 20, 23, 0, 0, 0, time.UTC))
	cases := []struct {
		date, region string
		want         bookmsg.Code // "" for no date warning
		today        string
	}{
		{"2026-12-21", "JP", "", ""},
		{"2026-12-22", "JP", bookmsg.JournalDateFuture, "2026-12-21"},
		{"2026-12-21", "", bookmsg.JournalDateFuture, "2026-12-20"},
		// 91 days before the Tokyo date, 90 before the UTC one.
		{"2026-09-21", "JP", bookmsg.JournalDatePast, "2026-12-21"},
		{"2026-09-21", "", "", ""},
	}
	for _, c := range cases {
		body := "---\nschema_version: 1\ndate: " + c.date + "\npayee: Shop\nstatus: draft\n" +
			"lines:\n  - account: \"費用:会議費\"\n    debit: 1500\n  - account: \"資産:銀行\"\n    credit: 1500\n---\n"
		path := "journals/" + c.date[:7] + "/x.md"
		pp, err := ValidatePathWithUnits(path, []byte(body), "", 0, book.Units{}, c.region)
		if err != nil {
			t.Fatalf("%s in %q: %v", c.date, c.region, err)
		}
		var got []Issue
		for _, w := range pp.Warnings {
			if w.Field == "frontmatter.date" {
				got = append(got, w)
			}
		}
		if c.want == "" {
			if len(got) != 0 {
				t.Errorf("%s in %q: want no date warning, got %+v", c.date, c.region, got)
			}
			continue
		}
		if len(got) != 1 || got[0].MsgCode != c.want || got[0].Args["today"] != c.today {
			t.Errorf("%s in %q: want %s with today %s, got %+v", c.date, c.region, c.want, c.today, got)
		}
	}
}

func TestValidateJournal_RecentPastNoWarning(t *testing.T) {
	freezeNow(t, time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC))
	// 30 days ago — well within tolerance.
	body := `---
schema_version: 1
date: 2026-04-05
payee: Yesterday-ish
status: draft
lines:
  - account: "費用:会議費"
    debit: 1500
  - account: "資産:銀行"
    credit: 1500
---
`
	pp, _ := ValidatePath("journals/2026-04/x.md", []byte(body), "", 0)
	for _, w := range pp.Warnings {
		if w.Field == "frontmatter.date" {
			t.Errorf("recent past should not warn about date, got %+v", w)
		}
	}
}

func TestValidateJournal_ManyLinesWarning(t *testing.T) {
	freezeNow(t, canonicalNow)
	var b strings.Builder
	b.WriteString("---\nschema_version: 1\ndate: 2026-04-19\nstatus: draft\nlines:\n")
	// 250 lines, balanced pairs of small amounts — between threshold (200)
	// and the hard cap (book.MaxJournalLines).
	const half = 125
	for i := 0; i < half; i++ {
		fmt.Fprintf(&b, "  - account: \"費用:会議費\"\n    debit: 1\n")
		fmt.Fprintf(&b, "  - account: \"資産:銀行\"\n    credit: 1\n")
	}
	b.WriteString("---\n\nlots of lines.\n")
	pp, err := ValidatePath("journals/2026-04/many.md", []byte(b.String()), "", 0)
	if err != nil {
		t.Fatalf("250 lines should pass (well under book.MaxJournalLines=%d), got %v", book.MaxJournalLines, err)
	}
	found := false
	for _, w := range pp.Warnings {
		if w.Field == "frontmatter.lines" && strings.Contains(w.Message, "lines") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected many-lines warning, got %+v", pp.Warnings)
	}
}

func TestValidateJournal_DraftAllowsUnbalanced(t *testing.T) {
	// A draft is unfinished; unbalanced debits/credits are OK at
	// the boundary — semantic balancing belongs to POST /journals.
	draft := `---
schema_version: 1
date: 2026-04-19
status: draft
lines:
  - account: "費用:会議費"
    debit: 1500
---

Work in progress.
`
	_, err := ValidatePath("journals/2026-04/draft.md", []byte(draft), "", 0)
	if err != nil {
		t.Fatalf("draft should validate structurally, got %v", err)
	}
}

// The published cap and the measured transaction ceiling are separate
// numbers with a required ordering: refuse before the write can fail.
// Pinning it here means raising book.MaxJournalLines past what the server can
// commit fails loudly instead of shipping.
func TestMaxJournalLines_UnderMeasuredCeiling(t *testing.T) {
	if book.MaxJournalLines >= txCeilingLines {
		t.Fatalf("book.MaxJournalLines (%d) admits journals the write transaction cannot commit (measured ceiling %d)",
			book.MaxJournalLines, txCeilingLines)
	}
	if linesWarnThreshold >= book.MaxJournalLines {
		t.Fatalf("linesWarnThreshold (%d) must warn before the hard cap (%d)",
			linesWarnThreshold, book.MaxJournalLines)
	}
}

// A journal exactly at the cap is accepted; one line over is rejected.
func TestValidateJournal_CapBoundary(t *testing.T) {
	build := func(n int) []byte {
		var b strings.Builder
		b.WriteString("---\nschema_version: 1\ndate: 2026-04-19\nstatus: draft\nlines:\n")
		for i := range n {
			side := "debit"
			if i%2 == 1 {
				side = "credit"
			}
			fmt.Fprintf(&b, "  - account: \"資産:銀行\"\n    %s: 1\n", side)
		}
		b.WriteString("---\n\nboundary.\n")
		return []byte(b.String())
	}

	if _, err := ValidatePath("journals/2026-04/at-cap.md", build(book.MaxJournalLines), "", 0); err != nil {
		t.Fatalf("a journal of exactly book.MaxJournalLines (%d) must be accepted, got %v", book.MaxJournalLines, err)
	}
	_, err := ValidatePath("journals/2026-04/over-cap.md", build(book.MaxJournalLines+1), "", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("book.MaxJournalLines+1 must be rejected, got %v", err)
	}
}

func TestValidateChart_ContraRules(t *testing.T) {
	chart := `schema_version: 1
accounts:
  - {path: 資産:建物, type: asset}
  - {path: 資産:有形固定資産:車両, type: asset}
  - {path: 資産:建物減価償却累計額, type: asset, contra: 資産:建物}
  - {path: 資産:減価償却累計額, type: asset, contra: 資産:有形固定資産}
  - {path: 資産:不明, type: asset, contra: 資産:土地}
  - {path: 資産:自分, type: asset, contra: 資産:自分}
  - {path: 収益:売上値引, type: income, contra: 資産:建物}
  - {path: 資産:連鎖, type: asset, contra: 資産:建物減価償却累計額}
`
	_, err := ValidatePath("config/chart-of-accounts.yaml", []byte(chart), "", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %v", err)
	}
	var got []string
	for _, iss := range ve.Issues {
		got = append(got, iss.Field)
	}
	want := []string{"accounts[4].contra", "accounts[5].contra", "accounts[6].contra", "accounts[7].contra"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("issues = %+v", ve.Issues)
	}
}

// A body that cites raw/ evidence the entry doesn't attach gets a warning,
// once per path; a linked path, prose punctuation and ../ links are handled.
func TestUnlinkedRawWarnings(t *testing.T) {
	j := book.Journal{
		Body:        "From raw/moneyforward/2026-01.csv, row 4. See [receipt](../../raw/receipts/a.pdf) and `raw/receipts/a.pdf` again.\nAlso raw/linked.pdf.",
		Attachments: []book.Attachment{{Path: "raw/linked.pdf"}},
	}
	got := UnlinkedRawWarnings(&j)
	var paths []string
	for _, w := range got {
		if w.MsgCode != bookmsg.JournalUnlinkedRaw || !strings.Contains(w.Message, "attachments") {
			t.Fatalf("issue = %+v", w)
		}
		paths = append(paths, fmt.Sprint(w.Args["path"]))
	}
	if want := "raw/moneyforward/2026-01.csv raw/receipts/a.pdf"; strings.Join(paths, " ") != want {
		t.Fatalf("paths = %v, want %s", paths, want)
	}
	if got := UnlinkedRawWarnings(&book.Journal{Body: "no evidence named"}); len(got) != 0 {
		t.Fatalf("unexpected %v", got)
	}
	// Prose spelling a name as a Mac wrote it (decomposed) still matches the
	// attachment, which parsing composed.
	mac := book.Journal{
		Body:        "From raw/\u30cf\u3099\u30b9.pdf.",
		Attachments: []book.Attachment{{Path: "raw/\u30d0\u30b9.pdf"}},
	}
	if got := UnlinkedRawWarnings(&mac); len(got) != 0 {
		t.Fatalf("decomposed prose: %v", got)
	}
}

// Each open task item in the body is one warning naming it; done items and
// a body without tasks are quiet.
func TestOpenTodoWarnings(t *testing.T) {
	j := book.Journal{Body: "Note.\n\n- [ ] Receipt still to come\n- [x] Asked\n- [ ] Run iris validate\n"}
	got := OpenTodoWarnings(&j)
	if len(got) != 2 || got[0].MsgCode != bookmsg.JournalOpenTodo || got[0].Severity != SeverityWarning || got[1].Args["todo"] != "Run iris validate" || !strings.Contains(got[0].Message, "Receipt still to come") {
		t.Fatalf("issues = %+v", got)
	}
	if got := OpenTodoWarnings(&book.Journal{Body: "- [x] all done"}); len(got) != 0 {
		t.Fatalf("unexpected %v", got)
	}
}
