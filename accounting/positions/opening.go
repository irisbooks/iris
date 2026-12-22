package positions

import (
	"fmt"

	"github.com/irisbooks/iris/accounting/inventory"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/money"
)

// Opening is the state a position starts the year in, at acquisition cost in
// the book's currency.
type Opening struct {
	State inventory.State
	// Known is false when no acquisition cost is recorded. State then holds
	// the quantity at no cost, so sales can still be followed.
	Known bool
	// Dated is true when State has the original lots with their purchase
	// dates, not a pool or one lot standing for all of them.
	Dated bool
}

// CheckOpenings checks opening_inventory against itself and against what the
// opening journals carry in.
func CheckOpenings(cfg book.Config, carried map[Key]Carried) error {
	start, _ := book.FiscalYearRange(cfg.FiscalYear, cfg.FiscalStartMonth)
	seen := map[Key]bool{}
	for _, o := range cfg.OpeningInventory {
		k := Key{o.Account, o.Unit}
		where := fmt.Sprintf("opening_inventory %s in %s", o.Unit, o.Account)
		switch {
		case o.Unit == "" || o.Quantity <= 0:
			return fmt.Errorf("%s needs a unit and a positive quantity", where)
		case seen[k]:
			return fmt.Errorf("%s has more than one entry", where)
		case carried[k].Quantity != o.Quantity:
			return fmt.Errorf("%s: its quantity differs from the opening journal's", where)
		case o.CarryingValueMinor != nil && *o.CarryingValueMinor < 0:
			return fmt.Errorf("%s: the carrying value is negative", where)
		case !supported(inventory.Method(o.Method)):
			return fmt.Errorf("%s: unsupported inventory method %q", where, o.Method)
		}
		seen[k] = true
		method := inventory.Method(o.Method)
		if o.AcquisitionCostMinor == nil {
			if len(o.Lots) > 0 {
				return fmt.Errorf("%s: lots require an acquisition cost", where)
			}
			continue
		}
		if *o.AcquisitionCostMinor < 0 {
			return fmt.Errorf("%s: the acquisition cost is negative", where)
		}
		if method == inventory.MovingAverage && len(o.Lots) > 0 {
			return fmt.Errorf("%s: a moving-average opening has no lots", where)
		}
		if method == inventory.Specific && len(o.Lots) == 0 {
			return fmt.Errorf("%s: specific identification needs lots", where)
		}
		var quantity, cost int64
		ids := map[string]bool{}
		for _, l := range o.Lots {
			if l.ID == "" || ids[l.ID] || l.Quantity <= 0 || l.CostMinor < 0 {
				return fmt.Errorf("%s: invalid or repeated lot %q", where, l.ID)
			}
			if l.Date.IsZero() || l.Date.After(start) {
				return fmt.Errorf("%s: lot %q must be dated on or before the opening", where, l.ID)
			}
			ids[l.ID] = true
			var err error
			if quantity, err = money.Add(quantity, l.Quantity); err != nil {
				return err
			}
			if cost, err = money.Add(cost, l.CostMinor); err != nil {
				return err
			}
		}
		if len(o.Lots) > 0 && (quantity != o.Quantity || cost != *o.AcquisitionCostMinor) {
			return fmt.Errorf("%s: its lots do not add up to its quantity and acquisition cost", where)
		}
	}
	return nil
}

// OpeningOf is the state quantity carried units start in under method, from
// an opening_inventory CheckOpenings accepted. The carrying value plays no
// part, so a revalued holding still starts at what it cost. An opening
// carried forward under another method becomes one pool or one lot at its
// total cost when its own lots can't be used: an estimate, since the units
// the other method sold are not the ones this one would have.
func OpeningOf(cfg book.Config, k Key, quantity int64, method inventory.Method) Opening {
	start, _ := book.FiscalYearRange(cfg.FiscalYear, cfg.FiscalStartMonth)
	whole := func(id string, cost int64) inventory.State {
		if method == inventory.MovingAverage {
			return inventory.State{Pool: &inventory.Pool{Quantity: quantity, Cost: cost}}
		}
		return inventory.State{Lots: []inventory.Lot{{ID: id, AcquiredAt: start, Quantity: quantity, Cost: cost}}}
	}
	for _, o := range cfg.OpeningInventory {
		if o.Account != k.Account || o.Unit != k.Unit {
			continue
		}
		if o.AcquisitionCostMinor == nil {
			break
		}
		if method == inventory.MovingAverage || len(o.Lots) == 0 {
			return Opening{State: whole("opening", *o.AcquisitionCostMinor), Known: true}
		}
		out := Opening{Known: true, Dated: true}
		for i, l := range o.Lots {
			// Below every movement's sequence, which starts at 0.
			out.State.Lots = append(out.State.Lots, inventory.Lot{ID: l.ID, AcquiredAt: l.Date.Time, Sequence: i - len(o.Lots), Quantity: l.Quantity, Cost: l.CostMinor})
		}
		return out
	}
	return Opening{State: whole("unknown-opening", 0)}
}
