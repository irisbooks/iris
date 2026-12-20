// Package ledger resolves a book's accounting view before local comparison
// arithmetic. It does not persist results, approve them, or read files.
package ledger

import (
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/asset"
	"github.com/irisbooks/iris/accounting/inventory"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/validate"
	"gopkg.in/yaml.v3"
)

type Inputs struct {
	Config   *book.Document
	Journals []*book.Document
	Assets   []*book.Document
	Chart    *accounting.Chart
}
type Selection struct {
	Views         []string
	ViewConflicts book.ViewConflictPolicy
	Mode          accounting.ReportMode
	Horizon       time.Time
	IncludeDrafts bool
}
type Result struct {
	Views         []string
	ViewConflicts book.ViewConflictPolicy
	Mode          accounting.ReportMode
	Config        book.Config
	Horizon       time.Time
	Journals      []book.Journal
	// Inventory is grouped by account then unit. Disposal Gain is the
	// correction from recorded to selected cost, not execution proceeds gain.
	Inventory    map[string]map[string]inventory.Result
	Depreciation map[string]int64
}
type policy struct {
	Recipe string `yaml:"recipe"`
	Params struct {
		Method   inventory.Method `yaml:"method"`
		Accounts struct {
			Exact []string `yaml:"exact"`
		} `yaml:"accounts"`
		Commodity   string `yaml:"commodity"`
		GainAccount string `yaml:"gain_account"`
	} `yaml:"params"`
}

// Build validates every declared effective view, even when another is selected.
// A book with named views, and calculated inventory, have no approved
// figures: those calculations are available only as comparisons.
func Build(in Inputs, selection Selection) (Result, error) {
	if in.Config == nil {
		return Result{}, fmt.Errorf("book configuration is required")
	}
	set, err := in.Config.BookViews()
	if err != nil {
		return Result{}, err
	}
	selected, err := set.SelectViews(selection.Views)
	if err != nil {
		return Result{}, err
	}
	if selection.Mode == "" {
		selection.Mode = accounting.Approved
	}
	if selection.ViewConflicts == "" {
		selection.ViewConflicts = book.ViewConflictsError
	}
	if selection.IncludeDrafts && selection.Mode != accounting.Comparison {
		return Result{}, fmt.Errorf("include-drafts requires comparison mode")
	}
	if selection.Mode != accounting.Approved && selection.Mode != accounting.Comparison {
		return Result{}, fmt.Errorf("unsupported report mode %q", selection.Mode)
	}
	if selection.Mode == accounting.Approved && set.Default != "" {
		return Result{}, fmt.Errorf("a book with accounting views has comparison figures only; use comparison mode")
	}
	var result Result
	var identity *book.Config
	for _, name := range set.Names {
		effective, err := buildView(in, set, []string{name}, selection, identity)
		if err != nil {
			return Result{}, fmt.Errorf("view %q: %w", name, err)
		}
		if identity == nil {
			cfg := effective.Config
			identity = &cfg
		}
		if len(selected) == 1 && name == selected[0] {
			result = effective
		}
	}
	if len(selected) > 1 {
		result, err = buildView(in, set, selected, selection, identity)
		if err != nil {
			return Result{}, fmt.Errorf("views %q: %w", selected, err)
		}
	}
	return result, nil
}

func buildView(in Inputs, set book.ViewSet, names []string, selection Selection, identity *book.Config) (Result, error) {
	data, err := in.Config.ResolveViews(set, names, selection.ViewConflicts)
	if err != nil {
		return Result{}, err
	}
	parsed, err := validate.ValidatePath(book.FileBook, data, "", 0)
	if err != nil {
		return Result{}, err
	}
	cfg := *parsed.Book
	if !sameUnitPrecision(cfg.UnitTable(), cfg.UnitTable()) {
		return Result{}, fmt.Errorf("duplicate unit declaration")
	}
	baseData, err := in.Config.BaseBytes()
	if err != nil {
		return Result{}, err
	}
	sourceConfig, err := book.ParseConfigBytes(baseData)
	if err != nil {
		return Result{}, err
	}
	if sourceConfig.BookID != "" && cfg.BookID != sourceConfig.BookID || sourceConfig.FiscalYear != 0 && cfg.FiscalYear != sourceConfig.FiscalYear || sourceConfig.FiscalStartMonth != 0 && cfg.FiscalStartMonth != sourceConfig.FiscalStartMonth || sourceConfig.Currency != "" && (cfg.Currency != sourceConfig.Currency || cfg.Scale != sourceConfig.Scale) {
		return Result{}, fmt.Errorf("a view cannot change the source book's identity, fiscal bounds or monetary unit")
	}
	if len(sourceConfig.Units) > 0 && !sameUnitPrecision(cfg.UnitTable(), sourceConfig.UnitTable()) {
		return Result{}, fmt.Errorf("views must preserve the source unit precision")
	}
	if identity != nil && (cfg.BookID != identity.BookID || cfg.Currency != identity.Currency || cfg.Scale != identity.Scale || cfg.FiscalYear != identity.FiscalYear || cfg.FiscalStartMonth != identity.FiscalStartMonth || !sameUnitPrecision(cfg.UnitTable(), identity.UnitTable())) {
		return Result{}, fmt.Errorf("views must share book identity, fiscal bounds, currency and unit precision")
	}
	if cfg.FiscalYear == 0 {
		return Result{}, fmt.Errorf("fiscal_year is required")
	}
	start, end := book.FiscalYearRange(cfg.FiscalYear, cfg.FiscalStartMonth)
	horizon := selection.Horizon
	if horizon.IsZero() {
		horizon = end.AddDate(0, 0, -1)
	}
	if horizon.Before(start) || !horizon.Before(end) {
		return Result{}, fmt.Errorf("calculation horizon must be inside the book's fiscal year")
	}
	out := Result{Views: append([]string(nil), names...), ViewConflicts: selection.ViewConflicts, Mode: selection.Mode, Config: cfg, Horizon: horizon, Journals: []book.Journal{}, Depreciation: map[string]int64{}}
	p, err := inventoryPolicy(cfg)
	if err != nil {
		return Result{}, err
	}
	if p != nil && selection.Mode == accounting.Approved {
		return Result{}, fmt.Errorf("calculated inventory has comparison figures only; use comparison mode")
	}

	sources := map[string]book.Journal{}
	seen := map[string]bool{}
	for _, doc := range in.Journals {
		if doc == nil || seen[doc.Path] || !strings.HasPrefix(doc.Path, book.DirJournals+"/") {
			return Result{}, fmt.Errorf("missing, duplicate or invalid journal source path")
		}
		seen[doc.Path] = true
		resolved, err := doc.ResolveViews(set, names, selection.ViewConflicts)
		if err != nil {
			return Result{}, err
		}
		j, err := book.ParseJournalBytes(doc.Path, resolved, cfg.Scale, cfg.UnitTable())
		if err != nil {
			return Result{}, err
		}
		baseBytes, err := doc.BaseBytes()
		if err != nil {
			return Result{}, err
		}
		base, err := book.ParseJournalTemplateBytes(doc.Path, baseBytes, cfg.Scale, cfg.UnitTable())
		if err != nil {
			return Result{}, err
		}
		if selection.Mode == accounting.Comparison {
			for _, line := range base.Lines {
				if _, ok := line.Extra["operation"]; ok {
					return Result{}, fmt.Errorf("%s: exceptional inventory operations are not implemented", doc.Path)
				}
			}
		}
		sources[doc.Path] = base
		if j.Date.Before(start) || !j.Date.Before(end) {
			return Result{}, fmt.Errorf("%s: journal date outside fiscal year", doc.Path)
		}
		if j.Status != book.StatusPosted && j.Status != book.StatusDraft {
			return Result{}, fmt.Errorf("%s: invalid journal status", doc.Path)
		}
		if issues := validate.StructuralJournalIssues(j); len(issues) > 0 {
			return Result{}, fmt.Errorf("%s: %s", doc.Path, issues[0].Message)
		}
		if selection.Mode == accounting.Comparison && (base.Status != book.StatusPosted || !reflect.DeepEqual(base.Lines, j.Lines) || !base.Date.Equal(j.Date.Time)) {
			j.Status = book.StatusDraft
		}
		// Current comparisons use posted source events, never implicitly include
		// unfinished economic events. A partial derived template has no trade.
		if base.Status != book.StatusPosted && !selection.IncludeDrafts {
			continue
		}
		if selection.Mode == accounting.Approved && j.Status != book.StatusPosted {
			continue
		}
		if j.Date.After(horizon) {
			continue
		}
		out.Journals = append(out.Journals, j)
	}
	if selection.Mode == accounting.Comparison {
		if p == nil {
			p = &policy{}
		}
		// An omitted selector covers the asset accounts that actually carry
		// commodities. Explicit selectors retain their narrower scope.
		if len(p.Params.Accounts.Exact) == 0 {
			types := map[string]book.AccountType{}
			if in.Chart != nil {
				for _, a := range in.Chart.Accounts {
					types[a.Path] = a.Type
				}
			}
			accounts := map[string]bool{}
			for _, j := range out.Journals {
				for _, l := range sources[j.FilePath].Lines {
					if l.Unit != "" && accounting.Classify(l.Account, types) == book.AccountAsset {
						accounts[l.Account] = true
					}
				}
			}
			for account := range accounts {
				if account == p.Params.GainAccount {
					return Result{}, fmt.Errorf("inventory accounts must differ from gain_account")
				}
				p.Params.Accounts.Exact = append(p.Params.Accounts.Exact, account)
			}
			sort.Strings(p.Params.Accounts.Exact)
		}
		if err := calculateInventory(&out, *p, sources); err != nil {
			return Result{}, err
		}
	}
	if selection.Mode == accounting.Comparison {
		acquisitionOwners := map[string]bool{}
		for _, doc := range in.Assets {
			if doc == nil || seen[doc.Path] || !strings.HasPrefix(doc.Path, book.DirAssets+"/") {
				return Result{}, fmt.Errorf("missing, duplicate or invalid asset source path")
			}
			seen[doc.Path] = true
			if err := depreciate(&out, doc, set, in.Chart, acquisitionOwners, sources); err != nil {
				return Result{}, err
			}
		}
	}
	checkChart := in.Chart
	if !cfg.StrictAccountsEnabled() {
		checkChart = nil
	}
	for _, j := range out.Journals {
		if errs := accounting.ValidateJournal(j, checkChart); len(errs) > 0 {
			return Result{}, errs[0]
		}
	}
	return out, nil
}

func sameUnitPrecision(a, b book.Units) bool {
	symbols := map[string]bool{}
	for _, units := range []book.Units{a, b} {
		seen := map[string]bool{}
		for _, unit := range units.Units {
			if seen[unit.Symbol] {
				return false
			}
			seen[unit.Symbol] = true
			symbols[unit.Symbol] = true
		}
	}
	for symbol := range symbols {
		x, xok := a.Lookup(symbol)
		y, yok := b.Lookup(symbol)
		if !xok || !yok || x.Scale != y.Scale {
			return false
		}
	}
	return true
}

func inventoryPolicy(cfg book.Config) (*policy, error) {
	raw, ok := cfg.Extra["inventory"]
	if !ok {
		return nil, nil
	}
	data, err := yaml.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var p policy
	decoder := yaml.NewDecoder(strings.NewReader(string(data)))
	decoder.KnownFields(true)
	if err := decoder.Decode(&p); err != nil {
		return nil, fmt.Errorf("inventory: %w", err)
	}
	if p.Recipe != "" {
		return nil, fmt.Errorf("inventory recipes require the pending typed overlay result contract")
	}
	for _, account := range p.Params.Accounts.Exact {
		if account == "" || account == p.Params.GainAccount {
			return nil, fmt.Errorf("inventory accounts must be nonempty and differ from gain_account")
		}
	}
	// An omitted method stays empty: each position then keeps the method its
	// opening_inventory was carried forward under, then falls back to FIFO.
	if m := inventory.EffectiveMethod(p.Params.Method); m != inventory.FIFO && m != inventory.Specific && m != inventory.MovingAverage {
		return nil, fmt.Errorf("unsupported inventory method %q", p.Params.Method)
	}
	if _, ok := cfg.UnitTable().Lookup(p.Params.Commodity); p.Params.Commodity != "" && !ok {
		return nil, fmt.Errorf("inventory commodity %q is undeclared", p.Params.Commodity)
	}
	return &p, nil
}

type position struct{ account, unit string }

// method mirrors analytics: an explicit policy method wins, then the method
// recorded on the position's opening inventory, then FIFO.
func (p policy) method(cfg book.Config, k position) inventory.Method {
	if p.Params.Method != "" {
		return p.Params.Method
	}
	for _, o := range cfg.OpeningInventory {
		if o.Account == k.account && o.Unit == k.unit {
			return inventory.EffectiveMethod(inventory.Method(o.Method))
		}
	}
	return inventory.FIFO
}

func (p policy) matches(l book.JournalLine) bool {
	if l.Unit == "" || p.Params.Commodity != "" && l.Unit != p.Params.Commodity {
		return false
	}
	for _, account := range p.Params.Accounts.Exact {
		if l.Account == account {
			return true
		}
	}
	return false
}

// Source line references are local to this input revision, never authored IDs.
func tradeSource(path string, line int) string {
	return fmt.Sprintf("%s#line/%09d", path, line)
}

// Preserve movements and acquisition amounts while allowing a view to split
// disposal allocations or change their carrying costs. All other monetary
// lines except the configured gain account must retain their amounts.
func reconcileInventorySource(source, effective book.Journal, p policy) error {
	type key struct {
		account, unit string
		side          book.Side
	}
	type totals struct{ amount, quantity int64 }
	observed := func(j book.Journal) (map[key]totals, error) {
		out := map[key]totals{}
		for _, l := range j.Lines {
			if l.Account == p.Params.GainAccount && l.Unit == "" {
				continue
			}
			k := key{l.Account, l.Unit, l.Side}
			v := out[k]
			amount := l.Debit + l.Credit
			if p.matches(l) && l.Side == book.SideCredit {
				amount = 0 // Disposal carrying amounts are calculation outputs.
			}
			var err error
			if v.amount, err = addAmount(v.amount, amount); err != nil {
				return nil, err
			}
			if v.quantity, err = addAmount(v.quantity, l.Quantity); err != nil {
				return nil, err
			}
			out[k] = v
		}
		return out, nil
	}
	before, err := observed(source)
	if err != nil {
		return err
	}
	after, err := observed(effective)
	if err != nil {
		return err
	}
	if !source.Date.Equal(effective.Date.Time) || !reflect.DeepEqual(before, after) {
		return fmt.Errorf("%s: a view changed source dates, quantities, acquisition amounts or other monetary movements", source.FilePath)
	}
	return nil
}

func calculateInventory(out *Result, p policy, sources map[string]book.Journal) error {
	trades := map[position][]inventory.Trade{}
	// Holdings an opening-balance journal carries in are opening state, not
	// purchases; their lots come from opening_inventory.
	carried := map[position]book.JournalLine{}
	carriedBy := map[position]book.Journal{}
	for _, j := range out.Journals {
		source := sources[j.FilePath]
		owned := false
		for _, l := range append(append([]book.JournalLine(nil), source.Lines...), j.Lines...) {
			owned = owned || p.matches(l)
		}
		if !owned {
			continue
		}
		// Inclusion/acceptance was checked against the source before replay;
		// a shared template may obtain its status from the selected view.
		source.Status = j.Status
		if errs := accounting.ValidateJournal(source, nil); len(errs) > 0 {
			return errs[0]
		}
		if errs := accounting.ValidateJournal(j, nil); len(errs) > 0 {
			return errs[0]
		}
		if err := reconcileInventorySource(source, j, p); err != nil {
			return err
		}
		opening := source.HasTag(book.TagOpeningBalance)
		for i, l := range source.Lines {
			if !p.matches(l) {
				continue
			}
			k := position{l.Account, l.Unit}
			if opening {
				if l.Side != book.SideDebit {
					return fmt.Errorf("%s: an opening credit of %s in %s is not supported; inventory openings are holdings", j.FilePath, l.Unit, l.Account)
				}
				if by, ok := carriedBy[k]; ok && by.FilePath != j.FilePath {
					return fmt.Errorf("%s: %s in %s is also carried in by %s; keep one opening-balance journal per holding", j.FilePath, l.Unit, l.Account, by.FilePath)
				}
				c := carried[k]
				var err error
				if c.Quantity, err = addAmount(c.Quantity, l.Quantity); err != nil {
					return err
				}
				if c.Debit, err = addAmount(c.Debit, l.Debit); err != nil {
					return err
				}
				carried[k], carriedBy[k] = c, source
				continue
			}
			t := inventory.Trade{Source: tradeSource(j.FilePath, i), Date: source.Date.Time, Buy: l.Side == book.SideDebit, Quantity: l.Quantity}
			if t.Buy {
				t.Amount, t.Lot = l.Debit, l.Lot
				if t.Lot == "" {
					t.Lot = t.Source
				}
			} else {
				// The reference amount is the recorded carrying cost. Replay's
				// difference from calculated cost is a gain correction, not
				// an independently known realized gain for this execution.
				t.Amount = l.Credit
				if p.method(out.Config, k) == inventory.Specific && l.Lot != "" {
					t.Specific = []inventory.Portion{{Lot: l.Lot, Quantity: l.Quantity}}
				}
			}
			trades[k] = append(trades[k], t)
		}
	}
	keys := make([]position, 0, len(carried))
	for k := range carried {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].account != keys[j].account {
			return keys[i].account < keys[j].account
		}
		return keys[i].unit < keys[j].unit
	})
	openings := map[position]inventory.State{}
	for _, k := range keys {
		c := carried[k]
		state, err := openingState(out.Config, k, c, carriedBy[k], p.method(out.Config, k))
		if err != nil {
			return err
		}
		openings[k] = state
		if _, ok := trades[k]; !ok {
			trades[k] = nil
		}
	}
	out.Inventory = map[string]map[string]inventory.Result{}
	allocations := map[string]inventory.Disposal{}
	for k, events := range trades {
		r, err := inventory.Replay(events, openings[k], p.method(out.Config, k))
		if err != nil {
			return err
		}
		if out.Inventory[k.account] == nil {
			out.Inventory[k.account] = map[string]inventory.Result{}
		}
		out.Inventory[k.account][k.unit] = r
		for _, d := range r.Disposals {
			allocations[d.Source] = d
		}
	}
	for i, j := range out.Journals {
		var replacements []book.JournalLine
		var cost int64
		for ix, source := range sources[j.FilePath].Lines {
			d, ok := allocations[tradeSource(j.FilePath, ix)]
			if !ok {
				continue
			}
			var err error
			if cost, err = addAmount(cost, d.Cost); err != nil {
				return err
			}
			for _, a := range d.Allocations {
				if a.Cost == 0 {
					return fmt.Errorf("%s: zero-cost disposal postings are not implemented", j.FilePath)
				}
				line := source
				line.Credit, line.Lot, line.Quantity = a.Cost, a.Lot, a.Quantity
				replacements = append(replacements, line)
			}
		}
		if len(replacements) == 0 {
			continue
		}
		lines := make([]book.JournalLine, 0, len(j.Lines)+len(replacements))
		var recordedCost int64
		for _, l := range j.Lines {
			if p.matches(l) && l.Side == book.SideCredit {
				var err error
				if recordedCost, err = addAmount(recordedCost, l.Credit); err != nil {
					return err
				}
				continue
			}
			lines = append(lines, l)
		}
		lines = append(lines, replacements...)
		var err error
		j.Lines, err = correctGain(lines, p.Params.GainAccount, recordedCost-cost)
		if err != nil {
			return err
		}
		j.Status = book.StatusDraft
		out.Journals[i] = j
	}
	return nil
}

// openingState turns the holding an opening-balance journal carries in into
// replay state, using the lots `iris yearend` wrote to opening_inventory. The
// journal amount is the carrying value the disposals relieve, so it must equal
// the acquisition cost: a revalued opening has no supported treatment here.
func openingState(cfg book.Config, k position, carried book.JournalLine, journal book.Journal, method inventory.Method) (inventory.State, error) {
	where := fmt.Sprintf("%s: opening %s in %s", journal.FilePath, k.unit, k.account)
	var found *book.InventoryOpening
	for i := range cfg.OpeningInventory {
		if o := &cfg.OpeningInventory[i]; o.Account == k.account && o.Unit == k.unit {
			if found != nil {
				return inventory.State{}, fmt.Errorf("%s has more than one opening_inventory entry", where)
			}
			found = o
		}
	}
	switch {
	case found == nil:
		return inventory.State{}, fmt.Errorf("%s needs an opening_inventory entry in config/book.yaml with its acquisition cost and remaining lots (iris yearend writes it; in a book you start with existing holdings, add it yourself)", where)
	case found.Quantity != carried.Quantity:
		return inventory.State{}, fmt.Errorf("%s: the journal quantity differs from opening_inventory", where)
	case found.AcquisitionCostMinor == nil:
		return inventory.State{}, fmt.Errorf("%s has an unknown acquisition cost (opening_inventory acquisition_cost_minor is null); record the cost to calculate disposals", where)
	case found.CarryingValueMinor != nil && *found.CarryingValueMinor != carried.Debit:
		return inventory.State{}, fmt.Errorf("%s: the journal amount differs from opening_inventory carrying_value_minor", where)
	case *found.AcquisitionCostMinor != carried.Debit:
		return inventory.State{}, fmt.Errorf("%s is carried at a revalued amount; calculated disposals need it carried at acquisition cost", where)
	// The remaining lots depend on the method that consumed them last year;
	// regrouping them under another method is neither method's result.
	case found.Method != "" && inventory.EffectiveMethod(inventory.Method(found.Method)) != method:
		return inventory.State{}, fmt.Errorf("%s was carried forward under %s, but %s is selected; another method needs its own opening state", where, found.Method, method)
	}
	cost := *found.AcquisitionCostMinor
	if method == inventory.MovingAverage {
		return inventory.State{Pool: &inventory.Pool{Quantity: found.Quantity, Cost: cost}}, nil
	}
	if len(found.Lots) == 0 {
		if method == inventory.Specific {
			return inventory.State{}, fmt.Errorf("%s: specific identification needs opening_inventory lots", where)
		}
		return inventory.State{Lots: []inventory.Lot{{ID: "opening", AcquiredAt: journal.Date.Time, Quantity: found.Quantity, Cost: cost}}}, nil
	}
	state := inventory.State{Lots: make([]inventory.Lot, 0, len(found.Lots))}
	var quantity, total int64
	for i, l := range found.Lots {
		if l.Date.IsZero() || l.Date.After(journal.Date.Time) {
			return inventory.State{}, fmt.Errorf("%s: lot %q must be dated on or before the opening", where, l.ID)
		}
		var err error
		if quantity, err = addAmount(quantity, l.Quantity); err != nil {
			return inventory.State{}, err
		}
		if total, err = addAmount(total, l.CostMinor); err != nil {
			return inventory.State{}, err
		}
		state.Lots = append(state.Lots, inventory.Lot{ID: l.ID, AcquiredAt: l.Date.Time, Sequence: i, Quantity: l.Quantity, Cost: l.CostMinor})
	}
	if quantity != found.Quantity || total != cost {
		return inventory.State{}, fmt.Errorf("%s: opening_inventory lots do not add up to its quantity and acquisition cost", where)
	}
	return state, nil
}

func addAmount(a, b int64) (int64, error) {
	if b > 0 && a > math.MaxInt64-b || b < 0 && a < math.MinInt64-b {
		return 0, fmt.Errorf("inventory journal amount overflow")
	}
	return a + b, nil
}

func correctGain(lines []book.JournalLine, account string, correction int64) ([]book.JournalLine, error) {
	if correction == 0 {
		return lines, nil
	}
	if account == "" {
		return nil, fmt.Errorf("inventory.params.gain_account is required to record a disposal cost adjustment")
	}
	index, count := -1, 0
	for i, l := range lines {
		if l.Account == account && l.Unit == "" {
			index, count = i, count+1
		}
	}
	line := book.JournalLine{Account: account}
	if count == 1 {
		line = lines[index]
		var err error
		correction, err = addAmount(line.Credit-line.Debit, correction)
		if err != nil {
			return nil, err
		}
	}
	if correction == math.MinInt64 {
		return nil, fmt.Errorf("inventory journal amount overflow")
	}
	line.Debit, line.Credit = 0, 0
	if correction > 0 {
		line.Side, line.Credit = book.SideCredit, correction
	} else {
		line.Side, line.Debit = book.SideDebit, -correction
	}
	if count == 1 {
		if correction == 0 {
			return append(lines[:index], lines[index+1:]...), nil
		}
		lines[index] = line
		return lines, nil
	}
	return append(lines, line), nil
}

func depreciate(out *Result, doc *book.Document, set book.ViewSet, chart *accounting.Chart, acquisitionOwners map[string]bool, sources map[string]book.Journal) error {
	data, err := doc.ResolveViews(set, out.Views, out.ViewConflicts)
	if err != nil {
		return err
	}
	parsed, err := validate.ValidatePath(doc.Path, data, "", out.Config.Scale)
	if err != nil {
		return err
	}
	a := *parsed.Asset
	baseData, err := doc.BaseBytes()
	if err != nil {
		return err
	}
	base, err := book.ParseAssetBytes(doc.Path, baseData, out.Config.Scale)
	if err != nil {
		return err
	}
	if len(a.Schedule) > 0 && reflect.DeepEqual(a.Schedule, base.Schedule) && (a.Method != base.Method || a.AcquisitionCost != base.AcquisitionCost || a.UsefulLifeMonths != base.UsefulLifeMonths || a.SalvageValue != base.SalvageValue || !a.AcquisitionDate.Equal(base.AcquisitionDate.Time)) {
		return fmt.Errorf("%s: inherited schedule is stale; clear schedule and schedule_source", doc.Path)
	}
	if !base.AcquisitionDate.IsZero() && !a.AcquisitionDate.Equal(base.AcquisitionDate.Time) {
		return fmt.Errorf("%s: a changed acquisition date needs a source/recognition-date bridge", doc.Path)
	}
	if base.AcquisitionJournal != "" && a.AcquisitionJournal != base.AcquisitionJournal {
		return fmt.Errorf("%s: acquisition source cannot change by view", doc.Path)
	}
	if a.ScheduleSource != nil {
		return fmt.Errorf("%s: recorded recipe schedules require policy replay before comparison", doc.Path)
	}
	if a.Disposal != nil {
		return fmt.Errorf("%s: disposal result ownership is not implemented", doc.Path)
	}
	start, _ := book.FiscalYearRange(out.Config.FiscalYear, out.Config.FiscalStartMonth)
	if a.AcquisitionDate.Before(start) {
		return fmt.Errorf("%s: depreciation opening state is required for an earlier acquisition", doc.Path)
	}
	if a.AcquisitionDate.After(out.Horizon) {
		return nil
	}
	acquisition := ""
	for _, j := range out.Journals {
		if strings.TrimSuffix(filepath.Base(j.FilePath), ".md") == strings.TrimSuffix(strings.Trim(a.AcquisitionJournal, "[]"), ".md") {
			if acquisition != "" {
				return fmt.Errorf("%s: acquisition_journal reference is ambiguous", doc.Path)
			}
			acquisition = j.FilePath
		}
	}
	if acquisition == "" {
		return fmt.Errorf("%s: acquisition_journal must identify an included source journal", doc.Path)
	}
	for _, j := range out.Journals {
		if j.FilePath != acquisition {
			continue
		}
		payment := func(j book.Journal) []book.JournalLine {
			var credits []book.JournalLine
			for _, l := range j.Lines {
				if l.Credit > 0 {
					credits = append(credits, l)
				}
			}
			return credits
		}
		before, after := payment(sources[acquisition]), payment(j)
		if len(before) != 1 || len(after) != 1 || before[0].Account != after[0].Account || before[0].Credit != after[0].Credit || before[0].Unit != "" || after[0].Unit != "" {
			return fmt.Errorf("%s: acquisition must preserve its observed payment leg", doc.Path)
		}
	}
	key := acquisition + "\x00" + a.AssetAccount
	if acquisitionOwners[key] {
		return fmt.Errorf("%s: another asset already owns this acquisition/account", doc.Path)
	}
	acquisitionOwners[key] = true
	capitalized := int64(0)
	expensed := int64(0)
	// Typed as the statements type them: listed, else by the nearest listed
	// parent or the prefix (a lenient book's unlisted accounts).
	var types map[string]book.AccountType
	if chart != nil {
		types = accounting.ChartTypes(chart.Accounts)
	}
	for _, j := range out.Journals {
		for _, l := range j.Lines {
			if j.FilePath == acquisition {
				if accounting.Classify(l.Account, types) == book.AccountExpense {
					expensed += l.Debit - l.Credit
				}
			}
			if j.FilePath == acquisition && l.Account == a.AssetAccount {
				capitalized += l.Debit - l.Credit
			}
			if l.Account == a.AccumulatedDepreciationAccount && !strings.Contains(j.FilePath, "#depreciation/") {
				return fmt.Errorf("%s: existing depreciation needs explicit result ownership before comparison", doc.Path)
			}
		}
	}
	// Expense-at-acquisition is distinct from capitalize-then-write-off.
	if capitalized == 0 {
		if expensed != a.AcquisitionCost {
			return fmt.Errorf("%s: neither capitalization nor full acquisition expense reconciles", doc.Path)
		}
		out.Depreciation[doc.Path] = 0
		return nil
	}
	if capitalized != a.AcquisitionCost {
		return fmt.Errorf("%s: recognized basis does not reconcile to acquisition journal", doc.Path)
	}
	schedule, err := asset.ComputeSchedule(a)
	if err != nil {
		return err
	}
	out.Depreciation[doc.Path] = 0 // A successful zero charge differs from a missing calculation.
	for _, entry := range schedule.Entries {
		date := entry.Period.AddDate(0, 1, -1)
		if date.Before(start) || date.After(out.Horizon) || entry.Amount == 0 {
			continue
		}
		j := book.Journal{SchemaVersion: book.SchemaVersion, Date: book.Date{Time: date}, Status: book.StatusDraft, FilePath: doc.Path + "#depreciation/" + entry.Period.Format("2006-01"), Lines: []book.JournalLine{
			{Account: a.DepreciationExpenseAccount, Side: book.SideDebit, Debit: entry.Amount},
			{Account: a.AccumulatedDepreciationAccount, Side: book.SideCredit, Credit: entry.Amount},
		}}
		out.Journals = append(out.Journals, j)
		out.Depreciation[doc.Path] += entry.Amount
	}
	return nil
}
