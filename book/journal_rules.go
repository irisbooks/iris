package book

import (
	"fmt"

	"github.com/irisbooks/iris/book/bookmsg"
)

// MaxJournalLines is the PUBLISHED line limit of one journal: the number
// users and their LLMs see, in the manual and in the refusal. It is a product
// decision, not a derived one: a four-digit journal is a generator bug, not
// bookkeeping, and a three-digit cap is a number people can hold in their head
// and design around. It must stay well under what the server can commit; see
// txCeilingLines in package validate.
const MaxJournalLines = 999

// JournalIssues is the one set of rules every journal passes, draft or
// posted, wherever it is read: the write boundary, `iris validate`, posting
// and every calculation. All of them are errors. Fields select within the
// frontmatter ("lines[0].debit").
//
// A draft may still be unbalanced, or name accounts the chart doesn't list
// yet. What an entry must also satisfy to count in the books is
// accounting.ValidateJournal, which starts from these.
func JournalIssues(j Journal) []Issue {
	var issues []Issue
	push := func(field string, code bookmsg.Code, args map[string]any) {
		issues = append(issues, FieldIssue(field, code, args))
	}

	if j.Date.IsZero() {
		push("date", bookmsg.JournalDateRequired, nil)
	}
	if !j.Status.IsValid() {
		push("status", bookmsg.StatusInvalid, map[string]any{"got": fmt.Sprintf("%q", j.Status)})
	}
	if len(j.Lines) == 0 {
		push("lines", bookmsg.JournalLinesRequired, nil)
	} else if len(j.Lines) > MaxJournalLines {
		push("lines", bookmsg.JournalLinesTooMany, map[string]any{"max": MaxJournalLines})
	}

	for i, line := range j.Lines {
		field := fmt.Sprintf("lines[%d]", i)
		// A line's side is whichever amount is nonzero, so two nonzero
		// amounts (even with one negative) leave it undefined.
		switch {
		case line.Debit != 0 && line.Credit != 0:
			push(field, bookmsg.LineBothSides, nil)
		case line.Debit == 0 && line.Credit == 0:
			push(field, bookmsg.LineNoSide, nil)
		}
		// A negative amount is the other side written backwards: reports
		// that total each side would count it on the wrong one. A reversal
		// is an entry with the sides swapped.
		if line.Debit < 0 {
			push(field+".debit", bookmsg.LineNegative, nil)
		}
		if line.Credit < 0 {
			push(field+".credit", bookmsg.LineNegative, nil)
		}
		if line.Account == "" {
			push(field+".account", bookmsg.AccountMissing, nil)
		}
	}
	return issues
}
