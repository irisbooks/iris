package overlay

import (
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
	"github.com/irisbooks/iris/overlays"
	"gopkg.in/yaml.v3"
)

func TestInitialCatalogTasksCompose(t *testing.T) {
	pins := functionalCatalogPins()
	cfg := book.Config{Region: "JP", Currency: "JPY", Scale: 0, FiscalStartMonth: 1, Overlays: pins}
	src := composedSource{}
	for _, pin := range pins {
		part, err := EmbeddedVersion(pin)
		if err != nil {
			t.Fatal(err)
		}
		src[pin] = part
	}
	o, issues, err := ResolveChecked(cfg, src)
	if err != nil || len(issues) != 0 || o == nil || len(o.Tasks) != 7 {
		t.Fatal("catalog composition", issues, err)
	}
	overview := BuildContext(ContextInput{Config: cfg, Overlay: o})
	raw, _ := jsonx.Marshal(overview)
	if words := len(strings.Fields(string(raw))); words > 400 {
		t.Fatalf("overview reading budget: %d words", words)
	}
	for _, task := range o.Tasks {
		context := BuildContext(ContextInput{Config: cfg, Overlay: o, Task: task.ID})
		raw, _ := jsonx.Marshal(context)
		if context.Task == nil || context.Task.Provider == "" || len(strings.Fields(string(raw))) > 800 {
			t.Fatalf("task unavailable or unbounded: %s: %s", task.ID, raw)
		}
		for _, ref := range task.Examples {
			if _, err := o.ReadTaskExample(task.ID, ref); err != nil {
				t.Fatal(task.ID, ref, err)
			}
		}
	}
	for _, pin := range pins[2:] {
		if _, issues, err := ResolveChecked(book.Config{Region: "JP", Overlays: functionalDependencies(pin)}, src); err != nil || len(issues) != 0 {
			t.Fatal("independent activation failed", pin, issues, err)
		}
		if _, _, err := ResolveChecked(book.Config{Region: "US", Overlays: []string{pin}}, src); err == nil {
			t.Fatal("JP package accepted for US", pin)
		}
	}
}

func TestCatalogContainsOnlyFunctionalPackages(t *testing.T) {
	// Checked by package ID: vendoring a new version of a curated package needs
	// no edit here, while adding or retiring a package is a deliberate one.
	ids := []string{"inventory-disposal", "journal-balance", "jp-declining-balance", "jp-foreign-currency", "jp-rsu",
		"jp-securities-basis", "jp-small-asset-deduction", "jp-tax-amount", "jp-tax-classification", "jp-tax-filing"}
	embedded := EmbeddedPins()
	for _, pin := range embedded {
		if id, _ := ParsePin(pin); !slices.Contains(ids, id) {
			t.Fatal("embedded catalog includes a retired package", pin)
		}
	}
	for _, pin := range functionalCatalogPins() {
		if !slices.Contains(embedded, pin) {
			t.Fatal("the first catalog's versions stay embedded for replay", pin)
		}
	}
	for _, line := range strings.Split(overlays.Lock, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		if id, _ := ParsePin(fields[0]); !slices.Contains(ids, id) {
			t.Fatal("trust catalog includes a retired package", fields[0])
		}
	}
	for _, pin := range []string{"default@2026.10.1", "default@2026.10.2", "jp@2026.09.1", "jp-consumption-tax@2026.10.1", "jp-fixed-assets@2026.10.1"} {
		if o, err := EmbeddedVersion(pin); err != nil || o != nil {
			t.Fatal("retired package remains installable from the binary", pin, err)
		}
	}
}

func TestCatalogContextInspectsBookAndJournalWithoutInferringTaxStatus(t *testing.T) {
	o := Embedded()["jp-tax-classification"]
	cfg := book.Config{Region: "JP", Currency: "JPY", FiscalStartMonth: 1, Overlays: []string{o.Pin()}}
	c := BuildContext(ContextInput{Config: cfg, Overlay: o, Task: "jp-tax-classification.classify"})
	for _, f := range c.Task.Fields {
		if f.Path == "book.consumption_tax" && (f.Present == nil || *f.Present) {
			t.Fatal("missing status was inferred", f)
		}
	}
	var j book.Journal
	raw := []byte("date: 2026-10-01\nlines:\n- {account: Expenses:Supplies, debit: 11000, tax: {category: taxable_purchase, rate: '10', invoice: true}}\n- {account: Assets:Bank, credit: 11000}\n")
	if err := yaml.Unmarshal(raw, &j); err != nil {
		t.Fatal(err)
	}
	j.FilePath = "journals/2026-10/purchase.md"
	c = BuildContext(ContextInput{Config: cfg, Overlay: o, Task: "jp-tax-classification.classify", Journal: &j})
	found := false
	for _, d := range c.Diagnostics {
		if d.Code == "tax.status-required" && len(d.References) > 0 {
			found = true
		}
	}
	if !found {
		t.Fatal("missing explicit status did not produce task navigation", c.Diagnostics)
	}
	cfg.Extra = map[string]any{"consumption_tax": map[string]any{"status": "taxable", "method": "general", "accounting": "tax_included"}}
	c = BuildContext(ContextInput{Config: cfg, Overlay: o, Task: "jp-tax-classification.classify", Journal: &j})
	if !strings.Contains(c.Task.Applicability, "journal inspected") {
		t.Fatal(c.Task)
	}
	for _, d := range c.Diagnostics {
		if strings.HasPrefix(d.Code, "tax.") {
			t.Fatal("valid tax block rejected", d)
		}
	}
	for _, f := range c.Task.Fields {
		if f.Path == "journal.lines" && (f.Present == nil || !*f.Present || f.Value == nil) {
			t.Fatal("journal values unavailable", f)
		}
	}
}

func TestCatalogEquipmentExampleAlsoRunsNativeCompanionChecks(t *testing.T) {
	o := Embedded()["jp-small-asset-deduction"]
	raw, err := fs.ReadFile(CatalogFS(), o.Pin()+"/tests/equipment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var s suite
	if err := yaml.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	var cfg book.Config
	if err := s.Book.Decode(&cfg); err != nil {
		t.Fatal(err)
	}
	for _, tc := range s.Cases {
		if tc.Name != "native expensed companion error" {
			continue
		}
		var a book.Asset
		if err := tc.Asset.Decode(&a); err != nil {
			t.Fatal(err)
		}
		c := BuildContext(ContextInput{Config: cfg, Overlay: o, Task: "jp-small-asset-deduction.equipment", Asset: &a})
		for _, d := range c.Diagnostics {
			if strings.Contains(d.Field, "useful_life_months") && len(d.References) > 0 {
				return
			}
		}
		t.Fatal("native invalid companion accepted", c.Diagnostics)
	}
	t.Fatal("native companion example missing")
}

func TestJournalTaskContextOmitsOversizedValuesExplicitly(t *testing.T) {
	o := Embedded()["journal-balance"]
	j := book.Journal{Lines: []book.JournalLine{{Account: "Assets:Bank", Debit: 100, Memo: strings.Repeat("x", 8192)}}}
	c := BuildContext(ContextInput{Config: book.Config{Currency: "JPY"}, Overlay: o, Task: "journal-balance.journal", Journal: &j})
	for _, f := range c.Task.Fields {
		if f.Path == "journal.lines" {
			if f.Present == nil || !*f.Present || !f.ValueOmitted || f.Value != nil {
				t.Fatal("oversized journal context was not explicitly bounded", f)
			}
			return
		}
	}
	t.Fatal("journal fields missing")
}

func functionalCatalogPins() []string {
	return []string{"journal-balance@2026.10.1", "inventory-disposal@2026.10.1", "jp-tax-classification@2026.10.1", "jp-tax-amount@2026.10.1", "jp-tax-filing@2026.10.1", "jp-small-asset-deduction@2026.10.1", "jp-declining-balance@2026.10.1"}
}

func functionalDependencies(pin string) []string {
	pins := []string{pin}
	if strings.HasPrefix(pin, "jp-tax-amount@") || strings.HasPrefix(pin, "jp-tax-filing@") {
		pins = append(pins, "jp-tax-classification@2026.10.1")
	}
	return pins
}

func functionalSet(t *testing.T, pins ...string) (*Overlay, book.Config) {
	t.Helper()
	src := composedSource{}
	for _, pin := range functionalCatalogPins() {
		part, err := EmbeddedVersion(pin)
		if err != nil || part == nil {
			t.Fatal(pin, err)
		}
		src[pin] = part
	}
	cfg := book.Config{Region: "JP", Currency: "JPY", FiscalYear: 2026, FiscalStartMonth: 1, Overlays: pins,
		Extra: map[string]any{"consumption_tax": map[string]any{"status": "taxable", "method": "general", "accounting": "tax_excluded"}}}
	o, issues, err := ResolveChecked(cfg, src)
	if err != nil || len(issues) != 0 {
		t.Fatal(issues, err)
	}
	return o, cfg
}

func TestFunctionalCatalogTaxValidationAndProposalsAreIndependent(t *testing.T) {
	classification := "jp-tax-classification@2026.10.1"
	amount := "jp-tax-amount@2026.10.1"
	checks, cfg := functionalSet(t, classification)
	var journal book.Journal
	if err := yaml.Unmarshal([]byte("date: 2026-10-01\nlines:\n- {account: Expenses:Supplies, debit: 10000, tax: {category: taxable_purchase, rate: '10', invoice: true}}\n- {account: Assets:Bank, credit: 10000}\n"), &journal); err != nil {
		t.Fatal(err)
	}
	const rel = "journals/2026-10/purchase.md"
	if proposals, warnings := checks.DeriveJournal(cfg, journal, rel); len(proposals) != 0 || len(warnings) != 0 {
		t.Fatal("classification proposed an amount", proposals, warnings)
	}
	withAmounts, amountCfg := functionalSet(t, classification, amount)
	proposals, warnings := withAmounts.DeriveJournal(amountCfg, journal, rel)
	if len(warnings) != 0 || len(proposals) != 1 || proposals[0].Field != "tax.amount" || fmt.Sprint(proposals[0].Value) != "1000" {
		t.Fatal("amount proposal unavailable", proposals, warnings)
	}
	context := BuildContext(ContextInput{Config: amountCfg, Overlay: withAmounts, Task: "jp-tax-amount.propose", Journal: &journal})
	if context.Task == nil || len(context.Task.Operations) != 1 || context.Task.Operations[0].Kind != "derivation" || context.Task.Operations[0].Provider != amount {
		t.Fatal("proposal source not discoverable", context.Task)
	}
	journal.Lines[0].Extra = map[string]any{"tax": map[string]any{"category": "guessed", "rate": "10"}}
	for _, o := range []*Overlay{checks, withAmounts} {
		found := false
		for _, issue := range o.ValidateJournal(cfg, journal, rel) {
			if string(issue.MsgCode) == "tax.category-unknown" {
				found = true
			}
		}
		if !found {
			t.Fatal("classification checks disappeared with amount switch", o.Pin())
		}
	}
	// Filing requires classification, but it neither enables nor requires amount proposals.
	filing, filingCfg := functionalSet(t, classification, "jp-tax-filing@2026.10.1")
	if len(filing.Derivations) != 0 || len(filing.Recipes) != 2 {
		t.Fatal("filing activated amount proposals", filing)
	}
	if _, err := filing.RunRecipe("jp-tax-filing.shouhizei-general", map[string]any{"scope_confirmed": true, "from": "2026-01-01", "to": "2026-12-31"}, RunContext{Book: filingCfg}); err != nil {
		t.Fatal("filing needed the disabled proposal function", err)
	}
}

func TestFunctionalCatalogMissingDependencyFailsWithoutActivation(t *testing.T) {
	src := composedSource{}
	for _, pin := range functionalCatalogPins() {
		part, err := EmbeddedVersion(pin)
		if err != nil {
			t.Fatal(err)
		}
		src[pin] = part
	}
	for _, pin := range []string{"jp-tax-amount@2026.10.1", "jp-tax-filing@2026.10.1"} {
		if _, issues, err := ResolveChecked(book.Config{Region: "JP", Overlays: []string{pin}}, src); err == nil || len(issues) != 1 || !strings.Contains(err.Error(), "requires pinned overlay jp-tax-classification") {
			t.Fatal("dependency silently activated", pin, issues, err)
		}
	}
	if o, issues, err := ResolveChecked(book.Config{Region: "JP", Overlays: []string{}}, src); o != nil || len(issues) != 0 || err != nil {
		t.Fatal("off gained catalog defaults", o, issues, err)
	}
}

func TestFunctionalCatalogFixedAssetChecksAndCalculationAreIndependent(t *testing.T) {
	checks, _ := functionalSet(t, "jp-small-asset-deduction@2026.10.1")
	if len(checks.Rules) == 0 || len(checks.Recipes) != 0 {
		t.Fatal("deduction checks enabled a schedule recipe")
	}
	calculation, _ := functionalSet(t, "jp-declining-balance@2026.10.1")
	if len(calculation.Rules) != 0 || len(calculation.Recipes) != 1 || len(calculation.Fields) != 0 {
		t.Fatal("schedule calculation enabled deduction policy")
	}
}

func TestFunctionalCatalogCompletionSwitchesAndSpecialistOverride(t *testing.T) {
	balance, _ := functionalSet(t, "journal-balance@2026.10.1")
	inventory, _ := functionalSet(t, "inventory-disposal@2026.10.1")
	in := completionInput()
	if result, err := balance.AutocompleteJournal(in); err != nil || result.Source != balance.Pin() || result.Result.Journal.Lines[1].Credit != 100 {
		t.Fatal(result, err)
	}
	if _, err := inventory.AutocompleteJournal(in); err == nil || !strings.Contains(err.Error(), "no applicable journal completion") {
		t.Fatal("inventory also enabled balancing", err)
	}
	in.Journal.Date.Time = in.Journal.Date.AddDate(0, 1, 0)
	in.Journal.FilePath = "journals/2026-02/sale.md"
	in.Config.Units = []book.UnitDef{{Symbol: "FUND", Scale: 0}}
	in.Config.Extra = map[string]any{"inventory": map[string]any{"params": map[string]any{"gain_account": "Income:Sales"}}}
	in.Chart.Accounts = append(in.Chart.Accounts, book.Account{Path: "Assets:Fund", Type: book.AccountAsset})
	in.Journal.Lines = []book.JournalLine{{Account: "Assets:Cash", Side: book.SideDebit, Debit: 120000}, {Account: "Assets:Fund", Side: book.SideCredit, Quantity: 5, Unit: "FUND"}}
	in.Journals = []book.Journal{{SchemaVersion: 1, FilePath: "journals/2026-01/buy.md", Status: book.StatusPosted, Date: book.Date{Time: in.Journal.Date.AddDate(0, -1, 0)}, Lines: []book.JournalLine{{Account: "Assets:Fund", Side: book.SideDebit, Debit: 100000, Quantity: 10, Unit: "FUND"}, {Account: "Assets:Cash", Side: book.SideCredit, Credit: 100000}}}}
	if _, err := balance.AutocompleteJournal(in); err == nil || !strings.Contains(err.Error(), "no applicable journal completion") {
		t.Fatal("balancing also enabled disposal calculation", err)
	}
	if result, err := inventory.AutocompleteJournal(in); err != nil || result.Source != inventory.Pin() || len(result.Result.Journal.Lines) != 3 || result.Result.Journal.Lines[1].Credit != 50000 || result.Result.Journal.Lines[2].Credit != 70000 {
		t.Fatal("independent disposal failed", result, err)
	}
	special, err := Load(fstest.MapFS{"special/overlay.yaml": {Data: []byte("id: special\nversion: 1\nrequires_bindings: 3\n")}, "special/completions/balance.yaml": {Data: []byte("id: journal.balance\ncall: balance\nwhen: 'true'\ndescription: {en: Specialist completion}\n")}}, "special")
	if err != nil {
		t.Fatal(err)
	}
	for _, parts := range [][]*Overlay{{balance, special}, {special, balance}} {
		combined, err := Compose("JP", parts, nil)
		if err != nil {
			t.Fatal(err)
		}
		if result, err := combined.AutocompleteJournal(completionInput()); err != nil || result.Source != "special@1" || len(combined.Completions) != 1 {
			t.Fatal("function split lost specialist precedence", result, err)
		}
	}
	// A specialist that leaves an entry alone does not take the common
	// completion away from it.
	narrow, err := Load(fstest.MapFS{"narrow/overlay.yaml": {Data: []byte("id: narrow\nversion: 1\nrequires_bindings: 3\n")}, "narrow/completions/balance.yaml": {Data: []byte("id: journal.balance\ncall: balance\nwhen: journal.payee == 'specialist only'\ndescription: {en: Specialist completion}\n")}}, "narrow")
	if err != nil {
		t.Fatal(err)
	}
	for _, parts := range [][]*Overlay{{balance, narrow}, {narrow, balance}} {
		combined, err := Compose("JP", parts, nil)
		if err != nil {
			t.Fatal(err)
		}
		in := completionInput()
		if result, err := combined.AutocompleteJournal(in); err != nil || result.Source != balance.Pin() || result.Result.Journal.Lines[1].Credit != 100 {
			t.Fatal("specialist removed the common completion where it does not apply", result, err)
		}
		in.Journal.Payee = "specialist only"
		if result, err := combined.AutocompleteJournal(in); err != nil || result.Source != "narrow@1" {
			t.Fatal("specialist lost precedence where it applies", result, err)
		}
	}
	if len(balance.Completions) != 1 || balance.Completions[0].fallback != nil {
		t.Fatal("composition changed a shared package")
	}
	common, cfg := functionalSet(t, "journal-balance@2026.10.1", "inventory-disposal@2026.10.1")
	context := BuildContext(ContextInput{Config: cfg, Overlay: common})
	if len(context.CommonCompletions) != 2 {
		t.Fatal("common source identities were combined or lost", context)
	}
}
