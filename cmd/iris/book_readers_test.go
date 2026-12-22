package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
)

// readers are the commands that read a whole book, given its folder.
func readers(root, out string) map[string][]string {
	return map[string][]string{
		"validate":  {"validate", root},
		"status":    {"status", root},
		"report":    {"report", "tb", root},
		"export":    {"export", "--out", out, root},
		"reconcile": {"reconcile", root},
		"networth":  {"networth", "--as-of", "2026-06-30", root},
		"assets":    {"asset", "schedule", root},
		"yearend":   {"yearend", "--dry-run", "--local", root},
	}
}

func TestReadersNameAFolderThatIsNotABook(t *testing.T) {
	empty, out := t.TempDir(), t.TempDir()
	for _, root := range []string{empty, filepath.Join(empty, "gone")} {
		want := (&book.NotBookError{Path: root}).Error()
		for name, args := range readers(root, out) {
			var stdout, errs bytes.Buffer
			if code := realMain(captured(&stdout, &errs), args); code == 0 || !strings.Contains(errs.String(), want) {
				t.Errorf("%s: exit %d, %q", name, code, errs.String())
			}
		}
	}
}

// What macOS and trash folders leave behind is no part of the book, for any
// command.
func TestReadersIgnoreFilesThatDoNotSync(t *testing.T) {
	root := filepath.Join(t.TempDir(), "book")
	if _, err := book.InitBook(book.InitOptions{Path: root, Region: "JP", Language: "en", FiscalYear: 2026}); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	run := func(args []string) string {
		var stdout, errs bytes.Buffer
		code := realMain(captured(&stdout, &errs), args)
		return strings.TrimSpace(stdout.String()+errs.String()) + "\nexit " + string(rune('0'+code))
	}
	before := map[string]string{}
	for name, args := range readers(root, out) {
		before[name] = run(args)
	}
	for _, rel := range []string{"journals/._a.md", "journals/.trash/a.md", "journals/__MACOSX/a.md", "assets/._a.md", "filings/._a.md", "notes/._a.md"} {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("\x00\x05\x16\x07"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, args := range readers(root, out) {
		if after := run(args); after != before[name] {
			t.Errorf("%s:\n%s\nbecame\n%s", name, before[name], after)
		}
	}
}
