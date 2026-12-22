package autocomplete

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/bykey"
)

// postingReason reads the optional reason a proposal gives for one figure: one
// short line per language, English required. It is shown, never written.
func postingReason(entry map[string]any) (map[string]string, int, error) {
	raw, ok := entry["reason"]
	if !ok {
		return nil, 0, nil
	}
	texts, ok := raw.(map[string]any)
	if !ok || len(texts) == 0 || len(texts) > 8 {
		return nil, 1, fmt.Errorf("posting reason must map up to 8 languages to text")
	}
	out := make(map[string]string, len(texts))
	for language, value := range bykey.All(texts) {
		text, ok := value.(string)
		if !ok || language == "" || utf8.RuneCountInString(text) > 120 || strings.ContainsAny(text, "\n\r") {
			return nil, 1, fmt.Errorf("posting reason in %q must be one line of at most 120 characters", language)
		}
		out[language] = text
	}
	if strings.TrimSpace(out["en"]) == "" {
		return nil, 1, fmt.Errorf("posting reason needs English text")
	}
	return out, 1, nil
}

// completePostings checks a layer's coordinated amount proposal. It cannot
// change recorded amounts, accounts, quantities, evidence or lifecycle state.
// Hosts still own revision/lock checks and apply; this function performs no I/O.
func completePostings(in Input, params map[string]any) (Result, error) {
	out := Result{Journal: in.Journal}
	if len(in.Journal.Lines) > 256 {
		return out, fmt.Errorf("posting proposal exceeds 256 lines")
	}
	for _, line := range in.Journal.Lines {
		if line.Debit < 0 || line.Credit < 0 || line.Debit > 0 && line.Credit > 0 {
			return out, fmt.Errorf("recorded posting amounts must be nonnegative and use one side")
		}
	}
	out.Journal.Lines = append([]book.JournalLine(nil), in.Journal.Lines...)
	for key := range bykey.All(params) {
		if key != "amounts" && key != "append" {
			return out, fmt.Errorf("unknown postings parameter %s", key)
		}
	}
	amounts, ok := params["amounts"].([]any)
	if !ok || len(amounts) > 256 {
		return out, fmt.Errorf("postings requires at most 256 amount proposals")
	}
	seen := map[int64]bool{}
	reasons := map[int]map[string]string{}
	for _, raw := range amounts {
		patch, ok := raw.(map[string]any)
		if !ok {
			return out, fmt.Errorf("posting amount requires line, side and amount")
		}
		reason, extra, err := postingReason(patch)
		if err != nil {
			return out, err
		}
		if len(patch) != 3+extra {
			return out, fmt.Errorf("posting amount requires line, side and amount")
		}
		index, ok := patch["line"].(int64)
		if !ok || index < 0 || index >= int64(len(out.Journal.Lines)) || seen[index] {
			return out, fmt.Errorf("posting line must be a unique existing index")
		}
		seen[index] = true
		amount, ok := patch["amount"].(int64)
		side, sideOK := patch["side"].(string)
		if !ok || amount <= 0 || !sideOK || side != string(book.SideDebit) && side != string(book.SideCredit) {
			return out, fmt.Errorf("posting requires a positive exact integer and debit/credit side")
		}
		line := &out.Journal.Lines[index]
		if line.Side != "" && string(line.Side) != side || line.Debit > 0 && (side != string(book.SideDebit) || line.Debit != amount) || line.Credit > 0 && (side != string(book.SideCredit) || line.Credit != amount) {
			return out, fmt.Errorf("posting proposal conflicts with a recorded amount or side")
		}
		line.Side = book.Side(side)
		if line.Side == book.SideDebit {
			line.Debit = amount
		} else {
			line.Credit = amount
		}
		if reason != nil {
			reasons[int(index)] = reason
		}
	}
	if raw, exists := params["append"]; exists {
		lines, ok := raw.([]any)
		if !ok || len(lines)+len(out.Journal.Lines) > 256 {
			return out, fmt.Errorf("posting proposal exceeds 256 lines")
		}
		for _, raw := range lines {
			line, ok := raw.(map[string]any)
			if !ok {
				return out, fmt.Errorf("appended posting requires account, side and amount")
			}
			reason, extra, err := postingReason(line)
			if err != nil {
				return out, err
			}
			if len(line) != 3+extra {
				return out, fmt.Errorf("appended posting requires account, side and amount")
			}
			account, accountOK := line["account"].(string)
			side, sideOK := line["side"].(string)
			amount, amountOK := line["amount"].(int64)
			if !accountOK || account == "" || !amountOK || amount <= 0 || !sideOK || side != string(book.SideDebit) && side != string(book.SideCredit) {
				return out, fmt.Errorf("invalid appended posting")
			}
			posting := book.JournalLine{Account: account, Side: book.Side(side)}
			if posting.Side == book.SideDebit {
				posting.Debit = amount
			} else {
				posting.Credit = amount
			}
			if reason != nil {
				reasons[len(out.Journal.Lines)] = reason
			}
			out.Journal.Lines = append(out.Journal.Lines, posting)
		}
	}
	if len(reasons) > 0 {
		out.Reasons = reasons
	}
	// A proposal may fill both sides, but cannot leave a partial or unbalanced
	// result. Call's universal journal validation also checks account/unit facts.
	var err error
	out.Journal, out.Balanced, err = balance(out.Journal)
	return out, err
}
