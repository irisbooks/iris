package main

import (
	"bytes"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// Commands print text by default and JSON with --json. The text is rendered
// from the same JSON, so every value and member name the JSON holds appears
// in the text: an agent or person reading either gets the same facts.
func TestTextDefaultHoldsEveryJSONFact(t *testing.T) {
	isolateCredentials(t)
	root := reportTestBook(t)
	t.Chdir(t.TempDir())
	journals, err := filepath.Glob(filepath.Join(root, "journals", "*", "*.md"))
	if err != nil || len(journals) == 0 {
		t.Fatal("no journals in the test book", err)
	}
	journal, _ := filepath.Rel(root, journals[0])
	// reconcile reads every journal against the chart, which this report
	// fixture does not satisfy; a sample book does.
	sample := filepath.Join(t.TempDir(), "sample")
	if _, stderr, code := captureCLI(t, []string{"init", "--region", "JP", "--name", "Sample", "--sample", sample}); code != 0 {
		t.Fatal(stderr)
	}
	for _, args := range [][]string{
		{"report", "tb", "--as-of", "2026-12-31", root},
		{"report", "tb", "--from", "2026-02-01", "--as-of", "2026-12-31", root},
		{"report", "pl", "--from", "2026-01-01", "--to", "2026-12-31", root},
		{"report", "bs", "--as-of", "2026-12-31", root},
		{"report", "trend", "--from", "2026-01-01", "--to", "2026-12-31", root},
		{"report", "cf", "--from", "2026-01-01", "--to", "2026-12-31", root},
		{"report", "ledger", "--account", "資産:普通預金", "--as-of", "2026-12-31", root},
		{"report", "sum", "--by", "account,month", root},
		{"status", "--task", "journal-balance.journal", root},
		{"reconcile", sample},
		{"networth", "--as-of", "2026-12-31", root},
		{"networth", "history", "--as-of", "2026-12-31", root},
		{"networth", "movers", "--as-of", "2026-12-31", root},
		{"journal", "complete", "--book-path", root, filepath.ToSlash(journal)},
		{"yearend", "--dry-run", "--to", filepath.Join(t.TempDir(), "next"), sample},
	} {
		t.Run(strings.Join(args[:2], " "), func(t *testing.T) {
			text, stderr, code := captureCLI(t, args)
			raw, _, jsonCode := captureCLI(t, append(append([]string{}, args...), "--json"))
			if code != jsonCode || stderr != "" && code == 0 {
				t.Fatalf("exit %d (json %d): %s", code, jsonCode, stderr)
			}
			if jsontext.Value([]byte(text)).IsValid() || !jsontext.Value([]byte(raw)).IsValid() {
				t.Fatalf("default is not text, or --json is not JSON (exit %d, stderr %q):\n%s\n%s", code, stderr, text, raw)
			}
			var result any
			if err := jsonv2.Unmarshal([]byte(raw), &result); err != nil {
				t.Fatal(err)
			}
			for _, fact := range jsonFacts(result) {
				if !strings.Contains(text, fact) {
					t.Errorf("text lacks %q, which --json has:\n%s", fact, text)
				}
			}
		})
	}
}

// jsonFacts lists what a JSON result states: its member names and its
// scalar values, each line of a multi-line string separately. A list
// spread across named columns (a trend's values, a sum's keys) shows its
// column names instead of its own, so those member names are left out.
func jsonFacts(v any) []string {
	var facts []string
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, child := range v {
				if k != "values" && k != "keys" {
					facts = append(facts, k)
				}
				walk(child)
			}
		case []any:
			for _, child := range v {
				walk(child)
			}
		case string:
			for line := range strings.Lines(v) {
				if line = strings.TrimSpace(line); line != "" {
					facts = append(facts, line)
				}
			}
		case nil:
		default:
			facts = append(facts, fmt.Sprint(v))
		}
	}
	walk(v)
	return facts
}

// Text follows the statement's own order, so it reads top to bottom: income
// before expenses before their totals, and the metadata a report adds last.
func TestTextFollowsStatementOrder(t *testing.T) {
	isolateCredentials(t)
	root := reportTestBook(t)
	t.Chdir(t.TempDir())
	text, _, code := captureCLI(t, []string{"report", "pl", "--from", "2026-01-01", "--to", "2026-12-31", root})
	if code != 0 {
		t.Fatal(code, text)
	}
	last := -1
	for _, label := range []string{"\nincome:", "\nexpenses:", "\ntotalIncome:", "\ntotalExpense:", "\nnet:", "\ncurrency:", "\nselection:"} {
		at := strings.Index("\n"+text, label)
		if at <= last {
			t.Fatalf("%q out of order:\n%s", label, text)
		}
		last = at
	}
}

// Columns line up whatever the account names are written in: wide (East
// Asian) characters count as two columns, amounts align right.
func TestTextTableAlignsWideNames(t *testing.T) {
	raw := []byte(`{"rows":[{"account":"資産:普通預金","net":"1262430"},{"account":"Assets:Cash","net":"5"},{"account":"費用","net":"-55250"}]}`)
	var out bytes.Buffer
	if err := writeTextResult(&out, raw, nil, textOptions{}); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if lines[0] != "rows:" || len(lines) != 5 {
		t.Fatalf("%q", lines)
	}
	end := displayWidth(lines[1])
	for _, line := range lines[2:] {
		if displayWidth(line) != end {
			t.Errorf("row ends at column %d, header at %d:\n%s", displayWidth(line), end, out.String())
		}
	}
	if !strings.HasSuffix(lines[2], "1262430") || !strings.HasSuffix(lines[3], "      5") {
		t.Errorf("amounts not right-aligned:\n%s", out.String())
	}
}

func TestDisplayWidth(t *testing.T) {
	for s, want := range map[string]int{"abc": 3, "資産": 4, "ｱ": 1, "Ａ": 2, "かな": 4, "e\u0301": 1, "": 0} {
		if got := displayWidth(s); got != want {
			t.Errorf("displayWidth(%q) = %d, want %d", s, got, want)
		}
	}
}

// --json only has a result to print for a yearend preview; a run prints
// progress, so asking for JSON there is refused rather than ignored.
