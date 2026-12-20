// Package asset is the universal fixed-asset depreciation engine.
//
// All math is in integer minor units of the book currency — the same
// representation book.Asset uses on disk. No floating point. The
// engine ships only methods whose semantics are jurisdiction-neutral:
//
//   - straight_line     — (cost - salvage) / months with last-month residual.
//   - declining_balance — NO engine math: the label requires a recorded
//     schedule (book.Asset.Schedule), which a region
//     overlay's recipe writes with provenance.
//   - expensed          — one row: the whole cost in the acquisition month.
//
// The engine ships NO knowledge of regional rate tables or useful-life
// tables (国税庁 耐用年数省令, IRS MACRS, etc.). Those are general
// reference data — the LLM looks them up live and the user fills the
// resulting numbers into the asset frontmatter (`useful_life_months`,
// a recipe's rate params). The manual's Japan pages cite the
// authoritative sources.
//
// Regional regimes that fork the math (e.g. JP 一括償却資産 / 即時
// 償却 / 中小企業経営強化税制) are introduced by region overlays as
// new method strings registered via ResolveMethod.
//
// Algorithms whose *switch rules* are jurisdictional never enter this
// package at all. JP 定率法 switches to 改定償却率 once the charge
// falls below 償却保証額; MACRS crosses over to straight-line on a
// different trigger. Instead of owning those, the engine offers two
// stateless table primitives (DecliningTable, StraightLineTable) that
// the caller's LLM composes — head from one, tail from the other —
// and records the result on the asset as book.Asset.Schedule, which
// ComputeSchedule then emits verbatim.
//
// Disposal truncates the schedule at the disposal month (inclusive) —
// no depreciation runs after the asset is gone. It does not re-spread
// the charge: the remainder is the asset's DisposalBookValue.
package asset

import (
	"fmt"
	"time"

	"github.com/irisbooks/iris/book"
)

// Schedule is the full per-month depreciation plan for a single asset.
type Schedule struct {
	Asset   book.Asset
	Method  book.AssetMethod
	Entries []Entry
}

// Entry is one month of depreciation in a Schedule. All amounts are
// integer minor units. Period is the first day of the month at UTC
// midnight so two entries for the same calendar month compare equal.
type Entry struct {
	Period      time.Time
	Amount      int64
	Accumulated int64
	BookValue   int64
}

// Method is the depreciation algorithm bound to an AssetMethod string.
// Implementations are stateless — Schedule recomputes from the asset
// each call. Slice 3 will introduce Rules injection for JP rounding
// without changing this interface (locale-aware methods will wrap the
// universal ones).
type Method interface {
	Name() book.AssetMethod
	Schedule(a book.Asset) Schedule
}

// ResolveMethod returns the Method implementation for an asset's
// declared method. Unknown methods are caller error (the structural
// validator already rejected them at write time). Region overlays
// (slice 3+) extend this set by registering their method names — JP
// 一括償却資産 etc. land as separate strings, not baked into the
// universal engine.
func ResolveMethod(name book.AssetMethod) (Method, error) {
	switch name {
	case book.AssetMethodStraightLine:
		return straightLine{}, nil
	case book.AssetMethodDecliningBalance:
		// No engine math: where the switch to the post-declining phase
		// falls is a jurisdictional rule (JP 償却保証額, MACRS crossover).
		// The label requires a recorded schedule, which ComputeSchedule
		// takes before ever resolving the method; reaching here means an
		// asset the validator would have refused.
		return nil, fmt.Errorf("asset: method %q has no engine math — it requires a recorded schedule", name)
	case book.AssetMethodExpensed:
		return expensed{}, nil
	default:
		return nil, fmt.Errorf("asset: unknown method %q", name)
	}
}

// ComputeSchedule is the convenience entry point — returns the asset's
// recorded schedule when it has one, otherwise resolves the method and
// computes.
//
// A recorded schedule is authoritative: it is emitted verbatim, with no
// disposal truncation and no proration. The file is the record, so a
// disposal mid-life means rewriting the table, not having the engine
// silently reinterpret it — and the validator enforces that no row
// outlives the disposal date.
func ComputeSchedule(a book.Asset) (Schedule, error) {
	if a.UsefulLifeMonths > book.MaxAssetScheduleRows || len(a.Schedule) > book.MaxAssetScheduleRows {
		return Schedule{}, fmt.Errorf("asset: useful life/schedule exceeds %d rows", book.MaxAssetScheduleRows)
	}
	if a.AcquisitionCost <= 0 || a.SalvageValue < 0 || a.SalvageValue > a.AcquisitionCost {
		return Schedule{}, fmt.Errorf("asset: invalid acquisition cost or salvage value")
	}
	if len(a.Schedule) > 0 {
		var total int64
		for _, row := range a.Schedule {
			if row.Amount < 0 || row.Amount > a.AcquisitionCost-total {
				return Schedule{}, fmt.Errorf("asset: recorded schedule has negative charges or exceeds acquisition cost")
			}
			total += row.Amount
		}
		return recordedSchedule(a), nil
	}
	if a.Method != book.AssetMethodExpensed && a.UsefulLifeMonths <= 0 {
		return Schedule{}, fmt.Errorf("asset: useful life must be positive")
	}
	rows := effectiveLifeMonths(a)
	if a.Method == book.AssetMethodExpensed {
		rows = 1
	}
	if err := checkTableBounds(rows, book.Month{Time: a.AcquisitionDate.Time}, 1); err != nil {
		return Schedule{}, err
	}
	m, err := ResolveMethod(a.Method)
	if err != nil {
		return Schedule{}, err
	}
	return m.Schedule(a), nil
}

// recordedSchedule lifts book.ScheduleRow rows onto Entry, deriving the
// running accumulation and book value the same way a computed schedule
// does. Rows are assumed ascending and well-formed — the structural
// validator rejects tables that aren't before they reach the engine.
func recordedSchedule(a book.Asset) Schedule {
	out := Schedule{Asset: a, Method: a.Method, Entries: make([]Entry, 0, len(a.Schedule))}
	var accumulated int64
	for _, r := range a.Schedule {
		accumulated += r.Amount
		out.Entries = append(out.Entries, Entry{
			Period:      monthFloor(r.Period.Time),
			Amount:      r.Amount,
			Accumulated: accumulated,
			BookValue:   a.AcquisitionCost - accumulated,
		})
	}
	return out
}

// MonthlyDepreciation returns the depreciation amount for the asset
// in the calendar month containing period, or 0 if the asset isn't
// depreciated then (not yet acquired, fully depreciated, disposed).
func MonthlyDepreciation(a book.Asset, period time.Time) (int64, error) {
	s, err := ComputeSchedule(a)
	if err != nil {
		return 0, err
	}
	target := monthFloor(period)
	for _, e := range s.Entries {
		if e.Period.Equal(target) {
			return e.Amount, nil
		}
	}
	return 0, nil
}

// BookValue returns the asset's book value at the end of the calendar
// month containing asOf. Pre-acquisition returns 0 (the asset doesn't
// exist yet on the books). From the disposal month on it returns 0: that
// month's depreciation is taken, then the asset leaves the books at
// DisposalBookValue.
func BookValue(a book.Asset, asOf time.Time) (int64, error) {
	if asOf.Before(monthFloor(a.AcquisitionDate.Time)) {
		return 0, nil
	}
	if a.Disposal != nil && !asOf.Before(monthFloor(a.Disposal.Date.Time)) {
		return 0, nil
	}
	acc, err := Accumulated(a, asOf)
	if err != nil {
		return 0, err
	}
	if bv := a.AcquisitionCost - acc; bv > 0 {
		return bv, nil
	}
	return 0, nil
}

// Accumulated returns the depreciation taken through the end of the
// calendar month containing asOf. It stops growing at disposal, so for a
// disposed asset it is the amount the disposal journal removes from the
// accumulated depreciation account.
//
// Reports read accumulated depreciation from here, never as cost minus
// BookValue: BookValue drops to 0 at disposal while the depreciation
// actually booked does not.
func Accumulated(a book.Asset, asOf time.Time) (int64, error) {
	if asOf.Before(monthFloor(a.AcquisitionDate.Time)) {
		return 0, nil
	}
	s, err := ComputeSchedule(a)
	if err != nil {
		return 0, err
	}
	target := monthFloor(asOf)
	var accumulated int64
	for _, e := range s.Entries {
		if e.Period.After(target) {
			break
		}
		accumulated = e.Accumulated
	}
	return accumulated, nil
}

// DisposalBookValue returns the carrying amount at disposal — cost less
// the depreciation taken through the disposal month — which the disposal
// journal writes off against the proceeds. ok is false when the asset
// has not been disposed of.
func DisposalBookValue(a book.Asset) (bv int64, ok bool, err error) {
	if a.Disposal == nil || a.Disposal.Date.IsZero() {
		return 0, false, nil
	}
	acc, err := Accumulated(a, a.Disposal.Date.Time)
	if err != nil {
		return 0, true, err
	}
	if bv = a.AcquisitionCost - acc; bv < 0 {
		bv = 0
	}
	return bv, true, nil
}

// effectiveLifeMonths is the number of months a computed schedule
// emits: UsefulLifeMonths, capped at the disposal month (inclusive) when
// the asset is disposed of before its life runs out.
func effectiveLifeMonths(a book.Asset) int {
	life := a.UsefulLifeMonths
	if a.Disposal != nil {
		elapsed := monthsInclusive(a.AcquisitionDate.Time, a.Disposal.Date.Time)
		if elapsed > 0 && elapsed < life {
			life = elapsed
		}
	}
	if life < 0 {
		life = 0
	}
	return life
}

// monthFloor returns midnight UTC on the first of t's calendar month.
// Used to canonicalize period markers so two entries for the same
// month compare equal regardless of input precision.
func monthFloor(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// monthsInclusive returns the number of calendar months between two
// dates inclusive (Jan 15 → Mar 5 = 3 months). Useful for "asset
// depreciated for N months between acquisition and disposal."
func monthsInclusive(start, end time.Time) int {
	if end.Before(start) {
		return 0
	}
	years := end.Year() - start.Year()
	months := int(end.Month()) - int(start.Month())
	return years*12 + months + 1
}
