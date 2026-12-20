package asset

import (
	"github.com/irisbooks/iris/book"
)

// ---------------------------------------------------------------------------
// straight_line
// ---------------------------------------------------------------------------

type straightLine struct{}

func (straightLine) Name() book.AssetMethod { return book.AssetMethodStraightLine }

// Schedule for straight_line: total depreciable amount divided evenly
// across UsefulLifeMonths, with any integer-division remainder pushed
// into the final month so accumulated equals (cost - salvage) exactly.
// Disposal truncates the schedule at the disposal month.
//
// The monthly charge is always sized against the full useful life, not
// the truncated one: disposal ends the schedule early, it does not
// accelerate it. The residual only lands if the final life month is
// reached; whatever is left is the DisposalBookValue.
//
// Gotcha: JP 一括償却資産 (toku_rei: ikkatsu_3yr) keeps deducting 1/3 a
// year after disposal, so truncating at disposal is wrong for it. No
// overlay rule handles that yet — it is an open launch-gap row.
func (straightLine) Schedule(a book.Asset) Schedule {
	life := a.UsefulLifeMonths
	months := effectiveLifeMonths(a)
	total := a.AcquisitionCost - a.SalvageValue
	out := Schedule{Asset: a, Method: book.AssetMethodStraightLine}
	if life <= 0 || total <= 0 {
		return out
	}
	base := total / int64(life)
	residual := total - base*int64(life)
	start := monthFloor(a.AcquisitionDate.Time)
	var accumulated int64
	out.Entries = make([]Entry, months)
	for i := 0; i < months; i++ {
		amount := base
		if i == life-1 {
			amount += residual
		}
		accumulated += amount
		out.Entries[i] = Entry{
			Period:      start.AddDate(0, i, 0),
			Amount:      amount,
			Accumulated: accumulated,
			BookValue:   a.AcquisitionCost - accumulated,
		}
	}
	return out
}

// DecliningRateScale is the basis-point denominator the table primitives
// use for rate_bp: 1 bp = 1/10000, so 5000 is 50% per row.
const DecliningRateScale int64 = 10000

// ---------------------------------------------------------------------------
// expensed (immediate write-off at acquisition)
// ---------------------------------------------------------------------------

type expensed struct{}

func (expensed) Name() book.AssetMethod { return book.AssetMethodExpensed }

// Schedule for expensed: one row writing off the whole cost in the
// acquisition month. The purchase is capitalized to asset_account like
// any other asset and `iris asset depreciate` books this row, so the
// write-off lands in period_dep for the acquisition fiscal year — where
// filings such as the 青色申告決算書 depreciation table and 別表16(7)
// list it. Salvage does not apply to an immediate write-off.
func (expensed) Schedule(a book.Asset) Schedule {
	out := Schedule{Asset: a, Method: book.AssetMethodExpensed}
	if a.AcquisitionCost <= 0 {
		return out
	}
	out.Entries = []Entry{{
		Period:      monthFloor(a.AcquisitionDate.Time),
		Amount:      a.AcquisitionCost,
		Accumulated: a.AcquisitionCost,
		BookValue:   0,
	}}
	return out
}
