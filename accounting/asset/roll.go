package asset

import (
	"fmt"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/money"
)

// Roll is an asset's book value carried across a period: Opening + Acquired
// − Depreciation − Disposed = Closing. All amounts are integer minor units.
// Rolls of several assets add up (Add), and the sum rolls the same way.
type Roll struct {
	// Cost is the acquisition cost, whenever the asset was acquired.
	Cost int64
	// Opening is the book value the day before the period starts.
	Opening int64
	// Acquired is the cost of an asset acquired in the period. One expensed
	// on purchase counts here too: its schedule writes it off in full.
	Acquired int64
	// Depreciation is what the period's schedule rows charge.
	Depreciation int64
	// Disposed is the carrying amount written off by a disposal in the
	// period (DisposalBookValue).
	Disposed int64
	// Closing is the book value on the period's last day.
	Closing int64
	// Accumulated is the depreciation taken through the period's last day.
	Accumulated int64
}

// Add is the roll of both. No figure of a roll is above its Cost, so rolls of
// assets that pass CheckTotals add up without checking.
func (r Roll) Add(o Roll) Roll {
	return Roll{
		Cost:         r.Cost + o.Cost,
		Opening:      r.Opening + o.Opening,
		Acquired:     r.Acquired + o.Acquired,
		Depreciation: r.Depreciation + o.Depreciation,
		Disposed:     r.Disposed + o.Disposed,
		Closing:      r.Closing + o.Closing,
		Accumulated:  r.Accumulated + o.Accumulated,
	}
}

// CheckTotals reports whether the assets' figures can be added up. What reads
// a book's assets asks it once.
func CheckTotals(assets []book.Asset) error {
	var total int64
	for _, a := range assets {
		var err error
		if total, err = money.Add(total, max(a.AcquisitionCost, 0)); err != nil {
			return fmt.Errorf("%s: with this asset, the acquisition costs add up to more than iris can calculate exactly; check its cost: %w", a.FilePath, err)
		}
	}
	return nil
}

// RollForward is a's roll over [start, end), which are the first days of
// months, as book.FiscalYearRange returns them. A schedule that can't be
// worked out is an error, never a roll of zeros.
func RollForward(a book.Asset, start, end time.Time) (Roll, error) {
	schedule, err := ComputeSchedule(a)
	if err != nil {
		return Roll{}, err
	}
	last := end.AddDate(0, 0, -1)
	r := Roll{Cost: a.AcquisitionCost}
	for _, row := range schedule.Entries {
		if inPeriod(row.Period, start, end) {
			r.Depreciation += row.Amount
		}
	}
	if inPeriod(a.AcquisitionDate.Time, start, end) {
		r.Acquired = a.AcquisitionCost
	}
	if r.Opening, err = BookValue(a, start.AddDate(0, 0, -1)); err != nil {
		return Roll{}, err
	}
	if r.Closing, err = BookValue(a, last); err != nil {
		return Roll{}, err
	}
	if r.Accumulated, err = Accumulated(a, last); err != nil {
		return Roll{}, err
	}
	if a.Disposal != nil && inPeriod(a.Disposal.Date.Time, start, end) {
		if r.Disposed, _, err = DisposalBookValue(a); err != nil {
			return Roll{}, err
		}
	}
	return r, nil
}

func inPeriod(t, start, end time.Time) bool { return !t.Before(start) && t.Before(end) }
