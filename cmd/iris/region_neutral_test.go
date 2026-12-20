package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestCoreHelpIsRegionNeutral holds the CLI's own text to the rule the
// manual already follows: core help names no jurisdiction's rules,
// authorities, forms or tax terms; those come from overlay packages
// (TestMCPTextIsRegionNeutral holds the online edition's MCP text to it). The terms are the ones
// `make manual.check` refuses in English text (scripts/manual-check.sh),
// read from that script so there is one list.
func TestCoreHelpIsRegionNeutral(t *testing.T) {
	terms := manualCheckRegionTerms(t)
	isolateCredentials(t)
	t.Chdir(t.TempDir())
	for _, path := range append([]string{""}, helpPaths()...) {
		page, err := captureHelpPage(path)
		if err != nil {
			t.Fatal(err)
		}
		checkRegionNeutral(t, terms, strings.TrimSpace("iris "+path+" --help"), page.Text)
	}
}

// checkRegionNeutral reports each line of text that names region content.
func checkRegionNeutral(t *testing.T, terms *regexp.Regexp, where, text string) {
	t.Helper()
	for _, line := range strings.Split(text, "\n") {
		if m := terms.FindString(line); m != "" {
			t.Errorf("%s names region content %q: %s", where, m, strings.TrimSpace(line))
		}
	}
}

// manualCheckRegionTerms compiles region_terms and region_terms_en from
// scripts/manual-check.sh, the English-text form of its region check.
func manualCheckRegionTerms(t *testing.T) *regexp.Regexp {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "scripts", "manual-check.sh"))
	if os.IsNotExist(err) {
		t.Skip("the manual's check is outside a standalone iris source release")
	}
	if err != nil {
		t.Fatal(err)
	}
	var parts []string
	for _, name := range []string{"region_terms", "region_terms_en"} {
		m := regexp.MustCompile(`(?m)^` + name + `='([^']+)'$`).FindSubmatch(raw)
		if m == nil {
			t.Fatalf("scripts/manual-check.sh has no %s='…' line", name)
		}
		parts = append(parts, string(m[1]))
	}
	return regexp.MustCompile(strings.Join(parts, "|"))
}
