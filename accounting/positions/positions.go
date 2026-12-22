// Package positions turns a book's journals and settings into the positions
// inventory arithmetic replays: the movements in order, the opening state and
// the cost method of each account and unit. Comparisons, completions, policy
// holdings and analytics all read them here, so one book has one answer.
package positions

import (
	"fmt"
	"math"
	"sort"

	"github.com/irisbooks/iris/accounting/inventory"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/validate"
)

// Key names a holding: one unit in one account.
type Key struct{ Account, Unit string }

// Less orders keys by account, then unit.
func (k Key) Less(o Key) bool {
	if k.Account != o.Account {
		return k.Account < o.Account
	}
	return k.Unit < o.Unit
}

// SortedKeys returns m's keys in order.
func SortedKeys[V any](m map[Key]V) []Key {
	keys := make([]Key, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Less(keys[j]) })
	return keys
}

// Before reports whether a's movements are calculated before b's: by date,
// then a day's opening balances first, then by file name.
func Before(a, b book.Journal) bool {
	if !a.Date.Equal(b.Date.Time) {
		return a.Date.Before(b.Date.Time)
	}
	if x, y := a.HasTag(book.TagOpeningBalance), b.HasTag(book.TagOpeningBalance); x != y {
		return x
	}
	return a.FilePath < b.FilePath
}

// Ordered returns the journals in calculation order, leaving the argument as
// it was.
func Ordered(journals []book.Journal) []book.Journal {
	out := append([]book.Journal(nil), journals...)
	sort.SliceStable(out, func(i, j int) bool { return Before(out[i], out[j]) })
	return out
}

// Preceding returns the posted journals calculated before j, in order. An
// earlier copy of j itself is left out.
func Preceding(journals []book.Journal, j book.Journal) []book.Journal {
	var out []book.Journal
	for _, other := range journals {
		if other.Status == book.StatusPosted && other.FilePath != j.FilePath && Before(other, j) {
			out = append(out, other)
		}
	}
	return Ordered(out)
}

// Add adds two amounts or quantities, refusing an overflow.
func Add(a, b int64) (int64, error) {
	if b > 0 && a > math.MaxInt64-b || b < 0 && a < math.MinInt64-b {
		return 0, fmt.Errorf("inventory amount overflow")
	}
	return a + b, nil
}

// Acquires reports whether a line adds to its account.
func Acquires(l book.JournalLine) bool {
	if l.Side != "" {
		return l.Side == book.SideDebit
	}
	return l.Credit == 0
}

// SignedQuantity is the line's quantity, negative when it leaves the account.
func SignedQuantity(l book.JournalLine) int64 {
	if Acquires(l) {
		return l.Quantity
	}
	return -l.Quantity
}

// Source refers to one line of a journal as this run read it. It is not an
// authored ID.
func Source(path string, line int) string { return fmt.Sprintf("%s#line/%d", path, line) }

// LotID names the lot of an acquisition whose line has no lot label. The
// fiscal year keeps it apart from the lots an opening carries in.
func LotID(fiscalYear int, path string, line int) string {
	return fmt.Sprintf("%d/%s/%d", fiscalYear, path, line)
}

// Trade is the movement line makes in its position. A disposal's Amount is
// its recorded cost.
func Trade(fiscalYear int, j book.Journal, line int, l book.JournalLine, method inventory.Method, sequence int) inventory.Trade {
	t := inventory.Trade{Source: Source(j.FilePath, line), Date: j.Date.Time, Sequence: sequence, Buy: Acquires(l), Quantity: l.Quantity}
	if t.Buy {
		t.Amount, t.Lot = l.Debit, l.Lot
		if t.Lot == "" {
			t.Lot = LotID(fiscalYear, j.FilePath, line)
		}
		return t
	}
	t.Amount = l.Credit
	if method == inventory.Specific && l.Lot != "" {
		t.Specific = []inventory.Portion{{Lot: l.Lot, Quantity: l.Quantity}}
	}
	return t
}

// Carried is what the opening-balance journals bring into a position.
type Carried struct{ Quantity, Amount int64 }

// CarriedIn sums the opening-balance lines covers accepts. An opening is
// state at the start of the year, so its journal must be dated that day.
func CarriedIn(cfg book.Config, journals []book.Journal, covers func(Key) bool) (map[Key]Carried, error) {
	start, _ := book.FiscalYearRange(cfg.FiscalYear, cfg.FiscalStartMonth)
	out := map[Key]Carried{}
	for _, j := range journals {
		if !j.HasTag(book.TagOpeningBalance) {
			continue
		}
		for _, l := range j.Lines {
			k := Key{l.Account, l.Unit}
			if !covers(k) {
				continue
			}
			if !j.Date.Equal(start) {
				return nil, fmt.Errorf("%s: annual opening must be on the first day", j.FilePath)
			}
			c := out[k]
			var err error
			if c.Quantity, err = Add(c.Quantity, SignedQuantity(l)); err != nil {
				return nil, err
			}
			if c.Amount, err = Add(c.Amount, l.Debit-l.Credit); err != nil {
				return nil, err
			}
			out[k] = c
		}
	}
	return out, nil
}

// Position is one holding replayed over a year.
type Position struct {
	Method inventory.Method
	// Opening is nil when nothing was carried in.
	Opening *Opening
	Result  inventory.Result
	// Known is false while the holding still includes carried units whose
	// acquisition cost is unknown.
	Known bool
}

// Replay calculates every position covers accepts from journals the caller
// selected. next is a sequence number after every movement's, for a caller
// that adds its own.
func Replay(cfg book.Config, s Settings, journals []book.Journal, covers func(Key) bool) (out map[Key]Position, next int, err error) {
	start, end := book.FiscalYearRange(cfg.FiscalYear, cfg.FiscalStartMonth)
	unitsOnly := func(k Key) bool { return k.Unit != "" && covers(k) }
	var openings []book.InventoryOpening
	for _, o := range cfg.OpeningInventory {
		if unitsOnly(Key{o.Account, o.Unit}) {
			openings = append(openings, o)
		}
	}
	cfg.OpeningInventory = openings
	ordered := Ordered(journals)
	trades := map[Key][]inventory.Trade{}
	seen := map[string]bool{}
	for _, j := range ordered {
		for i, l := range j.Lines {
			k := Key{l.Account, l.Unit}
			if !unitsOnly(k) {
				continue
			}
			if !seen[j.FilePath] {
				if j.Date.Before(start) || !j.Date.Before(end) {
					return nil, 0, fmt.Errorf("%s is outside its fiscal year", j.FilePath)
				}
				if issues := validate.StructuralJournalIssues(j); len(issues) > 0 {
					return nil, 0, fmt.Errorf("%s: %s", j.FilePath, issues[0].Message)
				}
				seen[j.FilePath] = true
			}
			if j.HasTag(book.TagOpeningBalance) {
				continue
			}
			trades[k] = append(trades[k], Trade(cfg.FiscalYear, j, i, l, s.MethodFor(cfg, k), next))
			next++
		}
	}
	carried, err := CarriedIn(cfg, ordered, unitsOnly)
	if err != nil {
		return nil, 0, err
	}
	if err := CheckOpenings(cfg, carried); err != nil {
		return nil, 0, err
	}
	for k := range carried {
		if _, ok := trades[k]; !ok {
			trades[k] = nil
		}
	}
	out = map[Key]Position{}
	for _, k := range SortedKeys(trades) {
		p := Position{Method: s.MethodFor(cfg, k), Known: true}
		var state inventory.State
		var quantity int64
		if c, ok := carried[k]; ok {
			o := OpeningOf(cfg, k, c.Quantity, p.Method)
			p.Opening, p.Known, state, quantity = &o, o.Known, o.State, c.Quantity
		}
		if p.Result, err = inventory.Replay(trades[k], state, p.Method); err != nil {
			return nil, 0, err
		}
		for _, t := range trades[k] {
			if t.Buy {
				quantity += t.Quantity
			} else {
				quantity -= t.Quantity
			}
			// Selling out leaves no unit of unknown cost behind.
			p.Known = p.Known || quantity == 0
		}
		out[k] = p
	}
	return out, next, nil
}
