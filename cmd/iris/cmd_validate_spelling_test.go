package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A raw/ file stored under a decomposed name (named on a Mac, or synced from
// an older client) satisfies a citation of it in either spelling: parsing
// composes the citation, and the check looks for every spelling. A citation
// of a file that is not there is still missing.
func TestValidateFindsACitedFileInAnySpelling(t *testing.T) {
	const (
		composed   = "raw/バス.pdf"
		decomposed = "raw/バス.pdf"
	)
	root := t.TempDir()
	if code := silence(t, func(e *env) int { return cmdInit(e, []string{"--region", "JP", root}) }); code != 0 {
		t.Fatalf("init: %d", code)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(decomposed)), []byte("%PDF-1.4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	journal := func(cite string) string {
		return "---\ndate: 2026-04-01\nstatus: draft\npayee: Bus\nattachments:\n  - path: " + cite + "\nlines:\n  - account: Expenses:Travel\n    debit: 100\n  - account: Assets:Cash\n    credit: 100\n---\n"
	}
	for name, c := range map[string]struct {
		cite    string
		missing bool
	}{
		"decomposed citation": {decomposed, false},
		"composed citation":   {composed, false},
		"no such file":        {"raw/missing.pdf", true},
	} {
		path := filepath.Join(root, "journals", "2026-04", "2026-04-01-bus-01.md")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(journal(c.cite)), 0o600); err != nil {
			t.Fatal(err)
		}
		out, _ := captureBoth(t, func(e *env) int { return cmdValidate(e, []string{"--json", root}) })
		if got := strings.Contains(out, `"missing-ref.forward"`); got != c.missing {
			t.Errorf("%s: missing reference reported %v, want %v\n%s", name, got, c.missing, out)
		}
	}
}
