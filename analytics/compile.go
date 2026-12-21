package analytics

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/inventory"
	"github.com/irisbooks/iris/accounting/networth"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/validate"
)

type positionKey struct{ account, unit string }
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
		if err != nil || p.ValueMicro <= 0 || seenPrices[k] {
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
		return nil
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
		positions := map[positionKey]*position{}
		start, end := book.FiscalYearRange(c.FiscalYear, c.FiscalStartMonth)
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
		journals := append([]book.Journal(nil), b.Journals...)
		originalLines := map[string][]int{}
		// A monetary carrying adjustment may precede its quantity line in an
		// opening journal. Resolve units first without mutating source records.
		for i := range journals {
			journals[i].Lines = append([]book.JournalLine(nil), journals[i].Lines...)
			for n := range journals[i].Lines {
				line := &journals[i].Lines[n]
				// Lots are scoped to this book's inventory. Use the original
				// line index and fiscal year so cloud IDs and unit-first sorting
				// cannot change a generated acquisition ID.
				if line.Lot == "" && line.Unit != "" && line.Debit > 0 {
					line.Lot = fmt.Sprintf("%d/%s/%d", c.FiscalYear, journals[i].FilePath, n)
				}
			}
			order := make([]int, len(journals[i].Lines))
			for n := range order {
				order[n] = n
			}
			sort.SliceStable(order, func(a, b int) bool {
				return journals[i].Lines[order[a]].Unit != "" && journals[i].Lines[order[b]].Unit == ""
			})
			originalLines[journals[i].FilePath] = order
			lines := make([]book.JournalLine, len(order))
			for n, original := range order {
				lines[n] = journals[i].Lines[original]
			}
			journals[i].Lines = lines
		}
		sort.Slice(journals, func(i, j int) bool {
			a, b := journals[i], journals[j]
			if !a.Date.Equal(b.Date.Time) {
				return a.Date.Before(b.Date.Time)
			}
			if a.HasTag(book.TagOpeningBalance) != b.HasTag(book.TagOpeningBalance) {
				return a.HasTag(book.TagOpeningBalance)
			}
			return a.FilePath < b.FilePath
		})
		seen := map[string]bool{}
		opening := map[positionKey]book.JournalLine{}
		for _, j := range journals {
			if j.Status != book.StatusPosted {
				continue
			}
			if seen[j.FilePath] || j.FilePath == "" {
				return fmt.Errorf("%s: duplicate or missing journal path", c.BookID)
			}
			seen[j.FilePath] = true
			if j.Date.Before(start) || !j.Date.Before(end) {
				return fmt.Errorf("%s: %s is outside its fiscal year", c.BookID, j.FilePath)
			}
			if issues := validate.StructuralJournalIssues(j); len(issues) > 0 {
				return fmt.Errorf("%s: %s", j.FilePath, issues[0].Message)
			}
			if j.HasTag(book.TagOpeningBalance) {
				if !j.Date.Equal(start) {
					return fmt.Errorf("%s: annual opening must be on the first day", j.FilePath)
				}
				for _, l := range j.Lines {
					if tracked(l.Account) {
						k := positionKey{l.Account, l.Unit}
						v := opening[k]
						v.Account, v.Unit = l.Account, l.Unit
						var err error
						v.Debit, err = addMoney(v.Debit, l.Debit)
						if err != nil {
							return err
						}
						v.Credit, err = addMoney(v.Credit, l.Credit)
						if err != nil {
							return err
						}
						v.Quantity, err = addMoney(v.Quantity, signedQuantity(l))
						if err != nil {
							return err
						}
						opening[k] = v
					}
				}
			}
		}
		if err := validateOpenings(c, opening); err != nil {
			return err
		}
		if err := normalizeOpening(c, opening); err != nil {
			return err
		}
		{
			keys := []positionKey{}
			for k := range opening {
				keys = append(keys, k)
			}
			sort.Slice(keys, func(i, j int) bool {
				if keys[i].account != keys[j].account {
					return keys[i].account < keys[j].account
				}
				return keys[i].unit < keys[j].unit
			})
			for _, k := range keys {
				l := opening[k]
				unitScale := 0
				if k.unit != "" {
					u, ok := c.UnitTable().Lookup(k.unit)
					if !ok || book.CheckUnitScale(u.Scale) != nil {
						return fmt.Errorf("invalid opening unit %s", k.unit)
					}
					unitScale = u.Scale
				}
				method, err := costMethod(c, k)
				if err != nil {
					return err
				}
				p := &position{known: true, nativeKnown: true, method: method, state: State{BookID: c.BookID, Account: k.account, Unit: k.unit, Date: start.Format("2006-01-02"), Currency: c.Currency, Scale: c.Scale, UnitScale: unitScale, Quantity: l.Quantity, CarryingValue: l.Debit - l.Credit, BasisCurrency: in.Currency, Kind: string(accounting.Classify(k.account, chart)), Contra: contra[k.account], Source: book.TagOpeningBalance, StaleAfter: end.AddDate(0, 0, -1).Format("2006-01-02")}}
				if k.unit != "" {
					p.state.InventoryMethod = string(p.method)
					seedOpening(p, c, k, in)
					if p.known {
						v := inventoryCost(p.reporting)
						p.state.AcquisitionCost = &v
					} else {
						out.Coverage = append(out.Coverage, Coverage{c.BookID, k.account, k.unit, p.state.Date, "acquisition opening basis unavailable", book.TagOpeningBalance})
					}
				}
				positions[k] = p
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
				out.Lines = append(out.Lines, Line{c.BookID, j.FilePath, date, l.Account, l.Unit, l.Debit, l.Credit, signedQuantity(l), open, originalLines[j.FilePath][i]})
				if !tracked(l.Account) || open {
					continue
				}
				key := positionKey{l.Account, l.Unit}
				if l.Unit == "" && positions[key] == nil {
					if target, ok := unitPosition(positions, l.Account); ok {
						key = target
					} else {
						count := 0
						for k := range positions {
							if k.account == l.Account && k.unit != "" {
								count++
							}
						}
						if count > 1 {
							return fmt.Errorf("%s: amount-only adjustment has multiple possible holdings", j.FilePath)
						}
					}
				}
				p := positions[key]
				if p == nil {
					scale := 0
					if key.unit != "" {
						u, ok := c.UnitTable().Lookup(key.unit)
						if !ok {
							return fmt.Errorf("unknown unit %s", key.unit)
						}
						scale = u.Scale
						if book.CheckUnitScale(scale) != nil {
							return fmt.Errorf("unsupported unit precision")
						}
					}
					method, err := costMethod(c, key)
					if err != nil {
						return err
					}
					p = &position{known: true, nativeKnown: true, method: method, state: State{BookID: c.BookID, Account: key.account, Unit: key.unit, Currency: c.Currency, Scale: c.Scale, UnitScale: scale, BasisCurrency: in.Currency, Kind: string(accounting.Classify(l.Account, chart)), Contra: contra[l.Account]}}
					if key.unit != "" {
						p.state.InventoryMethod = string(p.method)
					}
					positions[key] = p
				}
				var err error
				p.state.CarryingValue, err = addMoney(p.state.CarryingValue, l.Debit-l.Credit)
				if err != nil {
					return err
				}
				if l.Unit != "" {
					p.state.Quantity, err = addMoney(p.state.Quantity, signedQuantity(l))
					if err != nil {
						return err
					}
					if p.state.Quantity < 0 {
						return fmt.Errorf("%s: short positions require explicit support", j.FilePath)
					}
					amount := l.Debit
					if l.Credit > 0 {
						amount = 0
					}
					lot := l.Lot
					if lot == "" {
						lot = fmt.Sprintf("%d/%s/%d", c.FiscalYear, j.FilePath, i)
					}
					trade := inventory.Trade{Source: lot, Date: j.Date.Time, Sequence: sequence, Buy: l.Debit > 0, Quantity: l.Quantity, Amount: amount, Lot: lot}
					method := p.method
					if method == inventory.Specific && l.Credit > 0 {
						trade.Specific = []inventory.Portion{{Lot: l.Lot, Quantity: l.Quantity}}
					}
					replay, e := inventory.Replay([]inventory.Trade{trade}, p.native, method)
					if e != nil {
						return fmt.Errorf("%s: %w", j.FilePath, e)
					}
					p.native = replay.State
					converted, ok := convertAt(amount, c.Currency, c.Scale, in.Currency, in.Scale, date, in.Prices)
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
						out.Coverage = append(out.Coverage, Coverage{c.BookID, key.account, key.unit, date, "acquisition basis unavailable; provide opening basis", j.FilePath})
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
		for k, p := range positions {
			if k.unit != "" && p.state.Quantity > 0 {
				carrying := p.state.CarryingValue
				o := book.InventoryOpening{Account: k.account, Unit: k.unit, Method: string(p.method), Quantity: p.state.Quantity, CarryingValueMinor: &carrying}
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

func addMoney(a, b int64) (int64, error) {
	if b > 0 && a > math.MaxInt64-b || b < 0 && a < math.MinInt64-b {
		return 0, fmt.Errorf("analytics amount overflow")
	}
	return a + b, nil
}
func signedQuantity(l book.JournalLine) int64 {
	if l.Credit > 0 {
		return -l.Quantity
	}
	return l.Quantity
}
func unitPosition(ps map[positionKey]*position, account string) (positionKey, bool) {
	var target positionKey
	n := 0
	for k, p := range ps {
		if k.account == account && k.unit != "" && (p.state.Quantity != 0 || p.state.CarryingValue != 0) {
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
func costMethod(c book.Config, k positionKey) (inventory.Method, error) {
	method := inventory.FIFO
	for _, o := range c.OpeningInventory {
		if o.Account == k.account && o.Unit == k.unit {
			method = inventory.EffectiveMethod(inventory.Method(o.Method))
			break
		}
	}
	raw, _ := c.Extra["inventory"].(map[string]any)
	params, _ := raw["params"].(map[string]any)
	commodity, _ := params["commodity"].(string)
	accounts, _ := params["accounts"].(map[string]any)
	exact, _ := accounts["exact"].([]any)
	matches := len(exact) == 0
	for _, a := range exact {
		matches = matches || a == k.account
	}
	if matches && (commodity == "" || commodity == k.unit) {
		if value := params["method"]; value != nil {
			m, ok := value.(string)
			if !ok {
				return "", fmt.Errorf("%s: inventory method must be a string", c.BookID)
			}
			if m != "" {
				method = inventory.Method(m)
			}
		}
	}
	if method != inventory.FIFO && method != inventory.Specific && method != inventory.MovingAverage {
		return "", fmt.Errorf("%s: unsupported inventory method %q", c.BookID, method)
	}
	return method, nil
}
func convertAt(amount int64, from string, fromScale int, to string, toScale int, date string, prices []Price) (int64, bool) {
	rates := map[string]int64{}
	latest := ""
	for _, p := range prices {
		if p.Unit == from && p.Currency == to && p.Date <= date && p.Date > latest {
			rates[from] = p.ValueMicro
			latest = p.Date
		}
	}
	return networth.ConvertCurrency(amount, from, fromScale, to, toScale, rates)
}
func seedOpening(p *position, c book.Config, k positionKey, in Input) {
	p.known, p.nativeKnown = false, false
	var found *book.InventoryOpening
	for i := range c.OpeningInventory {
		o := &c.OpeningInventory[i]
		if o.Account == k.account && o.Unit == k.unit {
			if found != nil {
				return
			}
			found = o
		}
	}
	if found == nil || found.Quantity != p.state.Quantity || found.AcquisitionCostMinor == nil || *found.AcquisitionCostMinor < 0 {
		p.native = unknownOpening(p.method, p.state.Quantity, c)
		p.reporting = unknownOpening(p.method, p.state.Quantity, c)
		return
	}
	p.nativeKnown = true
	method := p.method
	if method == inventory.MovingAverage || len(found.Lots) == 0 {
		if method == inventory.MovingAverage {
			p.native = inventory.State{Pool: &inventory.Pool{Quantity: found.Quantity, Cost: *found.AcquisitionCostMinor}}
		} else {
			p.native = inventory.State{Lots: []inventory.Lot{{ID: "opening", AcquiredAt: mustDate("", c), Quantity: found.Quantity, Cost: *found.AcquisitionCostMinor}}}
		}
		// A pool without acquisition dates can be converted only when its basis
		// currency already is the reporting currency; never use today's FX as cost.
		if c.Currency == in.Currency {
			v, ok := convertAt(*found.AcquisitionCostMinor, c.Currency, c.Scale, in.Currency, in.Scale, "", in.Prices)
			if ok {
				if method == inventory.MovingAverage {
					p.reporting = inventory.State{Pool: &inventory.Pool{Quantity: found.Quantity, Cost: v}}
				} else {
					p.reporting = inventory.State{Lots: []inventory.Lot{{ID: "opening", AcquiredAt: mustDate("", c), Quantity: found.Quantity, Cost: v}}}
				}
				p.known = true
			}
		}
	} else {
		var qty, cost int64
		p.known = true
		for i, l := range found.Lots {
			qty += l.Quantity
			cost += l.CostMinor
			p.native.Lots = append(p.native.Lots, inventory.Lot{ID: l.ID, AcquiredAt: l.Date.Time, Sequence: i, Quantity: l.Quantity, Cost: l.CostMinor})
			v, ok := convertAt(l.CostMinor, c.Currency, c.Scale, in.Currency, in.Scale, l.Date.Format("2006-01-02"), in.Prices)
			p.known = p.known && ok
			p.reporting.Lots = append(p.reporting.Lots, inventory.Lot{ID: l.ID, AcquiredAt: l.Date.Time, Sequence: i, Quantity: l.Quantity, Cost: v})
		}
		if qty != found.Quantity || cost != *found.AcquisitionCostMinor {
			p.known = false
		}
	}
	if !p.known {
		p.reporting = unknownOpening(p.method, p.state.Quantity, c)
	}
}
func mustDate(s string, c book.Config) time.Time {
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t
	}
	t, _ := book.FiscalYearRange(c.FiscalYear, c.FiscalStartMonth)
	return t
}

// Unknown cost still tracks quantity so later sales cannot manufacture a basis.
func unknownOpening(method inventory.Method, quantity int64, c book.Config) inventory.State {
	if method == inventory.MovingAverage {
		return inventory.State{Pool: &inventory.Pool{Quantity: quantity}}
	}
	return inventory.State{Lots: []inventory.Lot{{ID: "unknown-opening", AcquiredAt: mustDate("", c), Quantity: quantity}}}
}
func validateOpenings(c book.Config, opening map[positionKey]book.JournalLine) error {
	seen := map[positionKey]bool{}
	start, _ := book.FiscalYearRange(c.FiscalYear, c.FiscalStartMonth)
	for _, o := range c.OpeningInventory {
		k := positionKey{o.Account, o.Unit}
		if o.CarryingValueMinor != nil && *o.CarryingValueMinor < 0 {
			return fmt.Errorf("%s: invalid negative opening carrying value", c.BookID)
		}
		if seen[k] || o.Unit == "" || o.Quantity <= 0 || opening[k].Quantity != o.Quantity {
			return fmt.Errorf("%s: invalid or duplicate acquisition opening %s/%s", c.BookID, o.Account, o.Unit)
		}
		seen[k] = true
		if o.Method != "" && o.Method != string(inventory.FIFO) && o.Method != string(inventory.Specific) && o.Method != string(inventory.MovingAverage) {
			return fmt.Errorf("%s: unsupported inventory method %s", c.BookID, o.Method)
		}
		if o.AcquisitionCostMinor == nil {
			if len(o.Lots) > 0 {
				return fmt.Errorf("%s: opening lots require acquisition cost", c.BookID)
			}
			continue
		}
		if *o.AcquisitionCostMinor < 0 || o.Method == string(inventory.MovingAverage) && len(o.Lots) > 0 {
			return fmt.Errorf("%s: invalid acquisition opening cost or pool", c.BookID)
		}
		var quantity, cost int64
		ids := map[string]bool{}
		for _, l := range o.Lots {
			if l.ID == "" || ids[l.ID] || l.Quantity <= 0 || l.CostMinor < 0 || l.Date.IsZero() || l.Date.After(start) {
				return fmt.Errorf("%s: invalid opening lot %s", c.BookID, l.ID)
			}
			ids[l.ID] = true
			var err error
			quantity, err = addMoney(quantity, l.Quantity)
			if err != nil {
				return err
			}
			cost, err = addMoney(cost, l.CostMinor)
			if err != nil {
				return err
			}
		}
		if len(o.Lots) > 0 && (quantity != o.Quantity || cost != *o.AcquisitionCostMinor) {
			return fmt.Errorf("%s: opening lots do not reconcile", c.BookID)
		}
		if o.Method == string(inventory.Specific) && len(o.Lots) == 0 {
			return fmt.Errorf("%s: specific matching requires opening lot identities", c.BookID)
		}
	}
	return nil
}

// A mixed cash/unit opening is ambiguous without portable per-unit carrying
// values. Never turn its residual into fictitious cash.
func normalizeOpening(c book.Config, opening map[positionKey]book.JournalLine) error {
	known := map[positionKey]bool{}
	for _, o := range c.OpeningInventory {
		if o.CarryingValueMinor == nil {
			continue
		}
		k := positionKey{o.Account, o.Unit}
		l := opening[k]
		delta := *o.CarryingValueMinor - (l.Debit - l.Credit)
		cashKey := positionKey{o.Account, ""}
		cash := opening[cashKey]
		amount, err := addMoney(cash.Debit-cash.Credit, -delta)
		if err != nil {
			return err
		}
		if amount == math.MinInt64 {
			return fmt.Errorf("analytics opening amount overflow")
		}
		cash.Account = o.Account
		cash.Debit, cash.Credit = 0, 0
		if amount >= 0 {
			cash.Debit = amount
		} else {
			cash.Credit = -amount
		}
		if amount != 0 {
			opening[cashKey] = cash
		} else {
			delete(opening, cashKey)
		}
		l.Debit, l.Credit = 0, 0
		if *o.CarryingValueMinor >= 0 {
			l.Debit = *o.CarryingValueMinor
		} else {
			l.Credit = -*o.CarryingValueMinor
		}
		opening[k] = l
		known[k] = true
	}
	{
		for k := range opening {
			if k.unit != "" && !known[k] {
				cash := opening[positionKey{k.account, ""}]
				if cash.Debit != cash.Credit {
					return fmt.Errorf("%s: ambiguous cash/unit opening for %s; provide opening_inventory carrying_value_minor", c.BookID, k.account)
				}
			}
		}
	}
	return nil
}
