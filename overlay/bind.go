package overlay

import (
	"github.com/irisbooks/iris/book"
)

// The bindings: what an overlay sees. Each Go type becomes a map keyed
// exactly as the file is written (yaml field names), so an author reads
// the record and writes the rule. Universal scalars are always present
// (a line with no debit reads 0, a missing string reads ''); dates and
// optional structures are present only when set, so `has()` answers
// "is it recorded"; concern fields the engine does not model (toku_rei,
// tax:, consumption_tax:) come through from Extra as written.
//
// This is a public contract (BindingsVersion). Version 4 excludes host-owned
// lifecycle metadata, including nested extension data.
// Version 5 adds the explicit scalar preparation contract and line.lot.

func bindBook(c book.Config) map[string]any {
	m := make(map[string]any, len(c.Extra)+12)
	for k, v := range recordFacts(c.Extra, "").(map[string]any) {
		m[k] = v
	}
	m["schema_version"] = c.SchemaVersion
	m["book_id"] = c.BookID
	m["name"] = c.Name
	m["region"] = c.Region
	m["overlay"] = c.Overlay
	m["overlays"] = c.Overlays
	m["language"] = c.Language
	m["currency"] = c.Currency
	m["scale"] = c.Scale
	m["fiscal_start_month"] = c.FiscalStartMonth
	m["fiscal_year"] = c.FiscalYear
	m["strict_accounts"] = c.StrictAccountsEnabled()
	units := make([]any, 0, len(c.Units))
	for _, u := range c.Units {
		units = append(units, map[string]any{"symbol": u.Symbol, "scale": int64(u.Scale)})
	}
	m["units"] = units
	return m
}

func bindAsset(a book.Asset) map[string]any {
	m := make(map[string]any, len(a.Extra)+14)
	for k, v := range recordFacts(a.Extra, "").(map[string]any) {
		m[k] = v
	}
	m["schema_version"] = a.SchemaVersion
	m["name"] = a.Name
	m["category"] = a.Category
	if !a.AcquisitionDate.IsZero() {
		m["acquisition_date"] = a.AcquisitionDate.Time
	}
	m["acquisition_cost"] = a.AcquisitionCost
	m["salvage_value"] = a.SalvageValue
	m["useful_life_months"] = a.UsefulLifeMonths
	m["method"] = string(a.Method)
	if len(a.Schedule) > 0 {
		rows := make([]any, len(a.Schedule))
		for i, r := range a.Schedule {
			rows[i] = map[string]any{"period": r.Period.Format("2006-01"), "amount": r.Amount}
		}
		m["schedule"] = rows
	}
	if a.ScheduleSource != nil {
		m["schedule_source"] = map[string]any{
			"overlay": a.ScheduleSource.Overlay, "recipe": a.ScheduleSource.Recipe,
			"bindings": a.ScheduleSource.Bindings, "params": recordFacts(a.ScheduleSource.Params, ""),
		}
	}
	m["asset_account"] = a.AssetAccount
	m["depreciation_expense_account"] = a.DepreciationExpenseAccount
	m["accumulated_depreciation_account"] = a.AccumulatedDepreciationAccount
	m["acquisition_journal"] = a.AcquisitionJournal
	if a.Disposal != nil {
		d := map[string]any{"proceeds": a.Disposal.Proceeds, "journal": a.Disposal.Journal}
		if !a.Disposal.Date.IsZero() {
			d["date"] = a.Disposal.Date.Time
		}
		m["disposal"] = d
	}
	return m
}

func bindJournal(j book.Journal) map[string]any {
	lines := make([]any, len(j.Lines))
	for i, l := range j.Lines {
		lines[i] = bindLine(l)
	}
	tags := make([]any, len(j.Tags))
	for i, t := range j.Tags {
		tags[i] = t
	}
	m := map[string]any{
		"schema_version": j.SchemaVersion,
		"payee":          j.Payee,
		"tags":           tags,
		"lines":          lines,
	}
	if !j.Date.IsZero() {
		m["date"] = j.Date.Time
	}
	return m
}

func bindLine(l book.JournalLine) map[string]any {
	m := make(map[string]any, len(l.Extra)+6)
	for k, v := range recordFacts(l.Extra, "").(map[string]any) {
		m[k] = v
	}
	m["account"] = l.Account
	m["debit"] = l.Debit
	m["credit"] = l.Credit
	m["quantity"] = l.Quantity
	m["unit"] = l.Unit
	m["memo"] = l.Memo
	m["side"] = string(l.Side)
	m["lot"] = l.Lot
	return m
}
