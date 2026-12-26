package overlay

import (
	"os"
	"strings"
	"testing"

	"github.com/irisbooks/iris/accounting/autocomplete"
	"github.com/irisbooks/iris/book"
	"gopkg.in/yaml.v3"
)

func investmentPackages(t *testing.T) (*Overlay, composedSource) {
	t.Helper()
	src := composedSource{}
	var parts []*Overlay
	for _, id := range []string{"jp-securities-basis", "jp-rsu", "jp-foreign-currency"} {
		o, err := Load(os.DirFS("testdata/investments"), id)
		if err != nil {
			t.Fatal(id, err)
		}
		src[o.Pin()] = o
		parts = append(parts, o)
	}
	o, err := Compose("JP", parts, src)
	if err != nil {
		t.Fatal(err)
	}
	return o, src
}

func TestInvestmentCandidatesGolden(t *testing.T) {
	_, src := investmentPackages(t)
	for pin, part := range src {
		results, err := part.Tests(RunContext{})
		if err != nil || len(results) == 0 {
			t.Fatalf("%s: %v", pin, err)
		}
		for _, result := range results {
			t.Run(pin+"/"+result.Name, func(t *testing.T) {
				if !result.Passed() {
					t.Fatal(strings.Join(result.Failures, "\n"))
				}
			})
		}
	}
}

const investmentConfig = `schema_version: 1
region: JP
currency: JPY
scale: 0
fiscal_year: 2026
fiscal_start_month: 1
units: [{symbol: AMZN, scale: 0}]
jp_rsu: {scope_confirmed: true, included_in_salary_statement: false, japan_withholding: false, tax_funding: self-assessment, income_account: 'Income:RSU'}
jp_securities_basis: {scope_confirmed: true, account_regime: ordinary-listed-shares, acquisition_fees_capitalized: true, accounts: ['Assets:AMZN', 'Assets:OtherAMZN'], commodities: [AMZN], settlement_accounts: ['Assets:USD', 'Assets:JPY'], fee_accounts: ['Expenses:ShareFees'], gain_account: 'Income:Shares'}
jp_foreign_currency: {scope_confirmed: true, method_confirmed: true, method: moving-average, account_regime: ordinary-cash, currencies: [USD], accounts: ['Assets:USD', 'Assets:BankUSD'], settlement_accounts: ['Assets:AMZN', 'Assets:OtherAMZN', 'Assets:JPY', 'Income:Shares'], fee_accounts: ['Expenses:FXFees'], gain_account: 'Income:FX'}
`

const vestLines = `
  - account: Assets:AMZN
    debit: null
    quantity: 100
    unit: AMZN
    jp_rsu: {event_id: amazon-2026-05, grant_id: grant-1, payer: Amazon.com Inc., recognition_date: '2026-05-01', valuation: {quantity: 100, quantity_scale: 0, price_coefficient: 100, price_scale: 0, fx_coefficient: 150, fx_scale: 0, rounding: truncate}, currency: USD, fx_kind: TTM, fx_date: '2026-05-01', price_source: vest-statement, fx_source: bank-quote}
  - {account: 'Income:RSU', credit: null}
`

func investmentBook(t *testing.T) (book.Config, book.ChartOfAccounts) {
	t.Helper()
	var cfg book.Config
	if err := yaml.Unmarshal([]byte(investmentConfig), &cfg); err != nil {
		t.Fatal(err)
	}
	var chart book.ChartOfAccounts
	for _, name := range []string{"Assets:AMZN", "Assets:OtherAMZN", "Assets:USD", "Assets:BankUSD", "Assets:JPY", "Income:RSU", "Income:Shares", "Income:FX", "Expenses:ShareFees", "Expenses:FXFees"} {
		kind := book.AccountAsset
		if strings.HasPrefix(name, "Income:") {
			kind = book.AccountIncome
		}
		if strings.HasPrefix(name, "Expenses:") {
			kind = book.AccountExpense
		}
		chart.Accounts = append(chart.Accounts, book.Account{Path: name, Type: kind})
	}
	return cfg, chart
}

func investmentJournal(t *testing.T, cfg book.Config, path, date, lines string) book.Journal {
	t.Helper()
	j, err := book.ParseJournalTemplateBytes(path, []byte("---\nschema_version: 1\ndate: "+date+"\nstatus: draft\nlines:"+lines+"---\n"), cfg.Scale, cfg.UnitTable())
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func TestInvestmentLifecycleAndReplay(t *testing.T) {
	o, src := investmentPackages(t)
	cfg, chart := investmentBook(t)
	var ledger []book.Journal
	complete := func(path, date, lines string) book.Journal {
		t.Helper()
		j := investmentJournal(t, cfg, path, date, lines)
		result, err := o.AutocompleteJournal(autocomplete.Input{Config: cfg, Chart: chart, Journal: j, Journals: ledger})
		if err != nil {
			t.Fatal(path, err)
		}
		j = result.Result.Journal
		if issues := o.ValidateJournal(cfg, j, path); len(issues) != 0 {
			t.Fatal(issues)
		}
		j.Status = book.StatusPosted
		ledger = append(ledger, j)
		return j
	}
	vest := complete("journals/05-vest.md", "2026-05-01", vestLines)
	if len(vest.Lines) != 2 || vest.Lines[0].Debit != 1500000 {
		t.Fatal(vest)
	}
	complete("journals/06-sale.md", "2026-06-01", `
  - {account: 'Assets:AMZN', credit: null, quantity: 40, unit: AMZN}
  - {account: 'Assets:USD', debit: 696000, quantity: 4800, unit: USD}
`)
	complete("journals/07-transfer.md", "2026-07-01", `
  - {account: 'Assets:BankUSD', debit: null, quantity: 4800, unit: USD, inventory: {transfer: own-usd}}
  - {account: 'Assets:USD', credit: null, quantity: 4800, unit: USD, inventory: {transfer: own-usd}}
`)
	complete("journals/08-convert.md", "2026-08-01", `
  - {account: 'Assets:BankUSD', credit: null, quantity: 4800, unit: USD}
  - {account: 'Assets:JPY', debit: 744000}
`)
	params := map[string]any{"scope_confirmed": true, "from": "2026-01-01", "to": "2026-12-31"}
	for _, c := range []struct {
		id, key string
		amount  int64
	}{
		{"jp-rsu.salary", "additional_salary_receipts", 1500000},
		{"jp-securities-basis.basis", "taxable_gain", 96000},
		{"jp-foreign-currency.realized", "realized_fx_gain", 48000},
	} {
		p := map[string]any{}
		for k, v := range params {
			p[k] = v
		}
		if c.id == "jp-rsu.salary" {
			p["income_account"] = "Income:RSU"
		}
		res, err := o.RunRecipe(c.id, p, RunContext{Book: cfg, Journals: ledger})
		if err != nil || res.Figures[c.key] != c.amount {
			t.Fatalf("%s: %+v %v", c.id, res, err)
		}
		filing := book.Filing{Figures: res.Figures, Source: res.Source}
		if issues := o.ValidateFiling(cfg, filing, "filings/test.md", ledger); len(issues) != 0 {
			t.Fatal(issues)
		}
		wrongCurrency := cfg
		wrongCurrency.Currency = "USD"
		if issues := o.ValidateFiling(wrongCurrency, filing, "filings/test.md", ledger); len(issues) == 0 {
			t.Fatal("changed source currency did not invalidate calculation")
		}
		// Historical results keep exact policy settings after deactivation.
		changed := cfg
		changed.Extra = nil
		inactive, err := Compose("JP", []*Overlay{src["jp-rsu@2026.10.2"], src["jp-securities-basis@2026.10.2"]}, src)
		if err != nil {
			t.Fatal(err)
		}
		if issues := inactive.ValidateFiling(changed, filing, "filings/test.md", ledger); len(issues) != 0 {
			t.Fatal(issues)
		}
	}
	opening, err := o.InventoryOpenings(cfg, ledger)
	if err != nil || len(opening) != 1 || opening[0].Quantity != 60 || *opening[0].AllocationCostMinor != 900000 {
		t.Fatalf("openings: %+v %v", opening, err)
	}
	next := cfg
	next.FiscalYear++
	next.OpeningInventory = opening
	res, err := o.RunRecipe("jp-securities-basis.basis", map[string]any{"scope_confirmed": true, "from": "2027-01-01", "to": "2027-12-31"}, RunContext{Book: next})
	if err != nil || res.Figures["taxable_gain"] != int64(0) {
		t.Fatalf("next-year: %+v %v", res, err)
	}
	// Repeating a grant event is rejected before a second posting exists.
	duplicate := investmentJournal(t, cfg, "journals/duplicate.md", "2026-05-01", vestLines)
	if _, err := o.AutocompleteJournal(autocomplete.Input{Config: cfg, Chart: chart, Journal: duplicate, Journals: ledger}); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatal(err)
	}
}

func TestInvestmentScopeAndRecordedPrimitiveRefusals(t *testing.T) {
	o, src := investmentPackages(t)
	cfg, chart := investmentBook(t)
	for _, extra := range []string{
		"  - {account: 'Assets:JPY', debit: 100}\n",
		"  - {account: 'Assets:USD', credit: 100, quantity: 1, unit: USD}\n",
	} {
		j := investmentJournal(t, cfg, "journals/net.md", "2026-05-01", vestLines+extra)
		if _, err := o.AutocompleteJournal(autocomplete.Input{Config: cfg, Chart: chart, Journal: j}); err == nil {
			t.Fatal("net settlement or withholding was invented")
		}
	}
	profile := cfg.Extra["jp_rsu"].(map[string]any)
	profile["scope_confirmed"] = false
	j := investmentJournal(t, cfg, "journals/unconfirmed.md", "2026-05-01", vestLines)
	if _, err := o.AutocompleteJournal(autocomplete.Input{Config: cfg, Chart: chart, Journal: j}); err == nil {
		t.Fatal("unconfirmed plan completed")
	}
	profile["scope_confirmed"] = true
	for _, unsupported := range []string{strings.Replace(vestLines, "currency: USD", "currency: EUR", 1), strings.Replace(vestLines, "fx_kind: TTM", "fx_kind: TTB", 1)} {
		j := investmentJournal(t, cfg, "journals/unsupported.md", "2026-05-01", unsupported)
		if _, err := o.AutocompleteJournal(autocomplete.Input{Config: cfg, Chart: chart, Journal: j}); err == nil {
			t.Fatal("unsupported valuation completed")
		}
	}
	if _, err := Compose("JP", []*Overlay{src["jp-rsu@2026.10.2"]}, src); err != nil {
		t.Fatal("standalone salary unnecessarily requires basis", err)
	}
	p := map[string]any{"scope_confirmed": true, "from": "2026-01-01", "to": "2026-12-31"}
	res, err := o.RunRecipe("jp-securities-basis.basis", p, RunContext{Book: cfg})
	if err != nil {
		t.Fatal(err)
	}
	f := book.Filing{Figures: res.Figures, Source: res.Source}
	f.Source.Primitives = nil
	if issues := o.ValidateFiling(cfg, f, "filings/missing-version.md", nil); len(issues) == 0 {
		t.Fatal("unrecorded primitive version accepted")
	}
	f.Source = res.Source
	f.Source.InventoryPolicies = nil
	if issues := o.ValidateFiling(cfg, f, "filings/missing-policy.md", nil); len(issues) == 0 {
		t.Fatal("unrecorded policy accepted")
	}
	acquisition, carrying, allocation := int64(800000), int64(900000), int64(800000)
	cfg.OpeningInventory = []book.InventoryOpening{{Account: "Assets:AMZN", Unit: "AMZN", Quantity: 60, Method: "moving-average", AcquisitionCostMinor: &acquisition, CarryingValueMinor: &carrying, AllocationCostMinor: &allocation, AllocationPolicy: "jp-securities-basis@2026.10.2#jp-securities-basis.shares"}}
	if _, err := o.RunRecipe("jp-securities-basis.basis", p, RunContext{Book: cfg}); err != nil {
		t.Fatal("a revalued opening was refused:", err)
	}
	if next, err := o.InventoryOpenings(cfg, nil); err != nil || len(next) != 1 || *next[0].AcquisitionCostMinor != acquisition || *next[0].CarryingValueMinor != carrying || *next[0].AllocationCostMinor != allocation {
		t.Fatalf("a revalued opening carried on as %+v %v", next, err)
	}
	cfg.OpeningInventory = nil
	huge := book.Journal{Body: strings.Repeat("x", book.MaxExtraJSONBytes+1)}
	if _, err := o.RunRecipe("jp-securities-basis.basis", p, RunContext{Book: cfg, Journals: []book.Journal{huge}}); err == nil || !strings.Contains(err.Error(), "bounds") {
		t.Fatal("source hash bypassed input budget", err)
	}
}

// A book can hold listed shares, foreign cash and anything else measured in
// units at once. Each disposal is costed by the policy that takes its account,
// and by the common calculation where none does, whichever order they compose in.
func TestInventoryPoliciesJoinTheCommonDisposal(t *testing.T) {
	unset, chart := investmentBook(t)
	unset.Units = append(unset.Units, book.UnitDef{Symbol: "GOLD"})
	var cfg book.Config
	if err := yaml.Unmarshal([]byte(investmentConfig+"inventory: {params: {gain_account: 'Income:OtherGain'}}\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	cfg.Units = unset.Units
	chart.Accounts = append(chart.Accounts, book.Account{Path: "Assets:Gold", Type: book.AccountAsset}, book.Account{Path: "Income:OtherGain", Type: book.AccountIncome})

	var history []book.Journal
	for path, lines := range map[string]string{
		"journals/01-usd.md":    "\n  - {account: 'Assets:USD', debit: 140000, quantity: 1000, unit: USD}\n  - {account: 'Assets:JPY', credit: 140000}\n",
		"journals/02-usd.md":    "\n  - {account: 'Assets:USD', debit: 160000, quantity: 1000, unit: USD}\n  - {account: 'Assets:JPY', credit: 160000}\n",
		"journals/01-gold.md":   "\n  - {account: 'Assets:Gold', debit: 50000, quantity: 5, unit: GOLD}\n  - {account: 'Assets:JPY', credit: 50000}\n",
		"journals/02-gold.md":   "\n  - {account: 'Assets:Gold', debit: 100000, quantity: 5, unit: GOLD}\n  - {account: 'Assets:JPY', credit: 100000}\n",
		"journals/01-shares.md": "\n  - {account: 'Assets:AMZN', debit: 100000, quantity: 10, unit: AMZN}\n  - {account: 'Assets:JPY', credit: 100000}\n",
	} {
		j := investmentJournal(t, cfg, path, "2026-"+path[9:11]+"-10", lines)
		j.Status = book.StatusPosted
		history = append(history, j)
	}

	investments, _ := investmentPackages(t)
	common := Embedded()["inventory-disposal"]
	members := investments.Members()
	for order, parts := range map[string][]*Overlay{
		"common first": append([]*Overlay{common}, members...),
		"common last":  append(append([]*Overlay{}, members...), common),
	} {
		o, err := Compose("JP", parts, nil)
		if err != nil {
			t.Fatal(order, err)
		}
		for _, tc := range []struct {
			name, lines, owner, gain string
			cfg                      book.Config
			cost, profit             int64
		}{
			// Moving average: 300,000 / 2,000. First in, first out would cost 140,000.
			{"dollars", "\n  - {account: 'Assets:USD', credit: null, quantity: 1000, unit: USD}\n  - {account: 'Assets:JPY', debit: 155000}\n", "jp-foreign-currency", "Income:FX", cfg, 150000, 5000},
			// The common package needs its settings only for what it costs itself.
			{"dollars without common settings", "\n  - {account: 'Assets:USD', credit: null, quantity: 1000, unit: USD}\n  - {account: 'Assets:JPY', debit: 155000}\n", "jp-foreign-currency", "Income:FX", unset, 150000, 5000},
			{"shares", "\n  - {account: 'Assets:AMZN', credit: null, quantity: 5, unit: AMZN}\n  - {account: 'Assets:JPY', debit: 75000}\n", "jp-securities-basis", "Income:Shares", cfg, 50000, 25000},
			// First in, first out: the moving average would cost 30,000.
			{"gold", "\n  - {account: 'Assets:Gold', credit: null, quantity: 2, unit: GOLD}\n  - {account: 'Assets:JPY', debit: 30000}\n", "inventory-disposal", "Income:OtherGain", cfg, 20000, 10000},
		} {
			t.Run(order+"/"+tc.name, func(t *testing.T) {
				j := investmentJournal(t, tc.cfg, "journals/03-sale.md", "2026-03-10", tc.lines)
				got, err := o.AutocompleteJournal(autocomplete.Input{Config: tc.cfg, Chart: chart, Journal: j, Journals: history})
				if err != nil {
					t.Fatal(err)
				}
				lines := got.Result.Journal.Lines
				if !strings.HasPrefix(got.Source, tc.owner+"@") || len(lines) != 3 || lines[0].Credit != tc.cost || lines[2].Account != tc.gain || lines[2].Credit != tc.profit {
					t.Fatalf("%s: %+v", got.Source, lines)
				}
			})
		}
	}
}
