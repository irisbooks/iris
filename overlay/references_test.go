package overlay

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
)

func referencesFixture(t *testing.T) *Overlay {
	t.Helper()
	o, err := Load(os.DirFS("testdata/references"), "settlement-demo")
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestReferenceFieldsNeedTheirBindingsAndNoEnum(t *testing.T) {
	declare := func(bindings, field string) error {
		_, err := Load(fstest.MapFS{
			"p/overlay.yaml": {Data: []byte("id: p\nversion: 2026.11.1\nrequires_bindings: " + bindings + "\n")},
			"p/fields.yaml":  {Data: []byte("fields:\n  book.p.x:\n" + field)},
		}, "p")
		return err
	}
	if err := declare("7", "    type: account\n    account_types: [income]\n"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ bindings, field, want string }{
		{"6", "    type: accounts\n", "requires_bindings: 7"},
		{"7", "    type: unit\n    enum: [{value: JPY}]\n", "choices from the book"},
		{"7", "    type: string\n    account_types: [asset]\n", "only to account"},
		{"7", "    type: account\n    account_types: [revenue]\n", "unknown account type"},
	} {
		if err := declare(c.bindings, c.field); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v, want %q", c.field, err, c.want)
		}
	}
}

func TestReferenceSettingsNameWhatTheBookDefines(t *testing.T) {
	o := referencesFixture(t)
	chart := &book.ChartOfAccounts{Accounts: []book.Account{
		{Path: "Assets:Cash", Type: book.AccountAsset},
		{Path: "Assets:Bank", Type: book.AccountAsset},
		{Path: "Income:Gains", Type: book.AccountIncome},
	}}
	cfg := func(settings map[string]any) book.Config {
		return book.Config{Units: []book.UnitDef{{Symbol: "BOX", Scale: 0}}, Extra: map[string]any{"settlement_demo": settings}}
	}
	problems := func(c book.Config) map[string]*book.Issue {
		out := map[string]*book.Issue{}
		for _, s := range o.BookSettings(c, chart) {
			out[s.Path] = s.Problem
		}
		return out
	}

	good := cfg(map[string]any{"gain_account": "Income:Gains", "cash_accounts": []any{"Assets:Cash", "Assets:Bank"}, "unit": "BOX"})
	for path, p := range problems(good) {
		if p != nil {
			t.Fatalf("%s: %+v", path, p)
		}
	}
	if err := o.ValidateReferences(good, chart); err != nil {
		t.Fatal(err)
	}
	// A currency iris knows is a unit the book uses without declaring it.
	currency := cfg(map[string]any{"gain_account": "Income:Gains", "unit": "USD"})
	if p := problems(currency)["book.settlement_demo.unit"]; p != nil {
		t.Fatalf("an undeclared known currency: %+v", p)
	}
	if err := o.ValidateReferences(currency, chart); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		settings map[string]any
		field    string
		en, ja   string
	}{
		{map[string]any{"gain_account": "Income:Gainz"}, "gain_account", "Income:Gainz isn't in the chart of accounts.", "勘定科目表にありません"},
		{map[string]any{"gain_account": "Assets:Cash"}, "gain_account", "Assets:Cash is an asset account; this setting takes income or expense accounts.", "収益・費用"},
		{map[string]any{"gain_account": "Income:Gains", "unit": "CRATE"}, "unit", "CRATE isn't declared under units:", "units: に定義されていません"},
		{map[string]any{"gain_account": "Income:Gains", "cash_accounts": []any{"Assets:Cash", "Assets:Cash"}}, "cash_accounts", "Assets:Cash is listed twice", ""},
	} {
		got := problems(cfg(c.settings))["book.settlement_demo."+c.field]
		if got == nil || !strings.Contains(got.Texts["en"]+got.Message, c.en) || !strings.Contains(got.Texts["ja"], c.ja) {
			t.Errorf("%v: %+v", c.settings, got)
		}
		if err := o.ValidateReferences(cfg(c.settings), chart); err == nil {
			t.Errorf("%v: validation let it through", c.settings)
		}
	}

	// Without a readable chart, accounts are left to the book's own checks.
	if p := problems(cfg(map[string]any{"gain_account": "Income:Gainz"}))["book.settlement_demo.gain_account"]; p == nil {
		t.Fatal("with a chart, an unknown account is a problem")
	}
	for _, s := range o.BookSettings(cfg(map[string]any{"gain_account": "Income:Gainz"}), nil) {
		if s.Problem != nil {
			t.Fatalf("no chart, no account check: %+v", s)
		}
	}
}

// With strict_accounts: false a setting may name an unlisted account with a
// recognized prefix, as a line may, typed as the statements type it: by its
// nearest listed parent, else its prefix.
func TestReferenceSettingsInALenientBook(t *testing.T) {
	o := referencesFixture(t)
	chart := &book.ChartOfAccounts{Accounts: []book.Account{
		{Path: "Assets:Cash", Type: book.AccountAsset},
		{Path: "Income:Gains", Type: book.AccountIncome},
	}}
	lenient := false
	cfg := func(gain string) book.Config {
		return book.Config{StrictAccounts: &lenient, Extra: map[string]any{"settlement_demo": map[string]any{"gain_account": gain}}}
	}
	problem := func(gain string) *book.Issue {
		for _, s := range o.BookSettings(cfg(gain), chart) {
			if s.Path == "book.settlement_demo.gain_account" {
				return s.Problem
			}
		}
		t.Fatal("no gain_account setting")
		return nil
	}
	for _, gain := range []string{"Income:Gains:Crypto", "Expenses:Losses"} {
		if p := problem(gain); p != nil {
			t.Errorf("%s: %+v", gain, p)
		}
	}
	if err := o.ValidateReferences(cfg("Income:Gains:Crypto"), chart); err != nil {
		t.Fatal(err)
	}
	if p := problem("Assets:Cash:Petty"); p == nil || !strings.Contains(p.Texts["en"], "is an asset account") {
		t.Errorf("an unlisted account typed by its listed parent: %+v", p)
	}
	if p := problem("Misc:Gains"); p == nil || !strings.Contains(p.Texts["en"], "recognized prefix") || !strings.Contains(p.Texts["ja"], "プレフィックス") {
		t.Errorf("an unlisted account with no prefix: %+v", p)
	}
}
