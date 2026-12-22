package bookedit

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
)

const approvalSource = "---\nschema_version: 1\ndate: 2026-10-23\nstatus: draft # Keep the review note.\nunknown: {integer: 9007199254740993, null_value: null}\ncalculation_source: {overlay: 'book:old', params: {rate: 0.25}}\nlines:\n  - account: Assets:Fund\n    debit: 1234\n    quantity: 2\n    unit: FUND\n    lot: {source: original}\n  - {account: Assets:Cash, credit: 1234}\nviews:\n  - view: tax\n    custom: {evidence: original}\n---\n\nEvidence **and comments** remain.\n"

func TestApprovalPreservesEveryNonStatusSourceValue(t *testing.T) {
	updated, err := ApproveJournalSource("journals/2026-10/item.md", []byte(approvalSource), book.HashBytes([]byte(approvalSource)))
	if err != nil {
		t.Fatal(err)
	}
	decode := func(raw []byte) (map[string]any, string) {
		fm, body, err := booktext.SplitFrontmatter(raw)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err = yaml.Unmarshal(fm, &m); err != nil {
			t.Fatal(err)
		}
		return m, string(body)
	}
	before, body := decode([]byte(approvalSource))
	after, afterBody := decode(updated)
	if after["status"] != "posted" {
		t.Fatal(after)
	}
	delete(before, "status")
	delete(after, "status")
	if !reflect.DeepEqual(before, after) || body != afterBody || !strings.Contains(string(updated), "# Keep the review note.") {
		t.Fatalf("approval changed non-status content:\n%s", updated)
	}
	if !strings.Contains(string(updated), "9007199254740993") {
		t.Fatal("approval rounded an extension integer")
	}
}

func TestApprovalRejectsStaleAndNonDraftSources(t *testing.T) {
	for _, source := range []string{strings.Replace(approvalSource, "status: draft", "status: posted", 1), strings.Replace(approvalSource, "status: draft", "status: closed", 1), strings.Replace(approvalSource, "custom: {evidence: original}", "status: draft", 1)} {
		if _, err := ApproveJournalSource("journals/2026-10/item.md", []byte(source), book.HashBytes([]byte(source))); err == nil {
			t.Fatal("invalid lifecycle source accepted")
		}
	}
	if _, err := ApproveJournalSource("journals/2026-10/item.md", []byte(approvalSource), "sha256:stale"); err == nil {
		t.Fatal("stale review accepted")
	}
}
