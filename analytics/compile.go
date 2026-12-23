package analytics

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/inventory"
	"github.com/irisbooks/iris/accounting/networth"
	"github.com/irisbooks/iris/accounting/positions"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/money"
)

type position struct {
	state              State
	native, reporting  inventory.State
	known, nativeKnown bool
	method             inventory.Method
}

// Compile replays each annual book independently from its own opening state.
// A book contributes only within its fiscal year. No source is mutated.
// Compile is strict: a book that can't be compiled fails the whole run. Use it
// where every book given must count (one book's own figures).
func Compile(in Input) (Dataset, error) {
	out, err := CompileAvailable(in)
	if err == nil && len(out.Unreadable) > 0 {
		err = out.Unreadable[0].cause
	}
	return out, err
}

// CompileAvailable leaves out a book that can't be compiled and names it in
// Dataset.Unreadable, so one book never takes the others' figures down with
// it. The books left compile exactly as they would without it. An error is
// for the run as a whole (currency, prices, a repeated book).
func CompileAvailable(in Input) (Dataset, error) {
	out := Dataset{Prices: append([]Price(nil), in.Prices...), Openings: map[string][]book.InventoryOpening{}}
	if book.CheckCurrencyScale(in.Scale) != nil {
		return out, fmt.Errorf("valid reporting currency and scale are required")
	}
	if in.GeneratedAt.IsZero() {
		return out, fmt.Errorf("generation timestamp is required")
	}
	out.Generation = []Generation{{SchemaVersion, in.GeneratedAt.UTC().Format(time.RFC3339Nano), in.Currency, in.Scale}}
	seenPrices := map[string]bool{}
	for _, p := range in.Prices {
		k := p.Unit + "\x00" + p.Currency + "\x00" + p.Date
		_, err := time.Parse("2006-01-02", p.Date)
		if err != nil || p.Price.Sign() <= 0 || seenPrices[k] {
			return out, fmt.Errorf("invalid or duplicate price %s", k)
		}
		seenPrices[k] = true
	}
	books := append([]Book(nil), in.Books...)
	unreadable := func(b Book, cause error) {
		out.Unreadable = append(out.Unreadable, Unreadable{BookID: b.Config.BookID, Name: b.Config.Name, FiscalYear: b.Config.FiscalYear, Detail: cause.Error(), Reason: b.Excluded, cause: cause})
	}
	check := func(b Book) error {
		if b.Unreadable != "" {
			return errors.New(b.Unreadable)
		}
		if _, named := b.Config.Extra["views"]; named {
			return fmt.Errorf("book %s declares accounting views, which have comparison figures only (iris report --mode comparison)", b.Config.BookID)
		}
		if b.Config.FiscalYear == 0 {
			return fmt.Errorf("fiscal year is required")
		}
		return accounting.CheckTotals(b.Journals)
	}
	seenBooks := map[string]bool{}
	readable := books[:0:0]
	for _, b := range books {
		if b.Config.BookID == "" {
			return out, fmt.Errorf("book ID is required")
		}
		if seenBooks[b.Config.BookID] {
			return out, fmt.Errorf("duplicate book %s", b.Config.BookID)
		}
		seenBooks[b.Config.BookID] = true
		b.Journals = throughYearEnd(b.Config, b.Journals)
		if err := check(b); err != nil {
			unreadable(b, err)
			continue
		}
		readable = append(readable, b)
	}
	books = readable
	// A selection with nothing to value needs no currency.
	if in.Currency == "" && len(books) > 0 {
		return out, fmt.Errorf("valid reporting currency and scale are required")
	}
	sort.Slice(books, func(i, j int) bool {
		if books[i].Config.FiscalYear != books[j].Config.FiscalYear {
			return books[i].Config.FiscalYear < books[j].Config.FiscalYear
		}
		return books[i].Config.BookID < books[j].Config.BookID
	})
	sequence := 0
	var extraBytes int64
	compileBook := func(b Book) error {
		c := b.Config
		appendFields := func(kind, path string, line int, extra map[string]any) error {
			raw, err := book.EncodeExtraJSON(extra)
			if err != nil {
				return fmt.Errorf("%s: %s line %d extension data: %w", c.BookID, path, line, err)
			}
			valueText, err := fieldValueText(raw)
			if err != nil {
				return fmt.Errorf("%s: %s line %d field text: %w", c.BookID, path, line, err)
			}
			extraBytes += int64(len(raw) + len(valueText) + len(path) + len(c.BookID) + 64)
			if extraBytes > 64<<20 {
				return fmt.Errorf("analytics extension data exceeds 64 MiB budget")
			}
			out.RecordFields = append(out.RecordFields, RecordFields{BookID: c.BookID, Kind: kind, Path: path, LineIndex: line, Extra: raw, ValueText: valueText})
			return nil
		}
		if err := appendFields("book", book.FileBook, -1, c.Extra); err != nil {
			return err
		}
		assets := append([]book.Asset(nil), b.Assets...)
		sort.Slice(assets, func(i, j int) bool { return assets[i].FilePath < assets[j].FilePath })
		seenAssets := map[string]bool{}
		for _, asset := range assets {
			if !strings.HasPrefix(asset.FilePath, book.DirAssets+"/") || !strings.HasSuffix(asset.FilePath, ".md") || seenAssets[asset.FilePath] {
				return fmt.Errorf("invalid or duplicate passive asset path %s", asset.FilePath)
			}
			seenAssets[asset.FilePath] = true
			if err := appendFields("asset", asset.FilePath, -1, asset.Extra); err != nil {
				return err
			}
		}
		// In path order like the assets, so the order the journals were
		// read in doesn't change the rows (I4).
		byPath := append([]book.Journal(nil), b.Journals...)
		sort.SliceStable(byPath, func(i, j int) bool { return byPath[i].FilePath < byPath[j].FilePath })
		for _, journal := range byPath {
			if journal.Status != book.StatusPosted {
				continue
			}
			for index, line := range journal.Lines {
				if err := appendFields("journal_line", journal.FilePath, index, line.Extra); err != nil {
					return err
				}
			}
		}
		held := map[positions.Key]*position{}
		start, end := book.FiscalYearRange(c.FiscalYear, c.FiscalStartMonth)
		settings, _, err := positions.ReadSettings(c)
		if err != nil {
			return fmt.Errorf("%s: %w", c.BookID, err)
		}
		firstState := len(out.States)
		chart := map[string]book.AccountType{}
		owners := []string{}
		contra := map[string]bool{}
		for _, a := range b.Chart.Accounts {
			chart[a.Path] = a.Type
			if a.Contra != "" {
				contra[a.Path] = true
			}
			if a.Owner {
				owners = append(owners, a.Path)
			}
		}
		tracked := func(account string) bool {
			typ := accounting.Classify(account, chart)
			if typ != book.AccountAsset && typ != book.AccountLiability {
				return false
			}
			for _, owner := range owners {
				if account == owner || strings.HasPrefix(account, owner+":") {
					return false
				}
			}
			return true
		}
		journals := positions.Ordered(b.Journals)
		originalLines := map[string][]int{}
		// A monetary carrying adjustment may precede its quantity line in an
		// opening journal. Resolve units first without mutating source records.
		for i := range journals {
			source := journals[i].Lines
			order := make([]int, len(source))
			for n := range order {
				order[n] = n
			}
			sort.SliceStable(order, func(a, b int) bool {
				return source[order[a]].Unit != "" && source[order[b]].Unit == ""
			})
			originalLines[journals[i].FilePath] = order
			lines := make([]book.JournalLine, len(order))
			for n, original := range order {
				lines[n] = source[original]
			}
			journals[i].Lines = lines
		}
		seen := map[string]bool{}
		var posted []book.Journal
		for _, j := range journals {
			if j.Status != book.StatusPosted {
				continue
			}
			if seen[j.FilePath] || j.FilePath == "" {
				return fmt.Errorf("%s: duplicate or missing journal path", c.BookID)
			}
			seen[j.FilePath] = true
			if j.Date.Before(start) {
				return fmt.Errorf("%s: %s is outside its fiscal year", c.BookID, j.FilePath)
			}
			if issues := book.JournalIssues(j); len(issues) > 0 {
				return issues[0].In(j.FilePath)
			}
			posted = append(posted, j)
		}
		opening, err := positions.CarriedIn(c, posted, func(k positions.Key) bool { return tracked(k.Account) })
		if err != nil {
			return err
		}
		if err := positions.CheckOpenings(c, opening); err != nil {
			return fmt.Errorf("%s: %w", c.BookID, err)
		}
		if err := normalizeOpening(c, opening); err != nil {
			return err
		}
		{
			for _, k := range positions.SortedKeys(opening) {
				l := opening[k]
				unitScale := 0
				if k.Unit != "" {
					u, ok := c.UnitTable().Lookup(k.Unit)
					if !ok || book.CheckUnitScale(u.Scale) != nil {
						return fmt.Errorf("invalid opening unit %s", k.Unit)
					}
					unitScale = u.Scale
				}
				method := settings.MethodFor(c, k)
				p := &position{known: true, nativeKnown: true, method: method, state: State{BookID: c.BookID, Account: k.Account, Unit: k.Unit, Date: start.Format("2006-01-02"), Currency: c.Currency, Scale: c.Scale, UnitScale: unitScale, Quantity: l.Quantity, CarryingValue: l.Amount, BasisCurrency: in.Currency, Kind: string(accounting.Classify(k.Account, chart)), Contra: contra[k.Account], Source: book.TagOpeningBalance, StaleAfter: end.AddDate(0, 0, -1).Format("2006-01-02")}}
				if k.Unit != "" {
					p.state.InventoryMethod = string(p.method)
					seedOpening(p, c, k, in)
					if p.known {
						v := inventoryCost(p.reporting)
						p.state.AcquisitionCost = &v
					} else {
						out.Coverage = append(out.Coverage, Coverage{c.BookID, k.Account, k.Unit, p.state.Date, "acquisition opening basis unavailable", book.TagOpeningBalance})
					}
				}
				held[k] = p
				sequence++
				p.state.Sequence = sequence
				out.States = append(out.States, p.state)
			}
		}
		for _, j := range journals {
			if j.Status != book.StatusPosted {
				continue
			}
			for i, l := range j.Lines {
				date := j.Date.Format("2006-01-02")
				open := j.HasTag(book.TagOpeningBalance)
				out.Lines = append(out.Lines, Line{c.BookID, j.FilePath, date, l.Account, l.Unit, l.Debit, l.Credit, positions.SignedQuantity(l), open, originalLines[j.FilePath][i]})
				if !tracked(l.Account) || open {
					continue
				}
				key := positions.Key{Account: l.Account, Unit: l.Unit}
				if l.Unit == "" && held[key] == nil {
					if target, ok := unitPosition(held, l.Account); ok {
						key = target
					} else {
						count := 0
						for k := range held {
							if k.Account == l.Account && k.Unit != "" {
								count++
							}
						}
						if count > 1 {
							return fmt.Errorf("%s: amount-only adjustment has multiple possible holdings", j.FilePath)
						}
					}
				}
				p := held[key]
				if p == nil {
					scale := 0
					if key.Unit != "" {
						u, ok := c.UnitTable().Lookup(key.Unit)
						if !ok {
							return fmt.Errorf("unknown unit %s", key.Unit)
						}
						scale = u.Scale
						if book.CheckUnitScale(scale) != nil {
							return fmt.Errorf("unsupported unit precision")
						}
					}
					method := settings.MethodFor(c, key)
					p = &position{known: true, nativeKnown: true, method: method, state: State{BookID: c.BookID, Account: key.Account, Unit: key.Unit, Currency: c.Currency, Scale: c.Scale, UnitScale: scale, BasisCurrency: in.Currency, Kind: string(accounting.Classify(l.Account, chart)), Contra: contra[l.Account]}}
					if key.Unit != "" {
						p.state.InventoryMethod = string(p.method)
					}
					held[key] = p
				}
				var err error
				p.state.CarryingValue, err = money.Add(p.state.CarryingValue, l.Debit-l.Credit)
				if err != nil {
					return err
				}
				if l.Unit != "" {
					p.state.Quantity, err = money.Add(p.state.Quantity, positions.SignedQuantity(l))
					if err != nil {
						return err
					}
					if p.state.Quantity < 0 {
						return fmt.Errorf("%s: short positions require explicit support", j.FilePath)
					}
					method := p.method
					trade := positions.Trade(c.FiscalYear, j, originalLines[j.FilePath][i], l, method, sequence)
					if !trade.Buy {
						trade.Amount = 0 // States carry cost only; no gain is taken here.
					}
					replay, e := inventory.Replay([]inventory.Trade{trade}, p.native, method)
					if e != nil {
						return fmt.Errorf("%s: %w", j.FilePath, e)
					}
					p.native = replay.State
					converted, ok := convertAt(trade.Amount, c.Currency, c.Scale, in.Currency, in.Scale, date, in.Prices)
					if !ok {
						p.known = false
					}
					trade.Amount = converted
					replay, e = inventory.Replay([]inventory.Trade{trade}, p.reporting, method)
					if e != nil {
						return fmt.Errorf("%s: %w", j.FilePath, e)
					}
					p.reporting = replay.State
					if p.state.Quantity == 0 {
						p.known, p.nativeKnown = true, true
					}
					if p.known {
						v := inventoryCost(p.reporting)
						p.state.AcquisitionCost = &v
					} else {
						p.state.AcquisitionCost = nil
						out.Coverage = append(out.Coverage, Coverage{c.BookID, key.Account, key.Unit, date, "acquisition basis unavailable; provide opening basis", j.FilePath})
					}
				}
				p.state.BookID = c.BookID
				p.state.Date = date
				p.state.Source = j.FilePath
				p.state.StaleAfter = end.AddDate(0, 0, -1).Format("2006-01-02")
				sequence++
				p.state.Sequence = sequence
				out.States = append(out.States, p.state)
			}
		}
		for _, k := range positions.SortedKeys(held) {
			p := held[k]
			if k.Unit != "" && p.state.Quantity > 0 {
				carrying := p.state.CarryingValue
				o := book.InventoryOpening{Account: k.Account, Unit: k.Unit, Method: string(p.method), Quantity: p.state.Quantity, CarryingValueMinor: &carrying}
				if p.nativeKnown {
					v := inventoryCost(p.native)
					o.AcquisitionCostMinor = &v
				}
				for _, lot := range p.native.Lots {
					if !p.nativeKnown {
						break
					}
					o.Lots = append(o.Lots, book.InventoryOpeningLot{ID: lot.ID, Date: book.Date{Time: lot.AcquiredAt}, Quantity: lot.Quantity, CostMinor: lot.Cost})
				}
				out.Openings[c.BookID] = append(out.Openings[c.BookID], o)
			}
		}
		from := start.Format("2006-01-02")
		if len(out.States) > firstState {
			from = out.States[firstState].Date
		}
		out.Sources = append(out.Sources, Source{BookID: c.BookID, Name: c.Name, FiscalYear: c.FiscalYear, Revision: b.Revision, From: from, Until: end.Format("2006-01-02")})
		return nil
	}
	for _, b := range books {
		// A failed book leaves nothing behind: its rows go, and the counters
		// the next book's ordering depends on return to where they were.
		fields, states, lines, coverage, seq, extra := len(out.RecordFields), len(out.States), len(out.Lines), len(out.Coverage), sequence, extraBytes
		if err := compileBook(b); err != nil {
			out.RecordFields, out.States, out.Lines, out.Coverage = out.RecordFields[:fields], out.States[:states], out.Lines[:lines], out.Coverage[:coverage]
			delete(out.Openings, b.Config.BookID)
			sequence, extraBytes = seq, extra
			unreadable(b, err)
		}
	}
	sort.Slice(out.Unreadable, func(i, j int) bool { return out.Unreadable[i].BookID < out.Unreadable[j].BookID })
	for id := range out.Openings {
		sort.Slice(out.Openings[id], func(i, j int) bool {
			a, b := out.Openings[id][i], out.Openings[id][j]
			if a.Account != b.Account {
				return a.Account < b.Account
			}
			return a.Unit < b.Unit
		})
	}
	return out, nil
}

// throughYearEnd leaves out the entries dated after the book's fiscal year:
// they are the next year's, which `iris yearend` moves to that book, and no
// date this book counts at reaches them.
func throughYearEnd(c book.Config, journals []book.Journal) []book.Journal {
	kept := make([]book.Journal, 0, len(journals))
	for _, j := range journals {
		if !AfterYear(c, j) {
			kept = append(kept, j)
		}
	}
	return kept
}

// AfterYear reports whether j is dated after the book's fiscal year, so that
// Compile leaves it out.
func AfterYear(c book.Config, j book.Journal) bool {
	if c.FiscalYear == 0 {
		return false
	}
	_, end := book.FiscalYearRange(c.FiscalYear, c.FiscalStartMonth)
	return !j.Date.Before(end)
}

func unitPosition(ps map[positions.Key]*position, account string) (positions.Key, bool) {
	var target positions.Key
	n := 0
	for k, p := range ps {
		if k.Account == account && k.Unit != "" && (p.state.Quantity != 0 || p.state.CarryingValue != 0) {
			target = k
			n++
		}
	}
	return target, n == 1
}
func inventoryCost(s inventory.State) int64 {
	if s.Pool != nil {
		return s.Pool.Cost
	}
	var cost int64
	for _, l := range s.Lots {
		cost += l.Cost
	}
	return cost
}
func convertAt(amount int64, from string, fromScale int, to string, toScale int, date string, prices []Price) (int64, bool) {
	rates := map[string]money.Decimal{}
	latest := ""
	for _, p := range prices {
		if p.Unit == from && p.Currency == to && p.Date <= date && p.Date > latest {
			rates[from] = p.Price
			latest = p.Date
		}
	}
	return networth.ConvertCurrency(amount, from, fromScale, to, toScale, rates)
}

// seedOpening starts a position at its acquisition cost, in the book's
// currency and in the reporting one.
func seedOpening(p *position, c book.Config, k positions.Key, in Input) {
	o := positions.OpeningOf(c, k, p.state.Quantity, p.method)
	p.native, p.nativeKnown = o.State, o.Known
	// Without purchase dates a cost converts only when its currency already is
	// the reporting currency; never use today's FX as cost.
	p.known = o.Known && (o.Dated || c.Currency == in.Currency)
	convert := func(cost int64, date string) int64 {
		v, ok := convertAt(cost, c.Currency, c.Scale, in.Currency, in.Scale, date, in.Prices)
		p.known = p.known && ok
		return v
	}
	if pool := o.State.Pool; pool != nil {
		p.reporting.Pool = &inventory.Pool{Quantity: pool.Quantity, Cost: convert(pool.Cost, "")}
	}
	for _, l := range o.State.Lots {
		l.Cost = convert(l.Cost, l.AcquiredAt.Format("2006-01-02"))
		p.reporting.Lots = append(p.reporting.Lots, l)
	}
	if !p.known {
		// Unknown cost still tracks quantity so later sales cannot manufacture a basis.
		p.reporting = withoutCost(p.reporting)
	}
}

func withoutCost(s inventory.State) inventory.State {
	if s.Pool != nil {
		return inventory.State{Pool: &inventory.Pool{Quantity: s.Pool.Quantity}}
	}
	lots := append([]inventory.Lot(nil), s.Lots...)
	for i := range lots {
		lots[i].Cost = 0
	}
	return inventory.State{Lots: lots}
}

// A mixed cash/unit opening is ambiguous without portable per-unit carrying
// values. Never turn its residual into fictitious cash.
func normalizeOpening(c book.Config, opening map[positions.Key]positions.Carried) error {
	known := map[positions.Key]bool{}
	for _, o := range c.OpeningInventory {
		if o.CarryingValueMinor == nil {
			continue
		}
		k, cash := positions.Key{Account: o.Account, Unit: o.Unit}, positions.Key{Account: o.Account}
		l := opening[k]
		residual, err := money.Add(l.Amount, -*o.CarryingValueMinor)
		if err != nil {
			return err
		}
		amount, err := money.Add(opening[cash].Amount, residual)
		if err != nil {
			return err
		}
		if amount != 0 {
			opening[cash] = positions.Carried{Quantity: opening[cash].Quantity, Amount: amount}
		} else {
			delete(opening, cash)
		}
		l.Amount = *o.CarryingValueMinor
		opening[k] = l
		known[k] = true
	}
	for _, k := range positions.SortedKeys(opening) {
		if k.Unit != "" && !known[k] && opening[positions.Key{Account: k.Account}].Amount != 0 {
			return fmt.Errorf("%s: ambiguous cash/unit opening for %s; provide opening_inventory carrying_value_minor", c.BookID, k.Account)
		}
	}
	return nil
}
