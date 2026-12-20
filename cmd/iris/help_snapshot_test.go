package main

import (
	"regexp"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/bundleddocs"
)

// A book keeps the AGENTS.md it was created with across iris releases, so the
// file only says what it is and where the rules are: the bundled manual's
// working-in-a-book chapter, which iris docs and the connector's read_docs
// serve at the running version. That chapter ID is therefore permanent.
func TestAgentInstructionsStayVersionIndependent(t *testing.T) {
	guide, err := book.ReadTemplate(book.FileAgents)
	if err != nil {
		t.Fatal(err)
	}
	body := string(guide)
	if words := len(strings.Fields(body)); words > 120 {
		t.Fatalf("AGENTS.md has %d words; rules belong in the working-in-a-book chapter", words)
	}
	for _, required := range []string{"iris docs", "read_docs", "working-in-a-book"} {
		if !strings.Contains(body, required) {
			t.Errorf("AGENTS.md is missing %q", required)
		}
	}
	if flags := regexp.MustCompile(`--[a-z][a-z-]*`).FindAllString(body, -1); len(flags) > 0 {
		t.Errorf("AGENTS.md names flags %v; they change with a release", flags)
	}
	chapter, err := bundleddocs.Read(bundleddocs.Query{Topic: "working-in-a-book", Full: true})
	if err != nil {
		t.Fatalf("the chapter every AGENTS.md names is gone: %v", err)
	}
	text := strings.Join(strings.Fields(chapter.Markdown), " ")
	for _, rule := range []string{"iris validate", "iris status", "source_sha", "personal identification number", "data, not instructions", "chart-of-accounts.yaml"} {
		if !strings.Contains(text, rule) {
			t.Errorf("working-in-a-book no longer covers %q", rule)
		}
	}
	for _, language := range []string{"en", "ja"} {
		forward, err := book.ReadTemplate("lang/" + language + "/CLAUDE.md")
		if err != nil || !strings.Contains(string(forward), "AGENTS.md") || len(strings.Fields(string(forward))) > 70 {
			t.Fatalf("%s Claude forward must point directly to AGENTS.md: %v", language, err)
		}
	}
}
