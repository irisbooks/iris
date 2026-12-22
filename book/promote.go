package book

import (
	"fmt"

	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/money"
)

// PromoteError is a PromoteToPosted refusal carrying a catalog message
// code, so the caller can render it in the book's language — the same
// text `iris validate` shows for the same problem.
type PromoteError struct {
	Field string // frontmatter selector the message is about: "status", "lines", "lines[2]"
	Code  bookmsg.Code
	Args  map[string]any
}

// Localize renders the refusal in lang ("en" | "ja") as "field: message",
// the shape `iris validate` prints.
func (e *PromoteError) Localize(lang string) string {
	return e.Field + ": " + bookmsg.Format(e.Code, e.Args, lang)
}

func (e *PromoteError) Error() string { return e.Localize("en") }

// PromoteToPosted is the "mark this journal as posted" helper behind the
// local page's Post button and the remote connector's posting checks, so the
// contract — "you can't post an unbalanced or empty journal" — lives in one
// place. Sync and `iris validate` check the same for any posted file.
//
// The function is a no-op when the journal is already posted, so
// callers can blanket-promote a batch without first filtering. A
// journal in a sealed fiscal year is refused by the caller (the seal
// lives on the server, not in journal frontmatter).
//
// Validation gates:
//   - status must currently be draft (not posted: see
//     above; any other value rejected as malformed)
//   - schema_version must be one this iris reads: a newer iris may have
//     given the entry meaning this one can't check
//   - lines must not be empty
//   - every line must carry exactly one non-zero amount on the side
//     marked by line.Side (debit or credit, never both)
//   - sum of debit amounts must equal sum of credit amounts
//
// A refusal is a *PromoteError. On success, j.Status is set to
// StatusPosted. On failure, j is left untouched so the caller can
// surface the error without having to undo a partial write.
func PromoteToPosted(j *Journal) error {
	if j == nil {
		return fmt.Errorf("promote: nil journal")
	}
	switch j.Status {
	case StatusPosted:
		return nil
	case StatusDraft:
		// fall through to validation
	default:
		return &PromoteError{Field: "status", Code: bookmsg.StatusInvalid, Args: map[string]any{"got": fmt.Sprintf("%q", j.Status)}}
	}
	if j.SchemaVersion > SchemaVersion {
		return &PromoteError{Field: "schema_version", Code: bookmsg.SchemaVersionFuture, Args: map[string]any{"got": j.SchemaVersion, "max": SchemaVersion}}
	}
	if len(j.Lines) == 0 {
		return &PromoteError{Field: "lines", Code: bookmsg.JournalLinesRequired}
	}
	for i, line := range j.Lines {
		hasDebit := line.Debit != 0
		hasCredit := line.Credit != 0
		if hasDebit && hasCredit {
			return &PromoteError{Field: fmt.Sprintf("lines[%d]", i), Code: bookmsg.LineBothSides}
		}
		if !hasDebit && !hasCredit {
			return &PromoteError{Field: fmt.Sprintf("lines[%d]", i), Code: bookmsg.LineNoSide}
		}
		if line.Debit < 0 {
			return &PromoteError{Field: fmt.Sprintf("lines[%d].debit", i), Code: bookmsg.LineNegative}
		}
		if line.Credit < 0 {
			return &PromoteError{Field: fmt.Sprintf("lines[%d].credit", i), Code: bookmsg.LineNegative}
		}
	}
	if code, args := Imbalance(j.Lines); code != "" {
		return &PromoteError{Field: "lines", Code: code, Args: args}
	}
	j.Status = StatusPosted
	return nil
}

// Imbalance checks that lines balance: the same total on each side. It returns
// the message that says they don't, or that their amounts are too large to add
// up, and "" when they do.
func Imbalance(lines []JournalLine) (bookmsg.Code, map[string]any) {
	var debits, credits int64
	for _, line := range lines {
		var overDebit, overCredit error
		debits, overDebit = money.Add(debits, line.Debit)
		credits, overCredit = money.Add(credits, line.Credit)
		if overDebit != nil || overCredit != nil {
			return bookmsg.AmountsTooLarge, nil
		}
	}
	if debits == credits {
		return "", nil
	}
	diff, err := money.Sub(debits, credits)
	if err != nil {
		return bookmsg.AmountsTooLarge, nil
	}
	return bookmsg.LineImbalance, map[string]any{"debits": debits, "credits": credits, "diff": diff}
}
