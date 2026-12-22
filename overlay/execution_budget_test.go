package overlay

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

func TestPrivateComprehensionsShareCallerCostAndLexicalScope(t *testing.T) {
	o, err := Load(mini("", `functions:
- name: scoped
  params: [{name: values, type: list}, {name: item, type: int}, {name: bias, type: int}]
  returns: int
  expr: sum(values.map(item, item + bias)) + item
`), "t")
	if err != nil {
		t.Fatal(err)
	}
	env, err := o.env.Extend(cel.Variable("values", cel.ListType(cel.IntType)))
	if err != nil {
		t.Fatal(err)
	}
	_, program, err := compileWithHelpers(env, "scoped(values, 7, 10)", o.functionExprs)
	if err != nil {
		t.Fatal(err)
	}
	value, details, err := program.Eval(map[string]any{"values": []int64{1, 2}})
	if err != nil || value != types.Int(30) {
		t.Fatal("helper parameter/loop scopes changed", value, err)
	}
	values := make([]int64, 1000)
	_, larger, err := program.Eval(map[string]any{"values": values})
	if err != nil || *larger.ActualCost() < 1000 || *larger.ActualCost() <= *details.ActualCost() {
		t.Fatal("private comprehension work escaped the caller", larger, err)
	}
	budget := newExecutionBudget()
	budget.limit = 100
	if _, err := budget.eval(program, map[string]any{"values": values}); !errors.Is(err, errExecutionLimit) {
		t.Fatal("helper ignored aggregate cost", err)
	}
}

func TestValidationSessionCannotResetBudgetBetweenRecords(t *testing.T) {
	o, err := Load(mini("rules:\n- id: positive\n  target: asset\n  assert: asset.acquisition_cost > 0\n  message: {en: Expected positive cost}\n", ""), "t")
	if err != nil {
		t.Fatal(err)
	}
	checks := NewValidation(o, book.Config{}, nil)
	checks.budget.limit = 10
	var issues []book.Issue
	for index := 0; index < 100; index++ {
		a := book.Asset{AcquisitionCost: 1, FilePath: fmt.Sprintf("assets/%d.md", index)}
		if got := o.ValidateAsset(book.Config{}, a); len(got) != 0 {
			t.Fatal("single record is invalid", got)
		}
		issues = append(issues, checks.ValidateAsset(a)...)
	}
	if !errors.Is(checks.Err(), errExecutionLimit) || len(issues) != 1 || issues[0].Severity != "error" || issues[0].MsgCode != bookmsg.OverlayChecksIncomplete || len(checks.PendingIssues()) != 0 {
		t.Fatal("aggregate exhaustion was skipped/repeated", checks.Err(), issues)
	}
}

func TestValidationSessionOwnsItsConfigurationSnapshot(t *testing.T) {
	o, err := Load(mini("rules:\n- id: snapshot\n  target: asset\n  assert: book.policy.enabled && book.overlays[0] == 't@1'\n  message: {en: Configuration changed}\n", ""), "t")
	if err != nil {
		t.Fatal(err)
	}
	cfg := book.Config{Overlays: []string{"t@1"}, Extra: map[string]any{"policy": map[string]any{"enabled": true}}}
	checks := NewValidation(o, cfg, nil)
	cfg.Extra["policy"].(map[string]any)["enabled"] = false
	cfg.Overlays[0] = "changed@2"
	if issues := checks.ValidateAsset(book.Asset{}); len(issues) != 0 {
		t.Fatal("caller mutation changed a fixed session", issues)
	}
}

func TestInputBudgetChecksTreesBeforeEncodingOrBinding(t *testing.T) {
	cyclic := map[string]any{}
	cyclic["cycle"] = cyclic
	shared := map[string]any{"value": "leaf"}
	for index := 0; index < 30; index++ {
		shared = map[string]any{"left": shared, "right": shared}
	}
	for name, extra := range map[string]map[string]any{
		"cycle": cyclic, "shared expansion": shared,
		"string":     {"value": strings.Repeat("x", book.MaxExtraJSONBytes+1)},
		"collection": {"value": make([]any, 4097)},
	} {
		t.Run(name, func(t *testing.T) {
			checks := NewValidation(nil, book.Config{Extra: extra}, nil)
			if !errors.Is(checks.Err(), errExecutionLimit) || len(checks.PendingIssues()) != 1 {
				t.Fatal("unsafe constructor input was accepted", checks.Err())
			}
			checks = NewValidation(nil, book.Config{}, nil)
			issues := checks.ValidateJournal(book.Journal{Lines: []book.JournalLine{{Extra: extra}}}, "journals/unsafe.md")
			if !errors.Is(checks.Err(), errExecutionLimit) || len(issues) != 1 {
				t.Fatal("unsafe record input reached binding", checks.Err(), issues)
			}
		})
	}
	checks := NewValidation(nil, book.Config{Extra: map[string]any{"date": time.Now(), "strings": []string{"a", "b"}}}, nil)
	if checks.Err() != nil {
		t.Fatal("ordinary typed data was refused", checks.Err())
	}
}

func TestNativeConversionsAndTablesAreBoundedBeforeExpansion(t *testing.T) {
	var shared any = "leaf"
	for index := 0; index < 20; index++ {
		shared = []any{shared, shared}
	}
	if _, err := limitedNative(types.DefaultTypeAdapter.NativeToValue(shared)); !errors.Is(err, errExecutionLimit) {
		t.Fatal("shared CEL containers expanded without a bound", err)
	}
	if _, err := limitedNative(journalSet{journals: []book.Journal{{Status: book.StatusPosted}}}); err == nil {
		t.Fatal("opaque ledger escaped into recipe data")
	}
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"straight_line_table", map[string]any{"periods": int64(1 << 40)}},
		{"declining_table", map[string]any{"periods": int64(1 << 40)}},
		{"flat_table", map[string]any{"basis": int64(1 << 60), "amount_per_row": int64(1)}},
	} {
		if err := newExecutionBudget().table(tc.name, tc.args); !errors.Is(err, errExecutionLimit) {
			t.Fatal("excessive native allocation was accepted", tc.name, err)
		}
	}
	if err := newExecutionBudget().table("flat_table", map[string]any{"basis": int64(100), "amount_per_row": int64(30)}); err != nil {
		t.Fatal(err)
	}
}

func TestNativeLedgerWorkAndGroupsUseTheSameBudget(t *testing.T) {
	budget := newExecutionBudget()
	budget.limit = 2
	js := journalSet{journals: []book.Journal{{Lines: []book.JournalLine{{Account: "Assets:Cash"}}}}, lines: 1, budget: budget}
	value := selectAccountsBinding(js, types.DefaultTypeAdapter.NativeToValue(map[string]any{"exact": []any{"Assets:Cash", "Assets:Bank"}}))
	if !types.IsError(value) || !errors.Is(budget.err, errExecutionLimit) {
		t.Fatal("selector work escaped budget", value, budget.err)
	}
	budget = newExecutionBudget()
	js = journalSet{lines: 1000, budget: budget}
	budget.limit = 2
	value = sumsBinding(js, types.DefaultTypeAdapter.NativeToValue([]string{"account"}), types.Timestamp{Time: time.Unix(0, 0)}, types.Timestamp{Time: time.Unix(0, 0)})
	if !types.IsError(value) || budget.err == nil {
		t.Fatal("sums work escaped budget", value, budget.err)
	}
	journals := []book.Journal{{Status: book.StatusPosted}}
	for index := 0; index < 4097; index++ {
		journals[0].Lines = append(journals[0].Lines, book.JournalLine{Account: fmt.Sprint(index), Debit: 1})
	}
	js = journalSet{journals: journals, lines: 4097, budget: newExecutionBudget()}
	value = sumsBinding(js, types.DefaultTypeAdapter.NativeToValue([]string{"account"}), types.Timestamp{Time: time.Unix(0, 0)}, types.Timestamp{Time: time.Unix(0, 0)})
	if !types.IsError(value) || !strings.Contains(fmt.Sprint(value), "groups budget") {
		t.Fatal("group creation was not bounded", value)
	}
}

func TestOutputExhaustionIsAnErrorAndSubstitutionsAreLiteral(t *testing.T) {
	message, err := render("{{.one}}/{{.two}}", map[string]any{"one": "{{.two}}", "two": "literal"})
	if err != nil || message != "{{.two}}/literal" {
		t.Fatal("message values were recursively interpreted", message, err)
	}
	o, err := Load(mini("rules:\n- id: output\n  target: line\n  assert: 'false'\n  args: {memo: line.memo}\n  message: {en: '{{.memo}}'}\n", ""), "t")
	if err != nil {
		t.Fatal(err)
	}
	issues := o.ValidateJournal(book.Config{}, book.Journal{Lines: []book.JournalLine{{Memo: strings.Repeat("x", 16385)}}}, "journals/large.md")
	if len(issues) != 1 || issues[0].MsgCode != bookmsg.OverlayChecksIncomplete || issues[0].Severity != "error" {
		t.Fatal("output exhaustion passed as skipped warning", issues)
	}
	checks := NewValidation(o, book.Config{}, nil)
	journal := book.Journal{Lines: []book.JournalLine{{Memo: strings.Repeat("x", 8192)}}}
	for index := 0; index < 1000 && checks.Err() == nil; index++ {
		checks.ValidateJournal(journal, "journals/repeated.md")
	}
	if !errors.Is(checks.Err(), errExecutionLimit) || checks.budget.outputBytes <= validationOutputLimit {
		t.Fatal("issue output did not share an aggregate cap", checks.Err(), checks.budget.outputBytes)
	}
}

type budgetTestSource struct {
	o     *Overlay
	reads int
}

func (s *budgetTestSource) Lookup(pin string) (*Overlay, error) {
	s.reads++
	if pin == s.o.Pin() {
		return s.o, nil
	}
	return nil, ErrPinUnavailable
}

func TestValidationCachesPresentAndMissingHistoricalSources(t *testing.T) {
	o, err := Load(fstest.MapFS{"t/overlay.yaml": {Data: []byte("id: t\nversion: 1\n")}}, "t")
	if err != nil {
		t.Fatal(err)
	}
	source := &budgetTestSource{o: o}
	checks := NewValidation(nil, book.Config{}, source)
	for index := 0; index < 10; index++ {
		checks.replay.source.Lookup("t@1")
		checks.replay.source.Lookup("missing@1")
	}
	if source.reads != 2 {
		t.Fatal("historical definitions were loaded repeatedly", source.reads)
	}
	for index := 0; index < 70; index++ {
		checks.replay.source.Lookup(fmt.Sprintf("missing@%d", index))
	}
	if checks.Err() == nil || source.reads != 64 {
		t.Fatal("historical source count was unbounded", checks.Err(), source.reads)
	}
}
