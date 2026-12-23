package main

import (
	"bytes"
	jsonv2 "encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
)

// A book can come from someone else: cloned, unpacked from an archive, or in
// a shared folder. These tests plant in one what its author could, and check
// that a command's writes stay in the book and what it prints is only text.

// hostileBook is a book with one posted entry on account, and a folder outside
// it that holds a file nothing may change.
func hostileBook(t *testing.T) (root, outside, victim string) {
	t.Helper()
	dir := t.TempDir()
	root, outside = filepath.Join(dir, "acme-2026"), filepath.Join(dir, "outside")
	if _, err := book.InitBook(book.InitOptions{Path: root, Region: "JP", Language: "en", FiscalYear: 2026}); err != nil {
		t.Fatal(err)
	}
	plant(t, root, "journals/2026-01/2026-01-05-a.md", "---\nschema_version: 1\ndate: 2026-01-05\nstatus: posted\nlines:\n  - account: Assets:Cash\n    debit: 100\n  - account: Income:Sales\n    credit: 100\n---\n")
	victim = plant(t, outside, "victim", "keep")
	return root, outside, victim
}

func plant(t *testing.T, root, rel, content string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func plantLink(t *testing.T, root, rel, target string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skip(err) // Windows without the right to make links
	}
}

// untouched checks that outside holds the victim file, as it was, and nothing
// else.
func untouched(t *testing.T, outside string) {
	t.Helper()
	if got := readFileText(t, outside, "victim"); got != "keep" {
		t.Errorf("the file outside the book now holds %q", got)
	}
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 1 {
		t.Errorf("the folder outside the book holds %v, %v", entries, err)
	}
}

func irisIn(t *testing.T, args ...string) (code int, out, errs string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code = realMain(captured(&stdout, &stderr), args)
	return code, stdout.String(), stderr.String()
}

func TestExportStaysInTheBook(t *testing.T) {
	root, outside, victim := hostileBook(t)
	cfg, err := book.ParseConfigFile(filepath.Join(root, book.FileBook))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	today := book.Today(cfg.Region).Format("2006-01-02")
	folder, file := cfg.BookID+"-export-"+today, cfg.BookID+"-assets-"+today+".csv"

	// What stands where the export would go by default is refused.
	for _, name := range []string{"journals.csv", "trial-balance.csv", "ledger-assets-cash.csv"} {
		plantLink(t, root, folder+"/"+name, victim)
	}
	plantLink(t, root, file, filepath.Join(outside, "new.csv"))
	for _, args := range [][]string{{"export"}, {"export", "assets"}} {
		if code, _, errs := irisIn(t, args...); code != 1 || !strings.Contains(errs, "already exists") {
			t.Errorf("%v: exit %d, %q", args, code, errs)
		}
	}
	untouched(t, outside)

	// Named with --out, a planted file is replaced and a linked folder refused.
	if code, _, errs := irisIn(t, "export", "--out", folder); code != 0 {
		t.Errorf("exit %d, %q", code, errs)
	}
	plantLink(t, root, "raw", outside)
	for _, args := range [][]string{{"export", "--out", "raw/csv"}, {"export", "assets", "--out", "raw/assets.csv"}} {
		if code, _, errs := irisIn(t, args...); code != 1 || !strings.Contains(errs, "raw must be a real folder") {
			t.Errorf("%v: exit %d, %q", args, code, errs)
		}
	}
	untouched(t, outside)
}

func TestExportNamesItsFolderAfterAPlainID(t *testing.T) {
	root, outside, _ := hostileBook(t)
	config := readFileText(t, root, book.FileBook)
	cfg, err := book.ParseConfigBytes([]byte(config))
	if err != nil {
		t.Fatal(err)
	}
	today := book.Today(cfg.Region).Format("2006-01-02")
	for _, id := range []string{"../outside/drop", `..\outside\drop`, "/drop", `"\x1b[2J"`, `""`} {
		plant(t, root, book.FileBook, strings.Replace(config, cfg.BookID, id, 1))
		here := t.TempDir()
		t.Chdir(here)
		for _, args := range [][]string{{"export", root}, {"export", "assets", root}} {
			if code, _, errs := irisIn(t, args...); code != 0 {
				t.Errorf("%s: %v: exit %d, %q", id, args, code, errs)
			}
		}
		for _, name := range []string{"book-export-" + today, "book-assets-" + today + ".csv"} {
			if _, err := os.Stat(filepath.Join(here, name)); err != nil {
				t.Errorf("%s: %v", id, err)
			}
		}
	}
	untouched(t, outside)
}

func TestExportWritesWhereThePersonSays(t *testing.T) {
	root, _, victim := hostileBook(t)
	link := filepath.Join(t.TempDir(), "link.csv")
	if err := os.Symlink(victim, link); err != nil {
		t.Skip(err)
	}
	if code, _, errs := irisIn(t, "export", "assets", "--out", link, root); code != 0 {
		t.Fatalf("exit %d, %q", code, errs)
	}
	if raw, _ := os.ReadFile(victim); string(raw) == "keep" {
		t.Error("a link outside the book, named by the person, was not followed")
	}
}

// tree is every file under root with its content, and every link with its
// target.
func tree(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.Readlink(p)
		if err != nil {
			raw, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			content = string(raw)
		}
		b.WriteString(p + "\n" + content + "\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

const lateEntry = "---\nschema_version: 1\ndate: 2027-01-05\nstatus: posted\nlines:\n  - account: Assets:Cash\n    debit: 100\n  - account: Income:Sales\n    credit: 100\nattachments:\n  - path: raw/h/r.pdf\n---\n"

// A link out of this year's book is refused before anything is copied; one
// that stays inside it is copied as the file it names.
func TestYearendCopiesOnlyTheBooksOwnFiles(t *testing.T) {
	for _, rel := range []string{"README.md", "config/extra.yaml", book.FileDecisions, "raw/h/r.pdf", "raw/h"} {
		t.Run(rel, func(t *testing.T) {
			root, outside, victim := hostileBook(t)
			plant(t, root, "journals/2027-01/2027-01-05-b.md", lateEntry)
			target := victim
			if rel == "raw/h" {
				plant(t, outside, "r.pdf", "secret")
				target = outside
			}
			plantLink(t, root, rel, target)
			before := tree(t, root)
			for _, args := range [][]string{{"yearend", "--dry-run", root}, {"yearend", root}} {
				if code, _, errs := irisIn(t, args...); code != 1 || !strings.Contains(errs, rel) {
					t.Errorf("%v: exit %d, %q", args, code, errs)
				}
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(root), "acme-2027")); !os.IsNotExist(err) {
				t.Errorf("a next book was begun: %v", err)
			}
			if tree(t, root) != before {
				t.Error("the book changed")
			}
		})
	}
	root, _, _ := hostileBook(t)
	plant(t, root, book.FileAgents, "contract")
	plantLink(t, root, book.FileClaude, book.FileAgents)
	if code, _, errs := irisIn(t, "yearend", root); code != 0 {
		t.Fatalf("exit %d, %q", code, errs)
	}
	next := filepath.Join(filepath.Dir(root), "acme-2027")
	if got := readFileText(t, next, book.FileClaude); got != "contract" {
		t.Errorf("CLAUDE.md in the next book holds %q", got)
	}
}

// A next year's book with a linked folder where the run would write is
// refused before either book changes.
func TestYearendWritesOnlyInTheNextBook(t *testing.T) {
	for _, folder := range []string{"journals/2027-01", "raw/h", "raw", "config"} {
		t.Run(folder, func(t *testing.T) {
			root, outside, _ := hostileBook(t)
			if code, _, errs := irisIn(t, "yearend", root); code != 0 {
				t.Fatalf("exit %d, %q", code, errs)
			}
			next := filepath.Join(filepath.Dir(root), "acme-2027")
			plant(t, root, "journals/2027-01/2027-01-05-b.md", lateEntry)
			plant(t, root, "raw/h/r.pdf", "receipt")
			target := outside
			if folder == "config" {
				// It must still read as the next year's book.
				target = filepath.Join(filepath.Dir(root), "config")
				if err := os.Rename(filepath.Join(next, "config"), target); err != nil {
					t.Fatal(err)
				}
			}
			plantLink(t, next, folder, target)
			before := tree(t, filepath.Dir(root))
			if code, _, errs := irisIn(t, "yearend", root); code != 1 || !strings.Contains(errs, folder+" must be a real folder") {
				t.Errorf("exit %d, %q", code, errs)
			}
			if tree(t, filepath.Dir(root)) != before {
				t.Error("something changed")
			}
			untouched(t, outside)
		})
	}
}

func TestDepreciationIsWrittenInTheBook(t *testing.T) {
	root, outside, _ := hostileBook(t)
	plant(t, root, "assets/pc.md", "---\nschema_version: 1\nname: PC\nacquisition_date: 2026-01-10\nacquisition_cost: 240000\nsalvage_value: 0\nuseful_life_months: 48\nmethod: straight_line\nasset_account: Assets:Equipment\naccumulated_depreciation_account: Assets:EquipmentAccumulatedDepreciation\ndepreciation_expense_account: Expenses:Depreciation\n---\n")
	plantLink(t, root, "journals/2026-03/auto", outside)
	code, out, errs := irisIn(t, "asset", "depreciate", "--apply", "--month", "2026-03", root)
	if !strings.Contains(out+errs, "journals/2026-03/auto") {
		t.Errorf("exit %d, %q, %q", code, out, errs)
	}
	untouched(t, outside)
}

func TestAFilingIsWrittenInTheBook(t *testing.T) {
	root, outside, _ := hostileBook(t)
	plantLink(t, root, "filings", outside)
	res := &overlay.RecipeResult{Recipe: &overlay.Recipe{ID: "x"}}
	if _, err := writeFilingResult(root, book.Config{}, "filings/a.md", res); err == nil || !strings.Contains(err.Error(), "filings must be a real folder") {
		t.Errorf("%v", err)
	}
	untouched(t, outside)
}

// Every command's output goes through one writer, so what a book's author
// wrote is text wherever it comes out: a result, an error, or --json.
func TestWhatABookSaysIsPrintedAsText(t *testing.T) {
	root, _, _ := hostileBook(t)
	config := readFileText(t, root, book.FileBook)
	const planted = "\\e[31m\\u009b2J\\x7fname"
	plant(t, root, book.FileBook, strings.Replace(config, "\nname:", "\nname: \""+planted+"\" #", 1))
	plant(t, root, "assets/pc.md", "---\nschema_version: 1\nname: \""+planted+"\"\nacquisition_date: 2026-01-10\nacquisition_cost: 240000\nsalvage_value: 0\nuseful_life_months: 48\nmethod: straight_line\nasset_account: Assets:Equipment\naccumulated_depreciation_account: Assets:EquipmentAccumulatedDepreciation\ndepreciation_expense_account: Expenses:Depreciation\n---\n")
	for _, args := range [][]string{
		{"status", root}, {"status", "--json", root}, {"asset", "schedule", root}, {"asset", "schedule", "--json", root},
	} {
		code, out, errs := irisIn(t, args...)
		if code != 0 || !strings.Contains(out, `\u009b2J\u007fname`) {
			t.Errorf("%v: exit %d, %q, %q", args, code, out, errs)
		}
		assertInert(t, strings.Join(args[:2], " "), out+errs)
		if args[len(args)-2] == "--json" {
			var v any
			if err := jsonv2.Unmarshal([]byte(out), &v); err != nil || !strings.Contains(fmt.Sprint(v), "\x1b[31m\u009b2J\x7fname") {
				t.Errorf("%v: %v: the JSON doesn't hold the name as written: %s", args, err, out)
			}
		}
	}
	// An error that quotes the book, printed by failed.
	plant(t, root, book.FileBook, strings.Replace(config, "schema_version: 1", "schema_version: !x%1B%5B31m 1", 1))
	for _, args := range [][]string{{"export", root}, {"report", "tb", root}, {"validate", root}} {
		code, out, errs := irisIn(t, args...)
		if code == 0 || !strings.Contains(out+errs, `\x1b[31m`) {
			t.Errorf("%v: exit %d, %q, %q", args, code, out, errs)
		}
		assertInert(t, args[0], out+errs)
	}
}

// A value with a line break doesn't add a line of its own to what a command
// reports: whatever follows the break is indented, or on the same line.
func TestABookCannotAddLinesToAReport(t *testing.T) {
	root, _, _ := hostileBook(t)
	config := readFileText(t, root, book.FileBook)
	plant(t, root, book.FileBook, strings.Replace(config, "\nname:", "\nstrict_accounts: false\noverlays: [\"x@1\\nFORGED: a\"]\nname: \"U\\nFORGED: b\" #", 1))
	plant(t, root, "journals/2026-02/a.md", "---\nschema_version: 1\ndate: 2026-02-05\nstatus: posted\nlines:\n  - account: \"Expenses:Food\\nFORGED: c\"\n    debit: 100\n  - account: Assets:Cash\n    credit: 100\n---\n")
	plant(t, root, ".iris/sync/attention.json", `{"records":[{"path":"p\nFORGED: d","reason":"r\nFORGED: e","issues":[{"field":"f\nFORGED: f","message":"m\nFORGED: g","rule":"r\nFORGED: h"}]}]}`)
	quoted := 0
	for _, args := range [][]string{
		{"validate", root}, {"status", root}, {"status", "--record", "journals/2026-02/a.md", root}, {"status", "--task", "x", root},
		{"export", "--out", filepath.Join(t.TempDir(), "x"), root},
	} {
		_, out, errs := irisIn(t, args...)
		quoted += strings.Count(out+errs, "FORGED")
		for line := range strings.Lines(out + errs) {
			if strings.HasPrefix(line, "FORGED") {
				t.Errorf("%v printed the line %q", args[:len(args)-1], line)
			}
		}
	}
	if quoted < 8 {
		t.Errorf("only %d planted values were printed; the test no longer reaches them", quoted)
	}
}
