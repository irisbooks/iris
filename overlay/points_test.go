package overlay

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/irisbooks/iris/accounting/autocomplete"
	"github.com/irisbooks/iris/book"
)

func preparationFixture(t *testing.T) (*Overlay, *Overlay, autocomplete.Input) {
	t.Helper()
	fsys := os.DirFS("testdata/preparation")
	policy, err := Load(fsys, "tax-policy")
	if err != nil {
		t.Fatal(err)
	}
	provider, err := Load(fsys, "platform-import")
	if err != nil {
		t.Fatal(err)
	}
	cfg := book.Config{SchemaVersion: 1, BookID: "fixture", Region: "JP", Currency: "JPY", FiscalYear: 2026, FiscalStartMonth: 1, Units: []book.UnitDef{{Symbol: "ITEM", Scale: 0}}, Extra: map[string]any{"consumption_tax": map[string]any{"status": "taxable", "accounting": "tax_included", "method": "general"}}}
	raw, err := os.ReadFile("testdata/preparation/journal.md")
	if err != nil {
		t.Fatal(err)
	}
	j, err := book.ParseJournalBytes("journals/2026-10/invoice.md", raw, 0, cfg.UnitTable())
	if err != nil {
		t.Fatal(err)
	}
	chart := book.ChartOfAccounts{Accounts: []book.Account{{Path: "Assets:Equipment", Type: book.AccountAsset}, {Path: "Assets:Cash", Type: book.AccountAsset}}}
	return policy, provider, autocomplete.Input{Config: cfg, Chart: chart, Journal: j}
}

func TestTypedPreparationConsumesCheckedEarlierStageAndKeepsHelpersPrivate(t *testing.T) {
	policy, provider, in := preparationFixture(t)
	o, err := Compose("JP", []*Overlay{provider, Embedded()["journal-balance"], policy}, nil)
	if err != nil {
		t.Fatal(err)
	}
	before := clonePreparationJournal(in.Journal)
	if issues := o.ValidateJournal(in.Config, in.Journal, in.Journal.FilePath); len(issues) == 0 {
		t.Fatal("raw candidate should require recorded fields")
	}
	if proposals, warnings := o.DeriveJournal(in.Config, in.Journal, in.Journal.FilePath); len(proposals) != 0 || len(warnings) != 0 {
		t.Fatal("validation dispatched staged preparation", proposals, warnings)
	}
	got, err := o.PrepareJournal(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Plan) != 2 || got.Plan[0].Stage != "classify" || got.Plan[1].Stage != "calculate" || got.Plan[0].Provider != "platform-import.invoice-category" || got.Plan[1].Provider != "tax-policy.included-amount" {
		t.Fatal("wrong checked plan", got.Plan)
	}
	tax := got.Journal.Lines[0].Extra["tax"].(map[string]any)
	if tax["category"] != "taxable_purchase" || tax["amount"] != int64(100) {
		t.Fatal("private consumer arithmetic did not consume producer classification", tax)
	}
	if got.Trace[2].Inputs["line.tax.category"] != "taxable_purchase" || got.Trace[2].Value != int64(100) {
		t.Fatal("trace does not show consumed stage data", got.Trace)
	}
	if !reflect.DeepEqual(in.Journal, before) || got.Journal.Lines[0].Debit != 1100 || got.Journal.Lines[0].Quantity != 1 || got.Journal.Lines[0].Lot != "invoice-42" {
		t.Fatal("preparation mutated source facts")
	}
	if issues := o.ValidateJournal(in.Config, got.Journal, in.Journal.FilePath); len(issues) != 0 {
		t.Fatal("prepared candidate invalid", issues)
	}
	reversed, err := Compose("JP", []*Overlay{policy, provider, Embedded()["journal-balance"]}, nil)
	if err != nil {
		t.Fatal(err)
	}
	again, err := reversed.PrepareJournal(in)
	if err != nil || !reflect.DeepEqual(got, again) {
		t.Fatal("package order changes checked preparation", err)
	}
	in.Journal.Status = book.StatusPosted
	posted, err := o.PrepareJournal(in)
	if err != nil || !reflect.DeepEqual(posted, got) {
		t.Fatal("workflow status changed proposal", err)
	}
	completed, err := o.AutocompleteJournal(in)
	if err != nil || completed.Result.Journal.Lines[0].Extra["tax"].(map[string]any)["amount"] != int64(100) {
		t.Fatal("completion did not use explicit preparation", err)
	}
}

func TestPreparationRejectsMissingIncompatibleCompetingAndCyclicPlans(t *testing.T) {
	policy, provider, _ := preparationFixture(t)
	if _, err := Compose("JP", []*Overlay{policy}, nil); err == nil || !strings.Contains(err.Error(), "no provider") {
		t.Fatal("required point silently missing", err)
	}
	changed := *provider
	bad := *provider.Derivations[0]
	bad.PointVersion = 2
	changed.Derivations = []*Derivation{&bad}
	if _, err := Compose("JP", []*Overlay{policy, &changed}, nil); err == nil || !strings.Contains(err.Error(), "incompatible") {
		t.Fatal("wrong interface accepted", err)
	}
	changed = *provider
	second := *provider.Derivations[0]
	second.ID = "platform-import.second"
	changed.Derivations = append(append([]*Derivation{}, provider.Derivations...), &second)
	if _, err := Compose("JP", []*Overlay{policy, &changed}, nil); err == nil || !strings.Contains(err.Error(), "competing") {
		t.Fatal("provider enumeration selected a winner", err)
	}
	changed = *provider
	changed.RequiresOverlays = nil
	if _, err := Compose("JP", []*Overlay{policy, &changed}, nil); err == nil || !strings.Contains(err.Error(), "dependency") {
		t.Fatal("provider omitted compatible owner dependency", err)
	}
	changedPolicy := *policy
	first := *policy.Points[0]
	first.After = []string{policy.Points[1].ID}
	changedPolicy.Points = []*PreparationPoint{&first, policy.Points[1]}
	if _, err := Compose("JP", []*Overlay{&changedPolicy, provider}, nil); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatal("point cycle accepted", err)
	}
	secondPoint := *policy.Points[1]
	secondPoint.After = nil
	changedPolicy.Points = []*PreparationPoint{policy.Points[0], &secondPoint}
	if _, err := Compose("JP", []*Overlay{&changedPolicy, provider}, nil); err == nil || !strings.Contains(err.Error(), "must declare after") {
		t.Fatal("hidden dataflow accepted", err)
	}
	changedPolicy = *policy
	changedPolicy.Fields = append([]Field(nil), policy.Fields...)
	for i := range changedPolicy.Fields {
		if changedPolicy.Fields[i].Path == "line.tax.rate" {
			changedPolicy.Fields[i].Owner = provider.ID
		}
	}
	if _, err := Compose("JP", []*Overlay{&changedPolicy, provider}, nil); err == nil || !strings.Contains(err.Error(), "owner's schema") {
		t.Fatal("point acquired an undeclared schema dependency", err)
	}
}

func TestPreparationPreservesRecordedFactsAndReportsUnsupportedInputs(t *testing.T) {
	policy, provider, in := preparationFixture(t)
	o, err := Compose("JP", []*Overlay{policy, provider}, nil)
	if err != nil {
		t.Fatal(err)
	}
	in.Journal.Lines[0].Extra["tax"].(map[string]any)["amount"] = 101
	if _, err := o.PrepareJournal(in); err == nil || !strings.Contains(err.Error(), "refuses to replace") {
		t.Fatal("recorded value overwritten", err)
	}
	delete(in.Journal.Lines[0].Extra["tax"].(map[string]any), "amount")
	in.Journal.Lines[0].Extra["source_tax_code"] = "unconfirmed"
	if _, err := o.PrepareJournal(in); err == nil || !strings.Contains(err.Error(), "enum") {
		t.Fatal("unconfirmed source treatment invented", err)
	}
	in.Journal.Lines[0].Extra["source_tax_code"] = strings.Repeat("x", 4097)
	if _, err := o.PrepareJournal(in); err == nil || !strings.Contains(err.Error(), "4096") {
		t.Fatal("unbounded input accepted", err)
	}
	in.Journal.Lines = make([]book.JournalLine, PreparationLineLimit+1)
	if _, err := o.PrepareJournal(in); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatal("unbounded stage execution accepted", err)
	}
}

func TestPreparationExplicitFallbackAndHelperSubset(t *testing.T) {
	policy, provider, in := preparationFixture(t)
	optional := *policy
	point := *policy.Points[0]
	point.Required = false
	point.Fallback = "recorded"
	optional.Points = []*PreparationPoint{&point, policy.Points[1]}
	fallback, err := Compose("JP", []*Overlay{&optional}, nil)
	if err != nil {
		t.Fatal("declared recorded fallback refused", err)
	}
	in.Journal.Lines[0].Extra["tax"].(map[string]any)["category"] = "taxable_purchase"
	result, err := fallback.PrepareJournal(in)
	if err != nil || result.Trace[0].Outcome != "preserve recorded field (explicit fallback)" {
		t.Fatal("recorded fallback silently selected another provider", err)
	}
	base, err := baseEnv()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := (exprCompiler{}).point(base, "hidden()"); err == nil {
		t.Fatal("unknown private helper accepted")
	}
	loop := mini("", "functions:\n- name: hidden\n  params: []\n  returns: bool\n  expr: '[1,2,3].exists(x, x > 0)'\n")
	loaded, err := Load(loop, "t")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := loaded.compiler("published").point(loaded.env, "hidden()"); err == nil || !strings.Contains(err.Error(), "comprehensions") {
		t.Fatal("helper hid an iterative field program", err)
	}
	// Ordinary validation does not invoke point preparation or rewrite the file.
	o, err := Compose("JP", []*Overlay{policy, provider}, nil)
	if err != nil {
		t.Fatal(err)
	}
	before := clonePreparationJournal(in.Journal)
	_ = o.ValidateJournal(in.Config, in.Journal, in.Journal.FilePath)
	if !reflect.DeepEqual(before, in.Journal) {
		t.Fatal("validation changed the candidate")
	}
}
