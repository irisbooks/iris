package overlay

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"cel.dev/cel-go/common/types"
	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
)

func TestLedgerSnapshotFactsOrderingBoundsAndVersionReplay(t *testing.T) {
	cfg, _ := investmentBook(t)
	journal := investmentJournal(t, cfg, "journals/b.md", "2026-05-01", "\n  - {account: 'Assets:JPY', debit: 100, detail: {approval_status: reviewed, observation: kept}}\n  - {account: 'Income:RSU', credit: 100}\n")
	journal.Status = book.StatusPosted
	journal.Body = "source evidence"
	from, to := types.Timestamp{Time: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}, types.Timestamp{Time: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)}
	run := func(js journalSet) (map[string]any, error) {
		native, err := limitedNative(ledgerSnapshotBinding(js, from, to))
		if err != nil {
			return nil, err
		}
		return native.(map[string]any), nil
	}
	versions := map[string]int{}
	js := journalSet{book: cfg, journals: []book.Journal{journal}, budget: newExecutionBudget(), usedPrimitives: versions}
	first, err := run(js)
	if err != nil || versions["ledger_snapshot_v1"] != 1 {
		t.Fatal(first, err, versions)
	}
	entry := first["entries"].([]any)[0].(map[string]any)
	if _, exists := entry["status"]; exists {
		t.Fatal("lifecycle exposed", entry)
	}
	detail := entry["lines"].([]any)[0].(map[string]any)["detail"].(map[string]any)
	if _, exists := detail["approval_status"]; exists || detail["observation"] != "kept" {
		t.Fatal(detail)
	}
	if journal.Lines[0].Extra["detail"].(map[string]any)["approval_status"] != "reviewed" {
		t.Fatal("source mutated")
	}
	// Lifecycle-only metadata cannot affect a layer calculation or digest.
	journal.Lines[0].Extra["detail"].(map[string]any)["approval_status"] = "other"
	second, err := run(js)
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Fatal(second, err)
	}
	journal.Body = "changed source"
	js.journals = []book.Journal{journal}
	third, err := run(js)
	if err != nil || third["inputs_sha256"] == first["inputs_sha256"] {
		t.Fatal("source change not bound", err)
	}
	a := journal
	a.FilePath = "journals/a.md"
	js.journals = []book.Journal{journal, a}
	ordered, err := run(js)
	if err != nil || ordered["entries"].([]any)[0].(map[string]any)["path"] != a.FilePath {
		t.Fatal(ordered, err)
	}
	for name, mutate := range map[string]func(*journalSet){
		"duplicate source": func(j *journalSet) { j.journals = []book.Journal{journal, journal} },
		"missing version":  func(j *journalSet) { j.primitiveVersions = map[string]int{} },
		"wrong version":    func(j *journalSet) { j.primitiveVersions = map[string]int{"ledger_snapshot_v1": 2} },
		"streaming": func(j *journalSet) {
			j.sums = func([]string, time.Time, time.Time, []map[string]any) (accounting.SumStatement, error) {
				return accounting.SumStatement{}, nil
			}
		},
		"partial selection": func(j *journalSet) { j.selectors = []map[string]any{{"exact": []any{"Assets:JPY"}}} },
		"budget":            func(j *journalSet) { j.budget.limit = 0 },
		"source size":       func(j *journalSet) { j.journals[0].Body = strings.Repeat("x", book.MaxExtraJSONBytes+1) },
		"count":             func(j *journalSet) { j.journals = make([]book.Journal, 4097) },
	} {
		t.Run(name, func(t *testing.T) {
			candidate := journalSet{book: cfg, journals: []book.Journal{journal}, budget: newExecutionBudget()}
			mutate(&candidate)
			if _, err := run(candidate); err == nil {
				t.Fatal("accepted incomplete/unsupported snapshot")
			}
		})
	}
}
