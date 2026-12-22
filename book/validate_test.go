package book

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book/bookmsg"
)

// writeJournal is a tiny helper: ensures the directory and writes a minimal
// journal file at path. Content isn't parsed here — the hint check only
// counts .md files by location.
func writeJournal(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nschema_version: 1\ndate: 2026-04-16\npayee: X\nstatus: posted\nlines:\n  - account: A\n    debit: 1\n  - account: B\n    credit: 1\n---\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// initBook drops the minimum config files required for ValidateBook to proceed
// past the book/chart checks.
func initBook(t *testing.T, root string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, DirConfig), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, FileBook), []byte("schema_version: 1\nbook_id: test\nname: test\nregion: JP\nlanguage: ja\nfiscal_start_month: 1\nfiscal_year: 2026\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, FileChart), []byte("schema_version: 1\naccounts: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestValidateBook_MixedJournalLayout(t *testing.T) {
	t.Run("flat + nested emits hint", func(t *testing.T) {
		root := t.TempDir()
		initBook(t, root)
		writeJournal(t, filepath.Join(root, DirJournals, "2026-04-16-flat.md"))
		writeJournal(t, filepath.Join(root, DirJournals, "2026-04", "2026-04-16-nested.md"))

		rep, err := ValidateBook(root)
		if err != nil {
			t.Fatalf("ValidateBook: %v", err)
		}
		var hint *Issue
		for i := range rep.Issues {
			if rep.Issues[i].Severity == "hint" {
				hint = &rep.Issues[i]
				break
			}
		}
		if hint == nil {
			t.Fatalf("expected a hint issue; got %+v", rep.Issues)
		}
		if !strings.Contains(hint.Message, "mixed journal layout") {
			t.Errorf("hint message = %q; want substring 'mixed journal layout'", hint.Message)
		}
		if rep.Err() {
			t.Errorf("hint should not make the report error; Err() = true")
		}
	})

	t.Run("flat only emits no hint", func(t *testing.T) {
		root := t.TempDir()
		initBook(t, root)
		writeJournal(t, filepath.Join(root, DirJournals, "2026-04-16-a.md"))
		writeJournal(t, filepath.Join(root, DirJournals, "2026-04-17-b.md"))

		rep, err := ValidateBook(root)
		if err != nil {
			t.Fatalf("ValidateBook: %v", err)
		}
		for _, i := range rep.Issues {
			if i.Severity == "hint" {
				t.Errorf("unexpected hint: %+v", i)
			}
		}
	})

	t.Run("nested only emits no hint", func(t *testing.T) {
		root := t.TempDir()
		initBook(t, root)
		writeJournal(t, filepath.Join(root, DirJournals, "2026", "04", "a.md"))
		writeJournal(t, filepath.Join(root, DirJournals, "2026", "05", "b.md"))

		rep, err := ValidateBook(root)
		if err != nil {
			t.Fatalf("ValidateBook: %v", err)
		}
		for _, i := range rep.Issues {
			if i.Severity == "hint" {
				t.Errorf("unexpected hint: %+v", i)
			}
		}
	})
}

func TestValidateBook_FiscalYear(t *testing.T) {
	issue := func(rep Report, code bookmsg.Code) *Issue {
		for i := range rep.Issues {
			if rep.Issues[i].MsgCode == code {
				return &rep.Issues[i]
			}
		}
		return nil
	}

	t.Run("missing fiscal_year is an error", func(t *testing.T) {
		root := t.TempDir()
		initBook(t, root)
		if err := os.WriteFile(filepath.Join(root, FileBook), []byte("schema_version: 1\nbook_id: test\nname: test\nregion: JP\nlanguage: ja\nfiscal_start_month: 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		rep, err := ValidateBook(root)
		if err != nil {
			t.Fatal(err)
		}
		if iss := issue(rep, bookmsg.FiscalYearMissing); iss == nil || iss.Severity != "error" {
			t.Fatalf("want a %s error, got %+v", bookmsg.FiscalYearMissing, rep.Issues)
		}
	})

	t.Run("entries outside the book's year are flagged", func(t *testing.T) {
		root := t.TempDir()
		initBook(t, root) // FY2026, calendar year
		writeJournal(t, filepath.Join(root, DirJournals, "2026-04", "2026-04-16-in.md"))
		before := filepath.Join(root, DirJournals, "2025-12", "2025-12-31-before.md")
		after := filepath.Join(root, DirJournals, "2027-01", "2027-01-05-after.md")
		for path, date := range map[string]string{before: "2025-12-31", after: "2027-01-05"} {
			writeJournal(t, path)
			body, _ := os.ReadFile(path)
			if err := os.WriteFile(path, []byte(strings.Replace(string(body), "2026-04-16", date, 1)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		rep, err := ValidateBook(root)
		if err != nil {
			t.Fatal(err)
		}
		if iss := issue(rep, bookmsg.JournalBeforeBookYear); iss == nil || iss.Severity != "warning" || !strings.Contains(iss.FilePath, "2025-12-31-before") {
			t.Errorf("want a before-year warning on the 2025 entry, got %+v", iss)
		}
		if iss := issue(rep, bookmsg.JournalAfterBookYear); iss == nil || iss.Severity != "hint" || !strings.Contains(iss.FilePath, "2027-01-05-after") {
			t.Errorf("want an after-year hint on the 2027 entry, got %+v", iss)
		}
		if rep.Err() {
			t.Errorf("out-of-year entries should not fail the book: %+v", rep.Issues)
		}
	})
}

// A journal or asset removed while the pass runs is no longer part of the
// book: the pass leaves it out instead of failing or reporting it unreadable.
// `iris view` re-runs the pass as files change, often while an AI is still
// moving them.
func TestValidateBook_FileRemovedDuringPass(t *testing.T) {
	root := t.TempDir()
	initBook(t, root)
	staging := t.TempDir()
	journal := "---\nschema_version: 1\ndate: 2026-04-16\npayee: X\nstatus: posted\nlines:\n  - account: A\n    debit: 1\n  - account: B\n    credit: 1\n---\n"
	asset := "---\nschema_version: 1\nname: Laptop\ncategory: equipment.computer\nacquisition_date: 2026-04-15\nacquisition_cost: 480000\nsalvage_value: 1\nuseful_life_months: 48\nmethod: straight_line\nasset_account: A\ndepreciation_expense_account: B\naccumulated_depreciation_account: C\n---\n"
	type churned struct{ dir, body string }
	sets := []churned{
		{filepath.Join(root, DirJournals, "2026-04"), journal},
		{filepath.Join(root, DirAssets), asset},
	}
	const files = 100
	// place renames a finished file in, so a reader sees all of it or none.
	place := func(dir, name, body string) error {
		staged := filepath.Join(staging, filepath.Base(dir)+"-"+name)
		if err := os.WriteFile(staged, []byte(body), 0o644); err != nil {
			return err
		}
		return os.Rename(staged, filepath.Join(dir, name))
	}
	for _, set := range sets {
		if err := os.MkdirAll(set.dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for i := range files {
			if err := place(set.dir, fmt.Sprintf("2026-04-16-%03d.md", i), set.body); err != nil {
				t.Fatal(err)
			}
		}
	}

	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		for {
			for i := range files {
				for _, set := range sets {
					select {
					case <-stop:
						done <- nil
						return
					default:
					}
					name := fmt.Sprintf("2026-04-16-%03d.md", i)
					if err := os.Remove(filepath.Join(set.dir, name)); err != nil {
						done <- err
						return
					}
					if err := place(set.dir, name, set.body); err != nil {
						done <- err
						return
					}
				}
			}
		}
	}()
	defer func() {
		close(stop)
		if err := <-done; err != nil {
			t.Errorf("churn: %v", err)
		}
	}()

	for range 50 {
		rep, err := ValidateBook(root)
		if err != nil {
			t.Fatalf("ValidateBook while files are removed: %v", err)
		}
		for _, issue := range rep.Issues {
			if issue.MsgCode == bookmsg.JournalParseError || issue.MsgCode == bookmsg.AssetParseError {
				t.Fatalf("a removed file is reported unreadable: %+v", issue)
			}
		}
	}
}
