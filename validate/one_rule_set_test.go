package validate

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

// finding is what a client can act on: the rule, how bad it is, and where.
type finding struct {
	code  bookmsg.Code
	error bool
	field string
}

func findings(issues []Issue) []finding {
	var out []finding
	for _, issue := range issues {
		out = append(out, finding{issue.MsgCode, issue.IsError(), strings.TrimPrefix(issue.Field, "frontmatter.")})
	}
	return out
}

// What the write boundary refuses, `iris validate` and the calculations
// (accounting) refuse with the same code, severity and field. They may add
// findings of their own: an entry that counts must also balance.
func TestTheSameRuleAnswersTheSameEverywhere(t *testing.T) {
	journals := map[string]string{
		"no date":        "status: draft\nlines:\n  - {account: \"A:B\", debit: 1}\n  - {account: \"C:D\", credit: 1}\n",
		"unknown status": "date: 2026-04-19\nstatus: done\nlines:\n  - {account: \"A:B\", debit: 1}\n  - {account: \"C:D\", credit: 1}\n",
		"both sides":     "date: 2026-04-19\nstatus: posted\nlines:\n  - {account: \"A:B\", debit: 1, credit: 1}\n  - {account: \"C:D\", credit: 1}\n",
		"no side":        "date: 2026-04-19\nstatus: draft\nlines:\n  - {account: \"A:B\"}\n  - {account: \"C:D\", credit: 1}\n",
		"negative":       "date: 2026-04-19\nstatus: draft\nlines:\n  - {account: \"A:B\", debit: -1}\n  - {account: \"C:D\", credit: -1}\n",
		"no account":     "date: 2026-04-19\nstatus: draft\nlines:\n  - {account: \"\", debit: 1}\n  - {account: \"C:D\", credit: 1}\n",
		"no lines":       "date: 2026-04-19\nstatus: draft\nlines: []\n",
	}
	for name, frontmatter := range journals {
		raw := []byte("---\nschema_version: 1\n" + frontmatter + "---\n")
		j, err := book.ParseJournalBytes("journals/x.md", raw, 0, book.Units{})
		if err != nil {
			t.Errorf("%s: the case doesn't parse: %v", name, err)
			continue
		}
		_, refused := ValidatePath("journals/x.md", raw, "", 0)
		sameFindings(t, name, refused, accounting.ValidateJournal(j, nil))
	}

	charts := map[string]string{
		"duplicate path": "{path: \"Assets:Cash\", type: asset}, {path: \"Assets:Cash\", type: asset}",
		"duplicate code": "{path: \"Assets:Cash\", type: asset, code: \"1\"}, {path: \"Assets:Bank\", type: asset, code: \"1\"}",
		"type":           "{path: \"Assets:Cash\", type: money}",
		"no path":        "{path: \"\", type: asset}",
		"retained":       "{path: \"Assets:Cash\", type: asset, retained_earnings: true}",
		"section":        "{path: \"Assets:Cash\", type: asset, section: sales}",
		"contra":         "{path: \"Assets:Cash\", type: asset, contra: \"Assets:Gone\"}",
	}
	for name, accounts := range charts {
		raw := []byte("schema_version: 1\naccounts: [" + accounts + "]\n")
		chart, err := book.ParseChartBytes(raw)
		if err != nil {
			t.Errorf("%s: the case doesn't parse: %v", name, err)
			continue
		}
		_, refused := ValidatePath(book.FileChart, raw, "", 0)
		sameFindings(t, name, refused, accounting.ValidateChart(chart))
	}
}

func sameFindings(t *testing.T, name string, refused error, local []Issue) {
	t.Helper()
	var boundary *Error
	if !errors.As(refused, &boundary) {
		t.Errorf("%s: the write boundary accepts it: %v", name, refused)
		return
	}
	got := findings(local)
	for _, want := range findings(boundary.Issues) {
		if want.code == "" || !want.error || !slices.Contains(got, want) {
			t.Errorf("%s: the write boundary says %+v, accounting says %+v", name, want, got)
		}
	}
}

// A shape the parser refuses reads the same at the boundary as in
// `iris validate`: one coded issue per field, not the parser's text.
func TestFrontmatterShapesAreReportedByField(t *testing.T) {
	_, err := ValidatePath("journals/x.md", []byte("---\nschema_version: 1\ndate: 2026-04-19\nstatus: draft\nattachments: raw/a.pdf\ntags: food\nlines:\n  - {account: \"A:B\", debit: 1}\n---\n"), "", 0)
	var refused *Error
	if !errors.As(err, &refused) {
		t.Fatal(err)
	}
	got := findings(refused.Issues)
	for _, want := range []string{"attachments", "tags"} {
		if !slices.Contains(got, finding{bookmsg.FrontmatterFieldShape, true, want}) {
			t.Errorf("no issue on %s in %+v", want, refused.Issues)
		}
	}
}

// The parser's own text is shown beside the path, so it doesn't repeat it.
func TestParserTextLeavesOutThePath(t *testing.T) {
	for path, body := range map[string]string{
		"journals/x.md": "---\nlines: [\n---\n",
		"assets/x.md":   "---\nname: [\n---\n",
		"filings/x.md":  "---\nfiling: [\n---\n",
		book.FileBook:   "name: [\n",
		book.FileChart:  "accounts: [\n",
	} {
		_, err := ValidatePath(path, []byte(body), "", 0)
		var refused *Error
		if !errors.As(err, &refused) || len(refused.Issues) != 1 || !strings.HasPrefix(refused.Issues[0].Message, "yaml: ") {
			t.Errorf("%s: %v", path, err)
		}
	}
}
