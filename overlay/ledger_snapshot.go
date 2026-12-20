package overlay

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"

	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/autocomplete"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
)

func completionLedger(in autocomplete.Input, budget *executionBudget) journalSet {
	js := journalSet{book: in.Config, journals: in.Journals, budget: budget}
	for _, journal := range in.Journals {
		js.lines += len(journal.Lines)
		for _, line := range journal.Lines {
			js.inputBytes += 128 + len(line.Account) + len(line.Memo) + len(line.Unit)
		}
	}
	return js
}

// ledger_snapshot_v1 exposes domain facts from a complete, local, posted
// ledger, sorted by date/path. Host lifecycle fields never enter layer inputs.
// Selection and integrity checks are host-owned; the layer owns interpretation.
func ledgerSnapshotBinding(args ...ref.Val) ref.Val {
	js, ok := args[0].(journalSet)
	if !ok || len(js.selectors) != 0 {
		return types.NewErr("ledger_snapshot_v1 requires an unfiltered complete local ledger")
	}
	if err := nativeLedger(js, "ledger_snapshot_v1"); err != nil {
		return types.NewErr("%v", err)
	}
	from, to := args[1].(types.Timestamp).Time, args[2].(types.Timestamp).Time
	start, end := book.FiscalYearRange(js.book.FiscalYear, js.book.FiscalStartMonth)
	if js.book.FiscalYear == 0 || from.Before(start) || !to.Before(end) || to.Before(from) {
		return types.NewErr("ledger snapshot period must be within the Book fiscal year")
	}
	if len(js.journals) > 4096 {
		return types.NewErr("ledger snapshot exceeds 4096 journals")
	}
	ordered := append([]book.Journal(nil), js.journals...)
	sort.Slice(ordered, func(i, j int) bool {
		if !ordered[i].Date.Equal(ordered[j].Date.Time) {
			return ordered[i].Date.Before(ordered[j].Date.Time)
		}
		return ordered[i].FilePath < ordered[j].FilePath
	})
	entries := []any{}
	seen := map[string]bool{}
	for _, journal := range ordered {
		if journal.Status != book.StatusPosted || journal.Date.Before(from) || journal.Date.After(to) {
			continue
		}
		if journal.FilePath == "" || seen[journal.FilePath] {
			return types.NewErr("ledger snapshot requires unique source paths")
		}
		seen[journal.FilePath] = true
		if issues := accounting.ValidateJournal(journal, nil); len(issues) != 0 {
			return types.NewErr("%s: %v", journal.FilePath, issues[0])
		}
		entry := bindJournal(journal)
		entry["path"] = journal.FilePath
		entry["body"] = journal.Body
		attachments := make([]any, 0, len(journal.Attachments))
		for _, a := range journal.Attachments {
			attachments = append(attachments, map[string]any{"path": a.Path, "type": string(a.Type), "locator": a.Locator})
		}
		entry["attachments"] = attachments
		if js.budget != nil {
			if err := js.budget.input(entry); err != nil {
				return types.WrapErr(err)
			}
		}
		entries = append(entries, entry)
	}
	// Hash factual scope and the exact exposed source facts, not live policy
	// settings or workflow authority. This authenticates no attachment contents.
	raw, err := jsonx.Marshal(struct {
		Currency                            string
		Scale, FiscalYear, FiscalStartMonth int
		Units                               []book.UnitDef
		From, To                            string
		Entries                             []any
	}{js.book.Currency, js.book.Scale, js.book.FiscalYear, js.book.FiscalStartMonth, js.book.Units, from.Format("2006-01-02"), to.Format("2006-01-02"), entries})
	if err != nil {
		return types.NewErr("ledger snapshot: %v", err)
	}
	sum := sha256.Sum256(raw)
	return types.DefaultTypeAdapter.NativeToValue(map[string]any{"entries": entries, "inputs_sha256": hex.EncodeToString(sum[:]), "primitive_version": int64(1)})
}
