package overlay

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

type composedSource map[string]*Overlay

func (s composedSource) Lookup(pin string) (*Overlay, error) {
	if o := s[pin]; o != nil {
		return o, nil
	}
	return nil, ErrPinUnavailable
}

func demoOverlay(t *testing.T) *Overlay {
	t.Helper()
	o, err := Load(os.DirFS("testdata"), "jp-sales-demo")
	if err != nil {
		t.Fatal(err)
	}
	return o
}
func demoSet(t *testing.T) *Overlay {
	t.Helper()
	demo := demoOverlay(t)
	cfg := book.Config{Region: "JP", Overlays: []string{demo.Pin(), EmbeddedDefaultPin("jp-tax-classification")}}
	o, _, err := ResolveChecked(cfg, composedSource{demo.Pin(): demo, EmbeddedDefaultPin("jp-tax-classification"): Embedded()["jp-tax-classification"]})
	if err != nil {
		t.Fatal(err)
	}
	return o
}
func settings(kind, id string, values map[string]any) map[string]any {
	return map[string]any{"overlay_settings": map[string]any{"jp-sales-demo": map[string]any{kind: map[string]any{id: map[string]any{"params": values}}}}}
}

func TestComposePinsAndPrivateHelpers(t *testing.T) {
	demo := demoOverlay(t)
	base := EmbeddedDefaultPin("jp-tax-classification")
	src := composedSource{demo.Pin(): demo, EmbeddedDefaultPin("jp-tax-classification"): Embedded()["jp-tax-classification"]}
	a, _, err := ResolveChecked(book.Config{Region: "JP", Overlays: []string{demo.Pin(), base}}, src)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := ResolveChecked(book.Config{Region: "JP", Overlays: []string{base, demo.Pin()}}, src)
	if err != nil {
		t.Fatal(err)
	}
	if a.Pin() != b.Pin() || !reflect.DeepEqual(a.Pins(), b.Pins()) || len(a.Rules) != len(b.Rules) {
		t.Fatalf("order affected composition: %s / %s", a.Pin(), b.Pin())
	}
	for _, pins := range [][]string{{demo.Pin()}, {base, base}, {base, "missing@1"}, {"jp"}} {
		if _, issues, err := ResolveChecked(book.Config{Region: "JP", Overlays: pins}, src); err == nil || len(issues) != 1 || issues[0].Severity != "error" {
			t.Fatalf("pins %v: err=%v issues=%v", pins, err, issues)
		}
	}
	if _, _, err := ResolveChecked(book.Config{Region: "US", Overlays: []string{base, demo.Pin()}}, src); err == nil {
		t.Fatal("wrong region accepted")
	}
	if _, _, err := ResolveChecked(book.Config{Region: "JP", Overlay: base, Overlays: []string{base}}, src); err == nil {
		t.Fatal("both pin forms accepted")
	}
	demoCopy := *demo
	demoCopy.RequiresOverlays = map[string][]string{"jp-tax-classification": {"2099.01.1"}}
	if _, err := Compose("JP", []*Overlay{Embedded()["jp-tax-classification"], &demoCopy}, src); err == nil {
		t.Fatal("incompatible dependency accepted")
	}
	for _, id := range []string{"alpha", "beta"} {
		tree := fstest.MapFS{id + "/overlay.yaml": {Data: []byte("id: " + id + "\nversion: 1\n")}, id + "/functions.yaml": {Data: []byte("functions:\n- name: same\n  params: []\n  returns: int\n  expr: '1'\n")}, id + "/recipes/test.yaml": {Data: []byte("id: test\noutput: figures\ndescription: {en: test}\nresult: \"{'value': same()}\"\n")}}
		part, err := Load(tree, id)
		if err != nil {
			t.Fatal(err)
		}
		src[part.Pin()] = part
	}
	o, err := Compose("JP", []*Overlay{src["alpha@1"], src["beta@1"]}, src)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"alpha.test", "beta.test"} {
		res, err := o.RunRecipe(id, nil, RunContext{})
		if err != nil || res.Source.Overlay != strings.Split(id, ".")[0]+"@1" {
			t.Fatalf("private recipe %s: %v %v", id, res, err)
		}
	}
	collision := *demo
	collision.ID = "other"
	collision.RequiresOverlays = nil
	if _, err := Compose("JP", []*Overlay{demo, &collision}, nil); err == nil {
		t.Fatal("published collisions silently overwritten")
	}
}

func TestDemoGoldenSuites(t *testing.T) {
	o := demoOverlay(t)
	results, err := o.Tests(RunContext{})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if !r.Passed() {
			t.Errorf("%s: %v", r.Name, r.Failures)
		}
	}
}

func TestParameterizedRulesDerivationsAndFields(t *testing.T) {
	o := demoSet(t)
	cfg := book.Config{Region: "JP", Extra: settings("rules", "sales.memo-required", map[string]any{"accounts": map[string]any{"contains": "うりあげ"}})}
	j := book.Journal{Lines: []book.JournalLine{{Account: "収益:うりあげ", Credit: 11000}, {Account: "収益:Sales", Credit: 11000}}}
	if err := o.ValidateSettings(cfg); err != nil {
		t.Fatal(err)
	}
	issues := o.ValidateJournal(cfg, j, "journals/x.md")
	if len(issues) != 1 || issues[0].MsgCode != "sales.memo-required" {
		t.Fatalf("configured selection: %+v", issues)
	}
	cfg.Extra = settings("rules", "sales.memo-required", map[string]any{"accounts": map[string]any{"contains": ""}})
	if err := o.ValidateSettings(cfg); err == nil {
		t.Fatal("empty name matcher accepted")
	}
	issues = o.ValidateJournal(cfg, j, "journals/x.md")
	if len(issues) == 0 || issues[0].Severity != "error" {
		t.Fatalf("invalid parameters skipped: %v", issues)
	}
	for _, lang := range []string{"en", "ja"} {
		if got := issues[0].Localize(lang); !strings.Contains(got, "account_selector.contains must be a non-empty string") || !strings.Contains(got, "sales.memo-required") {
			t.Fatalf("parameter diagnostic lost in %s: %s", lang, got)
		}
	}
	cfg.Extra = settings("derivations", "sales.channel", map[string]any{"channel": "bogus"})
	if err := o.ValidateSettings(cfg); err == nil {
		t.Fatal("parameter enum accepted unknown value")
	}
	cfg.Extra = settings("derivations", "sales.channel", map[string]any{"channel": "store"})
	j = book.Journal{Lines: []book.JournalLine{{Account: "収益:Sales", Credit: 11000, Memo: "invoice"}}}
	proposals, issues := o.DeriveJournal(cfg, j, "journals/x.md")
	if len(issues) != 0 || len(proposals) != 1 || proposals[0].Value != "store" {
		t.Fatalf("configured derivation: %v %v", proposals, issues)
	}
	j.Lines[0].Extra = map[string]any{"sales": map[string]any{"channel": "invalid"}}
	issues = o.ValidateJournal(cfg, j, "journals/x.md")
	if len(issues) != 1 || issues[0].MsgCode != "overlay.field-invalid" {
		t.Fatalf("field enum: %v", issues)
	}
	cfg.Extra = settings("rules", "typo", map[string]any{})
	if err := o.ValidateSettings(cfg); err == nil {
		t.Fatal("unknown item accepted")
	}
	cfg.Extra = settings("rules", "sales.memo-required", map[string]any{"typo": true})
	if err := o.ValidateSettings(cfg); err == nil {
		t.Fatal("unknown input accepted")
	}
}

func TestRecipeDefaultsSelectorsAndHistoricalReplay(t *testing.T) {
	o := demoSet(t)
	cfg := book.Config{Region: "JP", Extra: settings("recipes", "monthly-sales", map[string]any{"accounts": map[string]any{"contains": "Sales"}, "from": "2026-09-01", "to": "2026-09-30"})}
	js := []book.Journal{{Date: book.Date{Time: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)}, Status: book.StatusPosted, Lines: []book.JournalLine{{Account: "収益:Sales", Credit: 10000}, {Account: "収益:Sales returns", Debit: 1000}, {Account: "収益:Other", Credit: 123}}}}
	res, err := o.RunRecipe("jp-sales-demo.monthly-sales", nil, RunContext{Book: cfg, Journals: js})
	if err != nil {
		t.Fatal(err)
	}
	if res.Source.Overlay != "jp-sales-demo@2026.10.1" || res.Figures["total_sales"] != int64(9000) {
		t.Fatalf("result/provenance: %+v", res)
	}
	frozen := res.Source.Params["accounts"].(map[string]any)
	if _, ok := frozen["exact"]; !ok {
		t.Fatalf("selector not frozen: %v", frozen)
	}
	// Changing defaults must not affect historical replay, including a setting
	// whose name was not in the historical recipe schema.
	cfg.Extra = settings("recipes", "monthly-sales", map[string]any{"accounts": map[string]any{"exact": []any{"収益:Other"}}, "future_param": true})
	filing := book.Filing{Source: res.Source, Figures: res.Figures}
	if issues := o.ValidateFiling(cfg, filing, "filings/sales.md", js); len(issues) != 0 {
		t.Fatalf("replay used changed defaults: %v", issues)
	}
	js[0].Lines[0].Credit = 10001
	if issues := o.ValidateFiling(cfg, filing, "filings/sales.md", js); len(issues) != 1 || issues[0].MsgCode != bookmsg.OverlayReplayMismatch {
		t.Fatalf("ledger correction not detected: %v", issues)
	}
	// Another package can be removed without relabelling this recipe.
	standalone := withSource(demoOverlay(t), composedSource{"jp-sales-demo@2026.10.1": demoOverlay(t)})
	js[0].Lines[0].Credit = 10000
	if issues := standalone.ValidateFiling(cfg, filing, "filings/sales.md", js); len(issues) != 0 {
		t.Fatalf("unrelated pins invalidated replay: %v", issues)
	}
}

func TestAccountSelectors(t *testing.T) {
	for _, tc := range []struct {
		selector map[string]any
		yes, no  string
	}{{map[string]any{"exact": []any{"収益:Sales"}}, "収益:Sales", "収益:Sales returns"}, {map[string]any{"subtree": "収益:Sales"}, "収益:Sales:Online", "収益:Sales returns"}, {map[string]any{"contains": "うりあげ"}, "収益:うりあげ", "収益:売上"}} {
		s, err := accountSelector(tc.selector)
		if err != nil {
			t.Fatal(err)
		}
		if !matchesAccount(tc.yes, s) || matchesAccount(tc.no, s) {
			t.Fatalf("selection %v", s)
		}
	}
}

// A book override keeps the original package's settings namespace, even when
// another package is the regional primary for the merged CEL environment.
func TestComposedBookOverrideKeepsSettingsOwner(t *testing.T) {
	parent := demoSet(t)
	tree := fstest.MapFS{
		book.DirOverlays + "/overlay.yaml":     {Data: []byte("id: book\nextends: [" + EmbeddedDefaultPin("jp-tax-classification") + ", jp-sales-demo@2026.10.1]\n")},
		book.DirOverlays + "/rules/sales.yaml": {Data: []byte("rules:\n- id: sales.memo-required\n  target: line\n  params:\n  - {name: accounts, type: account_selector, default: {exact: ['収益:Sales']}}\n  when: account_matches(line.account, params.accounts)\n  assert: line.memo != ''\n  message: {en: Override memo requirement}\n")},
	}
	merged, err := LoadBookLayer(tree, book.DirOverlays, parent)
	if err != nil {
		t.Fatal(err)
	}
	cfg := book.Config{Extra: settings("rules", "sales.memo-required", map[string]any{"accounts": map[string]any{"contains": "うりあげ"}})}
	if err := merged.ValidateSettings(cfg); err != nil {
		t.Fatal(err)
	}
	issues := merged.ValidateJournal(cfg, book.Journal{Lines: []book.JournalLine{{Account: "収益:うりあげ"}}}, "journals/x.md")
	if len(issues) != 1 || issues[0].MsgCode != "sales.memo-required" {
		t.Fatalf("override lost package settings: %v", issues)
	}
}

func TestNumericFieldJSONParityAndUnsafePins(t *testing.T) {
	f := Field{Path: "line.custom.count", Target: TargetLine, field: "custom.count", Type: "int", Enum: []FieldChoice{{Value: int64(2)}}}
	for _, value := range []any{int(2), float64(2)} {
		if issue := f.validate(map[string]any{"line": map[string]any{"custom": map[string]any{"count": value}}}, "x"); issue != nil {
			t.Fatal(issue)
		}
	}
	if issue := f.validate(map[string]any{"line": map[string]any{"custom": map[string]any{"count": 2.5}}}, "x"); issue == nil {
		t.Fatal("fractional integer accepted")
	}
	for _, pin := range []string{"jp@../outside", "jp@1/../../outside", "jp@1@2", "jp@1\n", " jp@1", "jp@"} {
		if ValidPin(pin) {
			t.Fatalf("unsafe pin accepted: %q", pin)
		}
		if _, err := Pinned(pin, nil); err == nil {
			t.Fatalf("unsafe pin loaded: %q", pin)
		}
	}
}

func TestPersistentParameterTypesAndRecipeAliases(t *testing.T) {
	o := demoSet(t)
	cfg := book.Config{Extra: settings("recipes", "monthly-sales", map[string]any{"from": 123})}
	if err := o.ValidateSettings(cfg); err == nil {
		t.Fatal("numeric string setting accepted")
	}
	cfg.Extra = settings("recipes", "monthly-sales", map[string]any{"from": "2026-09-01"})
	owner := cfg.Extra["overlay_settings"].(map[string]any)["jp-sales-demo"].(map[string]any)
	recipes := owner["recipes"].(map[string]any)
	recipes["jp-sales-demo.monthly-sales"] = recipes["monthly-sales"]
	if err := o.ValidateSettings(cfg); err == nil {
		t.Fatal("ambiguous recipe default aliases accepted")
	}
	params := []RecipeParam{{Name: "limit", Type: "int", Required: true}, {Name: "enabled", Type: "bool", Required: true}}
	for _, values := range []map[string]any{{"limit": "1junk", "enabled": true}, {"limit": 1, "enabled": "true"}, {"limit": nil, "enabled": true}} {
		if err := validateSettingTypes(params, values); err == nil {
			t.Fatalf("mistyped persistent values accepted: %v", values)
		}
	}
	if err := validateSettingTypes(params, map[string]any{"limit": float64(1), "enabled": true}); err != nil {
		t.Fatal(err)
	}
}

// With several requirements missing, the first by package ID is reported,
// every time.
func TestComposeReportsTheFirstMissingRequirement(t *testing.T) {
	part := &Overlay{ID: "a", Version: "1", RequiresOverlays: map[string][]string{"z": {"1"}, "m": {"1"}, "c": {"1"}, "q": {"1"}}}
	for range 50 {
		_, err := Compose("JP", []*Overlay{part}, composedSource{})
		if err == nil || err.Error() != "a@1 requires pinned overlay c" {
			t.Fatal(err)
		}
	}
}
