package analytics

import (
	"sort"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/networth"
	"github.com/irisbooks/iris/book"
)

// StatementAt lets JSON/MCP consumers value the same compiled states as the
// DuckDB semantic view. Interpretation/lot allocation has already happened.
func (d Dataset) StatementAt(at time.Time) networth.Statement {
	g := d.Generation[0]
	prices := map[string]networth.Price{}
	for _, p := range d.Prices {
		if p.Currency != g.Currency || p.Date > at.Format("2006-01-02") {
			continue
		}
		date, _ := time.Parse("2006-01-02", p.Date)
		if prior, ok := prices[p.Unit]; !ok || date.After(prior.PriceDate) {
			prices[p.Unit] = networth.Price{Unit: p.Unit, ValueMicro: p.ValueMicro, PriceDate: date, Source: p.Source}
		}
	}
	type key struct{ book, account, unit string }
	active := map[string]bool{}
	for _, source := range d.Sources {
		active[source.BookID] = source.From <= at.Format("2006-01-02") && at.Format("2006-01-02") < source.Until
	}
	selected := map[key]State{}
	for _, s := range d.States {
		if !active[s.BookID] || s.Date > at.Format("2006-01-02") {
			continue
		}
		k := key{s.BookID, s.Account, s.Unit}
		p, ok := selected[k]
		if !ok || s.Date > p.Date || s.Date == p.Date && s.Sequence > p.Sequence {
			selected[k] = s
		}
	}
	byBook := map[string][]networth.Position{}
	basis := map[string]State{}
	for _, s := range selected {
		if s.Quantity == 0 && s.CarryingValue == 0 {
			continue
		}
		byBook[s.BookID] = append(byBook[s.BookID], networth.Position{Account: s.Account, Unit: s.Unit, Quantity: s.Quantity, UnitScale: s.UnitScale, BookValue: s.CarryingValue})
		basis[s.BookID] = s
	}
	ids := []string{}
	for id := range byBook {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	statements := []networth.BookStatement{}
	for _, id := range ids {
		s := basis[id]
		statement := networth.Value(byBook[id], prices, s.Currency, s.Scale, g.Currency, g.Scale, at)
		for i, p := range statement.Positions {
			statement.Positions[i].CostMethod = selected[key{id, p.Account, p.Unit}].InventoryMethod
		}
		statements = append(statements, networth.BookStatement{BookID: id, Statement: statement})
	}
	out := networth.Aggregate(g.Currency, g.Scale, at, statements)
	opened := map[openingKey]bool{}
	for _, l := range d.Lines {
		if l.Opening {
			opened[openingKey{l.BookID, l.Account}] = true
		}
	}
	out.Diagnostics = append(out.Diagnostics, append(signDiagnostics(selected, opened), costDiagnostics(selected)...)...)
	for _, u := range d.Unreadable {
		reason := u.Reason
		if reason == "" {
			reason = networth.ExcludedUnreadable
		}
		out.Excluded = append(out.Excluded, networth.ExcludedBook{BookID: u.BookID, FiscalYear: u.FiscalYear, Reason: reason, Detail: u.Detail})
	}
	return out
}

// Only narrows the Dataset to the given books, so a reader allowed fewer books
// than the generation covers is answered from that same generation. Covers
// reports whether the generation has each book at all.
func (d Dataset) Only(ids []string) Dataset {
	keep := map[string]bool{}
	for _, id := range ids {
		keep[id] = true
	}
	out := Dataset{Generation: d.Generation, Prices: d.Prices, Openings: map[string][]book.InventoryOpening{}}
	for _, v := range d.Sources {
		if keep[v.BookID] {
			out.Sources = append(out.Sources, v)
		}
	}
	for _, v := range d.Lines {
		if keep[v.BookID] {
			out.Lines = append(out.Lines, v)
		}
	}
	for _, v := range d.States {
		if keep[v.BookID] {
			out.States = append(out.States, v)
		}
	}
	for _, v := range d.Coverage {
		if keep[v.BookID] {
			out.Coverage = append(out.Coverage, v)
		}
	}
	for _, v := range d.RecordFields {
		if keep[v.BookID] {
			out.RecordFields = append(out.RecordFields, v)
		}
	}
	for _, v := range d.Unreadable {
		if keep[v.BookID] {
			out.Unreadable = append(out.Unreadable, v)
		}
	}
	for id, v := range d.Openings {
		if keep[id] {
			out.Openings[id] = v
		}
	}
	return out
}

// Covers reports whether the generation captured the book, counted or not.
func (d Dataset) Covers(id string) bool {
	for _, v := range d.Sources {
		if v.BookID == id {
			return true
		}
	}
	for _, v := range d.Unreadable {
		if v.BookID == id {
			return true
		}
	}
	return false
}

func (d Dataset) KnownAt(at time.Time) bool {
	date := at.Format("2006-01-02")
	for _, source := range d.Sources {
		if source.From <= date && date < source.Until {
			return true
		}
	}
	return len(d.Sources) == 0
}

// openingKey names an account in one book's opening-balances entry.
type openingKey struct{ book, account string }

// signDiagnostics is the balance sheet's unusual-side check over Net Worth's
// positions: an asset standing on the credit side or a liability on the
// debit side, contra accounts aside. A position's carrying value is
// debit-positive. Each account is named once, however many books hold it,
// and counts as opened only when every book it is flagged in opens it.
func signDiagnostics[K comparable](selected map[K]State, opened map[openingKey]bool) []accounting.Diagnostic {
	flagged := map[string]bool{}
	allOpened := map[string]bool{}
	var rows []accounting.Balance
	for _, s := range selected {
		t := book.AccountType(s.Kind)
		if s.Contra || (t != book.AccountAsset && t != book.AccountLiability) {
			continue
		}
		net := s.CarryingValue
		if t == book.AccountLiability {
			net = -net
		}
		if net >= 0 {
			continue
		}
		o := opened[openingKey{s.BookID, s.Account}]
		if !flagged[s.Account] {
			flagged[s.Account] = true
			allOpened[s.Account] = o
			rows = append(rows, accounting.Balance{Account: s.Account, Type: t, Net: net})
		} else {
			allOpened[s.Account] = allOpened[s.Account] && o
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Account < rows[j].Account })
	opens := map[string]bool{}
	for account, o := range allOpened {
		if o {
			opens[account] = true
		}
	}
	return accounting.BalanceDiagnostics(rows, opens)
}

// costDiagnostics names the holdings Net Worth can't give an acquisition
// cost for, the reason 取得額 and the unrealized gain read blank.
func costDiagnostics[K comparable](selected map[K]State) []accounting.Diagnostic {
	seen := map[string]bool{}
	var accounts []string
	for _, s := range selected {
		if s.Unit == "" || s.Quantity == 0 || s.AcquisitionCost != nil || book.AccountType(s.Kind) == book.AccountLiability || seen[s.Account] {
			continue
		}
		seen[s.Account] = true
		accounts = append(accounts, s.Account)
	}
	if len(accounts) == 0 {
		return nil
	}
	sort.Strings(accounts)
	return []accounting.Diagnostic{accounting.AcquisitionCostUnknown(accounts)}
}
