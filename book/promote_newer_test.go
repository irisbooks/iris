package book

import (
	"errors"
	"testing"

	"github.com/irisbooks/iris/book/bookmsg"
)

// A newer iris may have given an entry meaning this one can't check, so it
// isn't posted here.
func TestPromoteRefusesAnEntryANewerIrisWrote(t *testing.T) {
	j := Journal{SchemaVersion: SchemaVersion + 1, Status: StatusDraft, Lines: []JournalLine{{Account: "Assets:Cash", Debit: 1}, {Account: "Income:Sales", Credit: 1}}}
	err := PromoteToPosted(&j)
	var refused *PromoteError
	if !errors.As(err, &refused) || refused.Code != bookmsg.SchemaVersionFuture || j.Status != StatusDraft {
		t.Fatal("posted an entry from a newer iris", err, j.Status)
	}
}

// Balanced only because both amounts are written backwards.
func TestPromoteRefusesANegativeAmount(t *testing.T) {
	j := Journal{SchemaVersion: SchemaVersion, Status: StatusDraft, Lines: []JournalLine{{Account: "Assets:Cash", Debit: -1}, {Account: "Income:Sales", Credit: -1}}}
	err := PromoteToPosted(&j)
	var refused *PromoteError
	if !errors.As(err, &refused) || refused.Code != bookmsg.LineNegative || refused.Field != "lines[0].debit" || j.Status != StatusDraft {
		t.Fatal("posted a negative amount", err, j.Status)
	}
}
