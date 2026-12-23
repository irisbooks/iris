// Package ledger resolves a book's accounting view before local comparison
// arithmetic. It does not persist results, approve them, or read files.
package ledger

import (
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/asset"
	"github.com/irisbooks/iris/accounting/inventory"
	"github.com/irisbooks/iris/accounting/positions"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
	"github.com/irisbooks/iris/money"
	"github.com/irisbooks/iris/validate"
)

type Inputs struct {
	Config   *booktext.Document
	Journals []*booktext.Document
	Assets   []*booktext.Document
	Chart    *accounting.Chart
}
type Selection struct {
	Views         []string
	ViewConflicts booktext.ViewConflictPolicy
	Mode          accounting.ReportMode
	Horizon       time.Time
	IncludeDrafts bool
}
type Result struct {
	Views         []string
	ViewConflicts booktext.ViewConflictPolicy
	Mode          accounting.ReportMode
	Config        book.Config
	Horizon       time.Time
	Journals      []book.Journal
	// AfterYear are the entries, by path, dated after the fiscal year that the
	// mode would otherwise count. They belong to the next year's book.
	AfterYear []string
	// Inventory is grouped by account then unit. Disposal Gain is the
	// correction from recorded to selected cost, not execution proceeds gain.
	Inventory    map[string]map[string]inventory.Result
	Depreciation map[string]int64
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
		selection.ViewConflicts = booktext.ViewConflictsError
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
	if err := accounting.CheckTotals(result.Journals); err != nil {
		return Result{}, err
	}
	return result, nil
}

func buildView(in Inputs, set booktext.ViewSet, names []string, selection Selection, identity *book.Config) (Result, error) {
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
	settings, declared, err := positions.ReadSettings(cfg)
	if err != nil {
		return Result{}, err
	}
	if declared && selection.Mode == accounting.Approved {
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
		if !j.Date.Before(end) {
			if j.Status == book.StatusPosted || selection.IncludeDrafts {
				out.AfterYear = append(out.AfterYear, doc.Path)
			}
			continue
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
		if j.Date.Before(start) {
			return Result{}, fmt.Errorf("%s: journal date outside fiscal year", doc.Path)
		}
		if j.Status != book.StatusPosted && j.Status != book.StatusDraft {
			return Result{}, fmt.Errorf("%s: invalid journal status", doc.Path)
		}
		if issues := book.JournalIssues(j); len(issues) > 0 {
			return Result{}, issues[0].In(doc.Path)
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
		// An omitted selector covers the asset accounts that actually carry
		// commodities. Explicit selectors retain their narrower scope.
		if len(settings.Accounts) == 0 {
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
				if account == settings.GainAccount {
					return Result{}, fmt.Errorf("inventory accounts must differ from gain_account")
				}
				settings.Accounts = append(settings.Accounts, account)
			}
			sort.Strings(settings.Accounts)
		}
		out.Inventory = map[string]map[string]inventory.Result{}
		// Settings without accounts would cover every account, not none.
		if len(settings.Accounts) > 0 {
			if err := calculateInventory(&out, settings, sources); err != nil {
				return Result{}, err
			}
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

// Preserve movements and acquisition amounts while allowing a view to split
// disposal allocations or change their carrying costs. All other monetary
// lines except the configured gain account must retain their amounts.
func reconcileInventorySource(source, effective book.Journal, settings positions.Settings) error {
	type key struct {
		account, unit string
		side          book.Side
	}
	type totals struct{ amount, quantity int64 }
	observed := func(j book.Journal) (map[key]totals, error) {
		out := map[key]totals{}
		for _, l := range j.Lines {
			if l.Account == settings.GainAccount && l.Unit == "" {
				continue
			}
			k := key{l.Account, l.Unit, l.Side}
			v := out[k]
			amount := l.Debit + l.Credit
			if settings.Covers(positions.Key{Account: l.Account, Unit: l.Unit}) && l.Side == book.SideCredit {
				amount = 0 // Disposal carrying amounts are calculation outputs.
			}
			var err error
			if v.amount, err = money.Add(v.amount, amount); err != nil {
				return nil, err
			}
			if v.quantity, err = money.Add(v.quantity, l.Quantity); err != nil {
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

func calculateInventory(out *Result, settings positions.Settings, sources map[string]book.Journal) error {
	var selected []book.Journal
	for _, j := range out.Journals {
		source := sources[j.FilePath]
		owned := false
		for _, l := range append(append([]book.JournalLine(nil), source.Lines...), j.Lines...) {
			owned = owned || settings.Covers(positions.Key{Account: l.Account, Unit: l.Unit})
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
		if err := reconcileInventorySource(source, j, settings); err != nil {
			return err
		}
		selected = append(selected, source)
	}
	held, _, err := positions.Replay(out.Config, settings, selected, settings.Covers)
	if err != nil {
		return err
	}
	allocations := map[string]inventory.Disposal{}
	for _, k := range positions.SortedKeys(held) {
		p := held[k]
		if p.Opening != nil && !p.Opening.Known {
			return fmt.Errorf("opening %s in %s has no acquisition cost; add its opening_inventory entry in config/book.yaml with the cost and remaining lots to calculate disposals (iris yearend writes it; in a book you start with existing holdings, add it yourself)", k.Unit, k.Account)
		}
		if out.Inventory[k.Account] == nil {
			out.Inventory[k.Account] = map[string]inventory.Result{}
		}
		out.Inventory[k.Account][k.Unit] = p.Result
		// The reference amount is the recorded carrying cost, so a
		// disposal's gain is a correction, not a realized gain.
		for _, d := range p.Result.Disposals {
			allocations[d.Source] = d
		}
	}
	for i, j := range out.Journals {
		var replacements []book.JournalLine
		var cost int64
		for ix, source := range sources[j.FilePath].Lines {
			d, ok := allocations[positions.Source(j.FilePath, ix)]
			if !ok {
				continue
			}
			var err error
			if cost, err = money.Add(cost, d.Cost); err != nil {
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
			if settings.Covers(positions.Key{Account: l.Account, Unit: l.Unit}) && l.Side == book.SideCredit {
				var err error
				if recordedCost, err = money.Add(recordedCost, l.Credit); err != nil {
					return err
				}
				continue
			}
			lines = append(lines, l)
		}
		lines = append(lines, replacements...)
		var err error
		j.Lines, err = correctGain(lines, settings.GainAccount, recordedCost-cost)
		if err != nil {
			return err
		}
		j.Status = book.StatusDraft
		out.Journals[i] = j
	}
	return nil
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
		correction, err = money.Add(line.Credit-line.Debit, correction)
		if err != nil {
			return nil, err
		}
	}
	line.Debit, line.Credit = 0, 0
	if correction > 0 {
		line.Side, line.Credit = book.SideCredit, correction
	} else {
		debit, err := money.Neg(correction)
		if err != nil {
			return nil, err
		}
		line.Side, line.Debit = book.SideDebit, debit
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

func depreciate(out *Result, doc *booktext.Document, set booktext.ViewSet, chart *accounting.Chart, acquisitionOwners map[string]bool, sources map[string]book.Journal) error {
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
