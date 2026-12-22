package overlay

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

func TestEmbeddedFunction(t *testing.T) {
	jp := Embedded()["jp-small-asset-deduction"]
	if jp == nil {
		t.Fatal("no embedded deduction function")
	}
	if jp.Version == "" || len(jp.Rules) == 0 {
		t.Fatalf("jp overlay incomplete: %+v", jp)
	}
	if got := EmbeddedDefaultPin("jp-small-asset-deduction"); got != jp.Pin() {
		t.Errorf("function pin = %q, want %q", got, jp.Pin())
	}
	if got := EmbeddedDefaultPin("missing"); got != "" {
		t.Errorf("unknown function pin = %q, want empty", got)
	}
}

func TestResolve(t *testing.T) {
	for _, cfg := range []book.Config{{Region: "JP"}, {Region: "JP", Overlays: []string{}}, {Region: "US"}} {
		if o, issues := Resolve(cfg); o != nil || len(issues) != 0 {
			t.Fatalf("disabled selection: %v %v", o, issues)
		}
	}
	jp := Embedded()["jp-small-asset-deduction"]
	src := composedSource{jp.Pin(): jp}
	for _, cfg := range []book.Config{{Region: "JP", Overlay: jp.Pin()}, {Region: "JP", Overlays: []string{jp.Pin()}}} {
		o, issues := ResolveFrom(cfg, src)
		if o == nil || o.Pin() != jp.Pin() || len(issues) != 0 {
			t.Fatalf("exact Book selection: %v %v", o, issues)
		}
	}
	for _, pin := range []string{jp.Pin(), "jp@1999.01.1", "xx@1", "jp"} {
		if o, issues := Resolve(book.Config{Region: "JP", Overlay: pin}); o != nil || len(issues) != 1 || issues[0].Severity != "error" {
			t.Fatalf("missing copy %s: %v %v", pin, o, issues)
		}
	}
}

func TestParsePin(t *testing.T) {
	if id, v := ParsePin(" jp@2026.09.1 "); id != "jp" || v != "2026.09.1" {
		t.Errorf("got %q %q", id, v)
	}
	if id, v := ParsePin("jp"); id != "jp" || v != "" {
		t.Errorf("bare id: got %q %q", id, v)
	}
}

// mini builds an in-memory overlay from a rules file body (and optional
// functions file) so loader errors can be pinned without touching the
// published layer.
func mini(rules, functions string) fstest.MapFS {
	m := fstest.MapFS{
		"t/overlay.yaml": {Data: []byte("id: t\nversion: 1\n")},
		"t/rules/r.yaml": {Data: []byte(rules)},
	}
	if functions != "" {
		m["t/functions.yaml"] = &fstest.MapFile{Data: []byte(functions)}
	}
	return m
}

func TestLoad_Errors(t *testing.T) {
	cases := []struct {
		name, rules, functions, want string
	}{
		{"unknown target", "rules:\n- id: a\n  target: bogus\n  assert: 'true'\n  message: {en: x}\n", "", "unknown target"},
		{"missing en", "rules:\n- id: a\n  target: asset\n  assert: 'true'\n  message: {ja: x}\n", "", "message.en is required"},
		{"assert not bool", "rules:\n- id: a\n  target: asset\n  assert: '1'\n  message: {en: x}\n", "", "must be bool"},
		{"when not bool", "rules:\n- id: a\n  target: asset\n  when: asset.name\n  assert: 'true'\n  message: {en: x}\n", "", "must be bool"},
		{"undeclared variable", "rules:\n- id: a\n  target: asset\n  assert: line.debit > 0\n  message: {en: x}\n", "", "undeclared reference"},
		{"duplicate id", "rules:\n- id: a\n  target: asset\n  assert: 'true'\n  message: {en: x}\n- id: a\n  target: line\n  assert: 'true'\n  message: {en: x}\n", "", "duplicate rule id"},
		{"bad severity", "rules:\n- id: a\n  target: asset\n  severity: fatal\n  assert: 'true'\n  message: {en: x}\n", "", "severity"},
		{"function forward reference (no recursion)", "rules:\n- id: a\n  target: asset\n  assert: f(asset)\n  message: {en: x}\n",
			"functions:\n- name: f\n  params: [{name: a, type: map}]\n  returns: bool\n  expr: g(a)\n- name: g\n  params: [{name: a, type: map}]\n  returns: bool\n  expr: 'true'\n", "undeclared reference"},
		{"function returns wrong type", "rules:\n- id: a\n  target: asset\n  assert: 'true'\n  message: {en: x}\n",
			"functions:\n- name: f\n  params: [{name: a, type: map}]\n  returns: int\n  expr: \"'s'\"\n", "declared returns int"},
		{"function dotted name", "rules:\n- id: a\n  target: asset\n  assert: x.f(1) >= 0\n  message: {en: x}\n",
			"functions:\n- name: x.f\n  params: [{name: n, type: int}]\n  returns: int\n  expr: n\n", "plain identifier"},
		{"function unknown type", "rules:\n- id: a\n  target: asset\n  assert: 'true'\n  message: {en: x}\n",
			"functions:\n- name: f\n  params: [{name: a, type: blob}]\n  returns: int\n  expr: '1'\n", "unknown type"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Load(mini(c.rules, c.functions), "t")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want containing %q", err, c.want)
			}
		})
	}
}

func TestLoad_RequiresBindingsTooNew(t *testing.T) {
	m := fstest.MapFS{"t/overlay.yaml": {Data: []byte("id: t\nversion: 1\nrequires_bindings: 99\n")}}
	if _, err := Load(m, "t"); err == nil || !strings.Contains(err.Error(), "requires bindings v99") {
		t.Fatalf("err = %v", err)
	}
}

// A rule that cannot be evaluated at runtime (here: a type error only
// visible with real data) is reported as a warning and skipped — it never
// rejects the write.
func TestRuleRuntimeErrorBecomesWarning(t *testing.T) {
	ov, err := Load(mini("rules:\n- id: a\n  target: asset\n  assert: int(asset.name) > 0\n  message: {en: x}\n", ""), "t")
	if err != nil {
		t.Fatal(err)
	}
	got := ov.ValidateAsset(book.Config{}, book.Asset{Name: "abc", FilePath: "assets/x.md"})
	if len(got) != 1 || got[0].Severity != "warning" || got[0].MsgCode != bookmsg.OverlayRuleError {
		t.Fatalf("got %+v", got)
	}
	if !strings.Contains(got[0].Message, "rule a") || got[0].FilePath != "assets/x.md" {
		t.Errorf("warning: %+v", got[0])
	}
}

// let bindings are typed from their expression, and args + messages see them.
func TestLetAndArgs(t *testing.T) {
	rules := `rules:
- id: a
  target: line
  severity: warning
  let:
    total: line.debit + line.credit
    label: "'L' + string(line_index)"
  assert: total < 100
  args: {total: total, label: label, memo: line.memo}
  message: {en: "{{.label}} total {{.total}} ({{.memo}})", ja: "{{.label}} 合計 {{.total}}"}
`
	ov, err := Load(mini(rules, ""), "t")
	if err != nil {
		t.Fatal(err)
	}
	j := book.Journal{Lines: []book.JournalLine{{Account: "a", Debit: 10}, {Account: "b", Credit: 150, Memo: "big"}}}
	got := ov.ValidateJournal(book.Config{}, j, "journals/x.md")
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	if got[0].Severity != "warning" || got[0].Localize("en") != "L1 total 150 (big)" || got[0].Localize("ja") != "L1 合計 150" {
		t.Errorf("got %+v", got[0])
	}
	if got[0].Args["total"] != int64(150) {
		t.Errorf("args: %+v", got[0].Args)
	}
}

// The bindings contract: what an overlay sees for each record.
func TestBindings(t *testing.T) {
	a := bindAsset(book.Asset{Name: "n", Method: book.AssetMethodExpensed, Extra: map[string]any{"toku_rei": "x"}})
	if a["method"] != "expensed" || a["toku_rei"] != "x" || a["acquisition_cost"] != int64(0) {
		t.Errorf("asset: %+v", a)
	}
	if _, ok := a["acquisition_date"]; ok {
		t.Error("zero date must be absent so has() answers 'is it recorded'")
	}
	l := bindLine(book.JournalLine{Account: "a", Credit: 5, Extra: map[string]any{"tax": map[string]any{"rate": 10}}})
	if l["debit"] != int64(0) || l["credit"] != int64(5) || l["tax"].(map[string]any)["rate"] != 10 {
		t.Errorf("line: %+v", l)
	}
	relaxed := false
	b := bindBook(book.Config{Region: "JP", FiscalStartMonth: 4, StrictAccounts: &relaxed, Extra: map[string]any{"consumption_tax": map[string]any{"status": "taxable"}}})
	if b["region"] != "JP" || b["fiscal_start_month"] != 4 || b["strict_accounts"] != false || b["consumption_tax"] == nil {
		t.Errorf("book: %+v", b)
	}
}

// Declared functions run only when inlined into the caller's tracked program.
// A call that bypasses expansion must fail rather than evaluate under a fresh,
// uncharged cost limit.
func TestDeclaredFunctionBindingFailsClosed(t *testing.T) {
	env, err := baseEnv()
	if err != nil {
		t.Fatal(err)
	}
	env, err = declareFunctions(env, []functionSpec{{Name: "f", Params: []paramSpec{{Name: "n", Type: "int"}}, Returns: "int", Expr: "n + 1"}}, exprCompiler{})
	if err != nil {
		t.Fatal(err)
	}
	ast, iss := env.Compile("f(1)")
	if iss != nil && iss.Err() != nil {
		t.Fatal(iss.Err())
	}
	prg, err := env.Program(ast)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := prg.Eval(map[string]any{}); err == nil || !strings.Contains(err.Error(), "not inlined") {
		t.Fatal("unexpanded call evaluated", err)
	}
	_, inlined, err := exprCompiler{helpers: map[string][]functionSpec{"f": {{Name: "f", Params: []paramSpec{{Name: "n", Type: "int"}}, Returns: "int", Expr: "n + 1"}}}}.program(env, "f(1)")
	if err != nil {
		t.Fatal(err)
	}
	if out, _, err := inlined.Eval(map[string]any{}); err != nil || out.Value() != int64(2) {
		t.Fatal("inlined call", out, err)
	}
}
