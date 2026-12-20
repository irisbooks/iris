package verdict

import (
	"errors"
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/validate"
)

// requireViolation extracts a *Violation from err for tests that inspect
// concrete fields like Code or Issues. Fails the test if err is nil or not a
// Violation.
func requireViolation(t *testing.T, err error) *Violation {
	t.Helper()
	if err == nil {
		t.Fatalf("expected *Violation, got nil error")
	}
	var v *Violation
	if !errors.As(err, &v) {
		t.Fatalf("expected *Violation, got %T: %v", err, err)
	}
	if v == nil {
		t.Fatalf("expected *Violation, got typed-nil pointer")
	}
	return v
}

func journalAt(date time.Time) *book.Journal {
	return &book.Journal{Date: book.Date{Time: date}}
}

func dt(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func payloadAt(path string, j *book.Journal) *validate.ParsedPayload {
	return &validate.ParsedPayload{Kind: validate.KindJournal, Path: path, Journal: j}
}

func TestJournalSourceRefVerdict_RawMissing(t *testing.T) {
	v := requireViolation(t, JournalSourceRefVerdict("journals/x.md", "raw/receipt.pdf", 0, false))
	if v.Code != "MISSING_REF" {
		t.Fatalf("Code = %q, want MISSING_REF", v.Code)
	}
}

func TestJournalSourceRefVerdict_Exists_Pass(t *testing.T) {
	if e := JournalSourceRefVerdict("journals/x.md", "raw/receipt.pdf", 0, true); e != nil {
		t.Fatalf("existing ref should pass, got %v", e)
	}
}

func TestJournalDateInsideFY_Plausible(t *testing.T) {
	now := dt(2026, time.May, 1)
	p := payloadAt("journals/2026-fy/x.md", journalAt(dt(2026, time.January, 1)))
	if e := JournalDateInsideFYVerdict(p, now); e != nil {
		t.Fatalf("plausible date should pass, got %+v", e)
	}
}

func TestJournalDateInsideFY_AcceptsHistorical(t *testing.T) {
	// 1 AD onward is accepted — historical books backfilling pre-2000 entries
	// should not be blocked.
	now := dt(2026, time.May, 1)
	p := payloadAt("journals/1999-fy/x.md", journalAt(dt(1999, time.January, 1)))
	if e := JournalDateInsideFYVerdict(p, now); e != nil {
		t.Fatalf("1999 should be accepted under min=1AD floor, got %+v", e)
	}
}

func TestJournalDateInsideFY_RejectsYearZero(t *testing.T) {
	// Year 0 is impossible (Go's time.Date treats it as 1 BC); below the min=1
	// floor, so it must be rejected.
	now := dt(2026, time.May, 1)
	p := payloadAt("journals/0000-fy/x.md", journalAt(dt(0, time.January, 1)))
	v := requireViolation(t, JournalDateInsideFYVerdict(p, now))
	if v.Code != "DATE_OUT_OF_RANGE" {
		t.Fatalf("Code = %q, want DATE_OUT_OF_RANGE", v.Code)
	}
}

func TestJournalDateInsideFY_FarFuture(t *testing.T) {
	now := dt(2026, time.May, 1)
	p := payloadAt("journals/2099-fy/x.md", journalAt(dt(2099, time.January, 1)))
	v := requireViolation(t, JournalDateInsideFYVerdict(p, now))
	if v.Code != "DATE_OUT_OF_RANGE" {
		t.Fatalf("Code = %q, want DATE_OUT_OF_RANGE", v.Code)
	}
}

func TestJournalDateInsideFY_BufferAllowsNextYear(t *testing.T) {
	now := dt(2026, time.May, 1)
	p := payloadAt("journals/2027-fy/x.md", journalAt(dt(2027, time.January, 1)))
	if e := JournalDateInsideFYVerdict(p, now); e != nil {
		t.Fatalf("now+1 buffer should accept 2027, got %+v", e)
	}
}

func contains(s, sub string) bool {
	return s != "" && len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}

func TestFolderMonth(t *testing.T) {
	cases := []struct {
		path  string
		y, m  int
		match bool
	}{
		{"journals/2026-04/2026-04-15-x.md", 2026, 4, true},
		{"journals/2027-02/auto/dep-x.md", 2027, 2, true},
		{"journals/2026/04/2026-04-15-x.md", 0, 0, false}, // legacy fy/mm
		{"journals/2026-fy/2026-04-15-x.md", 0, 0, false},
		{"journals/2026-13/x.md", 0, 0, false},
		{"journals/2026-4/x.md", 0, 0, false}, // not canonical
		{"notes/2026-04/x.md", 0, 0, false},
	}
	for _, c := range cases {
		y, m, ok := FolderMonth(c.path)
		if ok != c.match || y != c.y || m != c.m {
			t.Errorf("FolderMonth(%q) = %d, %d, %v; want %d, %d, %v", c.path, y, m, ok, c.y, c.m, c.match)
		}
	}
}

func TestJournalFolderVerdict_MonthFolder(t *testing.T) {
	// The folder is the calendar month whatever the fiscal start month:
	// an April-start book's February entry files under its own month.
	p := payloadAt("journals/2027-02/2027-02-15-x.md", journalAt(dt(2027, time.February, 15)))
	if e := JournalFolderVerdict(p); e != nil {
		t.Fatalf("own month should pass, got %v", e)
	}
	p = payloadAt("journals/2027-01/2027-02-15-x.md", journalAt(dt(2027, time.February, 15)))
	v := requireViolation(t, JournalFolderVerdict(p))
	if v.Code != "PATH_DATE_MISMATCH" || v.Issues[0].MsgCode != book.MsgPathMonthMismatch {
		t.Fatalf("got %s / %s, want PATH_DATE_MISMATCH / %s", v.Code, v.Issues[0].MsgCode, book.MsgPathMonthMismatch)
	}
}

func TestJournalFolderVerdict_OtherFoldersPass(t *testing.T) {
	// Only a journals/YYYY-MM/ folder carries a date to check.
	for _, path := range []string{
		"journals/2027-02-15-x.md",
		"journals/vendors/2027-02-15-x.md",
		"journals/2027/02/2027-02-15-x.md",
	} {
		p := payloadAt(path, journalAt(dt(2027, time.February, 15)))
		if e := JournalFolderVerdict(p); e != nil {
			t.Errorf("%s: expected pass, got %v", path, e)
		}
	}
}
