package asset

import (
	"fmt"
	"time"

	"github.com/irisbooks/iris/book"
)

// Table primitives.
//
// These exist because LLM arithmetic over a carry-forward recurrence is
// unreliable, and the schedule validator cannot catch the failure: a
// table whose switch landed in the wrong period still ascends and still
// sums to (cost - salvage), because the final row absorbs the
// remainder. So the engine does the arithmetic and the caller does the
// jurisdiction.
//
// The split is deliberate. Compounding a rate, and spreading a basis
// evenly, are universal. Deciding WHEN to stop compounding, and what
// basis the remainder runs on, is 償却保証額 in Japan and a
// straight-line crossover under MACRS — different rules, same two
// primitives underneath. Composing them is the caller's job:
//
//	head := DecliningTable(cost, rateBP, switchAt, 0, start, 12)
//	tail := StraightLineTable(residual, n-switchAt, salvage, next, 12)
//	rows := append(head, tail...)
//
// Neither function reads region, and neither ships a rate.
//
// stepMonths is the calendar stride between rows, which decouples the
// rate from the cadence: an annual-cadence book passes 12 and feeds in
// the jurisdiction's published ANNUAL rate unchanged (0.500 -> 5000 bp),
// while a month-granular book passes 1 and a monthly rate. Without it
// every caller would have to pre-divide a published rate by 12, which is
// exactly the kind of hand arithmetic these functions exist to remove.

// Rounding settles a computed charge with a fractional remainder to a
// whole minor unit. Floor is the default and the behaviour every table
// was computed with before the argument existed; the others exist
// because jurisdictions differ, and a recipe names its convention
// explicitly rather than inheriting one.
type Rounding string

const (
	RoundFloor  Rounding = "floor"
	RoundHalfUp Rounding = "half_up"
	RoundCeil   Rounding = "ceil"
)

// ParseRounding maps the named-argument spelling onto a Rounding; the
// empty string is the default (floor).
func ParseRounding(s string) (Rounding, error) {
	switch Rounding(s) {
	case "", RoundFloor:
		return RoundFloor, nil
	case RoundHalfUp:
		return RoundHalfUp, nil
	case RoundCeil:
		return RoundCeil, nil
	}
	return "", fmt.Errorf("asset: rounding must be floor | half_up | ceil, got %q", s)
}

// divRound divides non-negative num by positive den under r.
func divRound(num, den int64, r Rounding) int64 {
	q, rem := num/den, num%den
	switch r {
	case RoundHalfUp:
		if rem >= den-rem {
			q++
		}
	case RoundCeil:
		if rem != 0 {
			q++
		}
	}
	return q
}

// DecliningTable returns periods rows of declining-balance charges,
// each remaining_book_value × rateBP / DecliningRateScale, starting at
// start and advancing stepMonths calendar months per row.
//
// rateBP is the rate PER ROW, not per month — with stepMonths 12 it is
// the published annual rate.
//
// The rows are the geometric series and nothing else. The final row is
// NOT adjusted to land on salvage — a declining series never exhausts
// its basis, which is exactly why jurisdictions bolt a switch onto it.
// Forcing the last row would make a two-phase head swallow the whole
// basis and leave the tail with nothing, and would quietly misstate a
// standalone table as complete.
//
// Each charge is settled per rounding (floor unless the caller says
// otherwise), and accumulation never passes (basis - salvage). Callers
// composing a head pass salvage 0 and let the tail terminate on the
// residual.
//
// A standalone table therefore leaves a remainder, and the schedule
// validator will reject it as a totals mismatch. That is the intended
// signal: declining balance alone is not a complete schedule, and the
// error says so at write time rather than at filing time.
func DecliningTable(basis int64, rateBP int, periods int, salvage int64, start book.Month, stepMonths int, rounding Rounding) ([]book.ScheduleRow, error) {
	if basis <= 0 {
		return nil, fmt.Errorf("asset: declining table needs a positive basis, got %d", basis)
	}
	if rateBP <= 0 {
		return nil, fmt.Errorf("asset: declining table needs a positive rate, got %d bp", rateBP)
	}
	if periods <= 0 {
		return nil, fmt.Errorf("asset: declining table needs at least one period, got %d", periods)
	}
	if salvage < 0 || salvage > basis {
		return nil, fmt.Errorf("asset: salvage %d out of range for basis %d", salvage, basis)
	}
	if stepMonths <= 0 {
		return nil, fmt.Errorf("asset: step_months must be positive (1 = monthly rows, 12 = annual), got %d", stepMonths)
	}
	if err := checkTableBounds(periods, start, stepMonths); err != nil {
		return nil, err
	}

	target := basis - salvage
	rate := int64(rateBP)
	rows := make([]book.ScheduleRow, 0, periods)
	var accumulated int64
	for i := 0; i < periods; i++ {
		// Split the product before multiplying. Rates at or above 100%
		// exhaust the remaining target; lower rates cannot overflow int64.
		amount := target - accumulated
		if rate < DecliningRateScale {
			remaining := basis - accumulated
			amount = (remaining/DecliningRateScale)*rate + divRound((remaining%DecliningRateScale)*rate, DecliningRateScale, rounding)
		}
		if amount > target-accumulated {
			amount = target - accumulated
		}
		if amount < 0 {
			amount = 0
		}
		accumulated += amount
		rows = append(rows, book.ScheduleRow{Period: addMonths(start, i*stepMonths), Amount: amount})
	}
	return rows, nil
}

// StraightLineTable returns periods rows splitting (basis - salvage)
// evenly, starting at start and advancing stepMonths calendar months
// per row. The per-row charge is (basis - salvage) / periods settled per
// rounding; whatever the settled rows leave over lands on the final row
// (floor, the default) or is trimmed off the last rows (half_up / ceil),
// so the rows always sum to (basis - salvage) exactly.
func StraightLineTable(basis int64, periods int, salvage int64, start book.Month, stepMonths int, rounding Rounding) ([]book.ScheduleRow, error) {
	if basis <= 0 {
		return nil, fmt.Errorf("asset: straight-line table needs a positive basis, got %d", basis)
	}
	if periods <= 0 {
		return nil, fmt.Errorf("asset: straight-line table needs at least one period, got %d", periods)
	}
	if salvage < 0 || salvage > basis {
		return nil, fmt.Errorf("asset: salvage %d out of range for basis %d", salvage, basis)
	}
	if stepMonths <= 0 {
		return nil, fmt.Errorf("asset: step_months must be positive (1 = monthly rows, 12 = annual), got %d", stepMonths)
	}
	if err := checkTableBounds(periods, start, stepMonths); err != nil {
		return nil, err
	}

	total := basis - salvage
	per := divRound(total, int64(periods), rounding)
	rows := make([]book.ScheduleRow, 0, periods)
	var accumulated int64
	for i := 0; i < periods; i++ {
		amount := per
		if i == periods-1 {
			amount = total - accumulated
		} else if amount > total-accumulated {
			amount = total - accumulated
		}
		accumulated += amount
		rows = append(rows, book.ScheduleRow{Period: addMonths(start, i*stepMonths), Amount: amount})
	}
	return rows, nil
}

// FlatTable emits a fixed charge per row until the basis is exhausted
// down to salvage, then a final short row for whatever remains. The row
// count is derived rather than passed — the caller knows the charge, not
// how many periods it takes to run out.
//
// This is the shape a post-switch tail actually has. JP 改定償却率
// prescribes 改定取得価額 × 改定償却率 as a FIXED yearly amount, and
// 別表16(2) shows that figure on every tail row; splitting the residual
// evenly instead (StraightLineTable) totals the same but puts a
// different number on each year, which is what the filing sees. Use
// StraightLineTable when the jurisdiction prescribes an even split, and
// this when it prescribes a fixed charge.
func FlatTable(basis int64, amountPerRow int64, salvage int64, start book.Month, stepMonths int) ([]book.ScheduleRow, error) {
	if basis <= 0 {
		return nil, fmt.Errorf("asset: flat table needs a positive basis, got %d", basis)
	}
	if amountPerRow <= 0 {
		return nil, fmt.Errorf("asset: flat table needs a positive amount per row, got %d", amountPerRow)
	}
	if salvage < 0 || salvage > basis {
		return nil, fmt.Errorf("asset: salvage %d out of range for basis %d", salvage, basis)
	}
	if stepMonths <= 0 {
		return nil, fmt.Errorf("asset: step_months must be positive (1 = monthly rows, 12 = annual), got %d", stepMonths)
	}

	target := basis - salvage
	count := target / amountPerRow
	if target%amountPerRow != 0 {
		count++
	}
	if count > book.MaxAssetScheduleRows {
		return nil, fmt.Errorf("asset: table exceeds %d rows", book.MaxAssetScheduleRows)
	}
	if err := checkTableBounds(int(count), start, stepMonths); err != nil {
		return nil, err
	}
	rows := make([]book.ScheduleRow, 0, int(count))
	var accumulated int64
	for i := 0; accumulated < target; i++ {
		amount := amountPerRow
		if amount > target-accumulated {
			amount = target - accumulated
		}
		accumulated += amount
		rows = append(rows, book.ScheduleRow{Period: addMonths(start, i*stepMonths), Amount: amount})
	}
	return rows, nil
}

// Check calendar bounds before multiplying the stride or allocating rows.
func checkTableBounds(rows int, start book.Month, stepMonths int) error {
	if rows > book.MaxAssetScheduleRows {
		return fmt.Errorf("asset: table exceeds %d rows", book.MaxAssetScheduleRows)
	}
	if start.IsZero() || start.Year() < 1 || start.Year() > 9999 {
		return fmt.Errorf("asset: start must be a month in years 0001..9999")
	}
	remaining := (9999-start.Year())*12 + 12 - int(start.Month())
	if rows > 1 && (stepMonths <= 0 || rows-1 > remaining/stepMonths) {
		return fmt.Errorf("asset: table extends beyond year 9999")
	}
	return nil
}

// addMonths advances a Month by n calendar months, keeping the
// canonical first-of-month-at-UTC-midnight form.
func addMonths(m book.Month, n int) book.Month {
	t := monthFloor(m.Time).AddDate(0, n, 0)
	return book.Month{Time: time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)}
}
