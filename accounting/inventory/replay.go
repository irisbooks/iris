// Package inventory calculates long-position lot and pool allocations without IO.
package inventory

import (
	"fmt"
	"math"
	"math/big"
	"sort"
	"time"
)

type Method string

const (
	FIFO          Method = "fifo"
	Specific      Method = "specific"
	MovingAverage Method = "moving-average"
)

// EffectiveMethod supplies the generic allocation policy when none is selected.
// Regional rules and explicit book/view policies choose a method before replay.
func EffectiveMethod(method Method) Method {
	if method == "" {
		return FIFO
	}
	return method
}

type Portion struct {
	Lot      string
	Quantity int64
}
type Trade struct {
	Source   string
	Date     time.Time
	Sequence int
	Buy      bool
	Quantity int64
	Amount   int64  // acquisition expenditure or disposal reference amount (proceeds or recorded cost)
	Lot      string // acquisition identity; sale matching lives in Specific
	Specific []Portion
}
type Lot struct {
	ID         string
	Source     string
	AcquiredAt time.Time
	Sequence   int
	Quantity   int64
	Cost       int64
}
type Pool struct{ Quantity, Cost int64 }
type State struct {
	Lots []Lot
	Pool *Pool
}
type Allocation struct {
	Lot            string
	Quantity, Cost int64
}
type Disposal struct {
	Source               string
	Quantity, Cost, Gain int64
	Allocations          []Allocation
}
type Result struct {
	Method    Method
	State     State
	Disposals []Disposal
}

func add(a, b int64) (int64, error) {
	if a < 0 || b < 0 || a > math.MaxInt64-b {
		return 0, fmt.Errorf("inventory total overflow")
	}
	return a + b, nil
}

// allocatedCost uses exact integer arithmetic and rounds down at the disposal
// boundary. A final disposal consumes the residual. Regional rounding is a
// separate policy contract and is not implied by this generic calculation.
func allocatedCost(cost, quantity, total int64) int64 {
	var n big.Int
	n.Mul(big.NewInt(cost), big.NewInt(quantity))
	n.Quo(&n, big.NewInt(total))
	return n.Int64()
}

func Replay(trades []Trade, opening State, method Method) (Result, error) {
	method = EffectiveMethod(method)
	if method != FIFO && method != Specific && method != MovingAverage {
		return Result{}, fmt.Errorf("unsupported inventory method %q", method)
	}
	state := State{Lots: append([]Lot(nil), opening.Lots...)}
	if opening.Pool != nil {
		pool := *opening.Pool
		state.Pool = &pool
	}
	if method == MovingAverage {
		if len(state.Lots) > 0 {
			return Result{}, fmt.Errorf("moving average requires pool opening state, not lots")
		}
		if state.Pool == nil {
			state.Pool = &Pool{}
		}
		if state.Pool.Quantity < 0 || state.Pool.Cost < 0 || state.Pool.Quantity == 0 && state.Pool.Cost != 0 {
			return Result{}, fmt.Errorf("invalid opening pool")
		}
	} else if state.Pool != nil {
		return Result{}, fmt.Errorf("lot matching requires lot opening state, not a pool")
	}
	lotIDs := map[string]bool{}
	for _, l := range state.Lots {
		if l.ID == "" || l.Quantity <= 0 || l.Cost < 0 || l.AcquiredAt.IsZero() || lotIDs[l.ID] {
			return Result{}, fmt.Errorf("invalid or duplicate opening lot %q", l.ID)
		}
		lotIDs[l.ID] = true
	}
	sort.SliceStable(state.Lots, func(i, j int) bool {
		a, b := state.Lots[i], state.Lots[j]
		if !a.AcquiredAt.Equal(b.AcquiredAt) {
			return a.AcquiredAt.Before(b.AcquiredAt)
		}
		if a.Sequence != b.Sequence {
			return a.Sequence < b.Sequence
		}
		if a.Source != b.Source {
			return a.Source < b.Source
		}
		return a.ID < b.ID
	})
	ordered := append([]Trade(nil), trades...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if !ordered[i].Date.Equal(ordered[j].Date) {
			return ordered[i].Date.Before(ordered[j].Date)
		}
		if ordered[i].Sequence != ordered[j].Sequence {
			return ordered[i].Sequence < ordered[j].Sequence
		}
		return ordered[i].Source < ordered[j].Source
	})
	var heldQuantity, heldCost int64
	if state.Pool != nil {
		heldQuantity, heldCost = state.Pool.Quantity, state.Pool.Cost
	} else {
		for _, lot := range state.Lots {
			var err error
			heldQuantity, err = add(heldQuantity, lot.Quantity)
			if err != nil {
				return Result{}, err
			}
			heldCost, err = add(heldCost, lot.Cost)
			if err != nil {
				return Result{}, err
			}
		}
	}
	out := Result{Method: method, Disposals: []Disposal{}}
	seen := map[string]bool{}
	for _, t := range ordered {
		if t.Source == "" || seen[t.Source] || t.Date.IsZero() || t.Quantity <= 0 || t.Amount < 0 {
			return Result{}, fmt.Errorf("invalid or duplicate trade %q", t.Source)
		}
		seen[t.Source] = true
		if t.Buy {
			if len(t.Specific) > 0 {
				return Result{}, fmt.Errorf("%s: acquisition cannot select disposal portions", t.Source)
			}
			if t.Lot == "" {
				t.Lot = t.Source
			}
			if lotIDs[t.Lot] {
				return Result{}, fmt.Errorf("%s: acquisition needs a unique lot", t.Source)
			}
			lotIDs[t.Lot] = true
			var totalErr error
			heldQuantity, totalErr = add(heldQuantity, t.Quantity)
			if totalErr != nil {
				return Result{}, totalErr
			}
			heldCost, totalErr = add(heldCost, t.Amount)
			if totalErr != nil {
				return Result{}, totalErr
			}

			if method == MovingAverage {
				var err error
				if state.Pool.Quantity, err = add(state.Pool.Quantity, t.Quantity); err != nil {
					return Result{}, err
				}
				if state.Pool.Cost, err = add(state.Pool.Cost, t.Amount); err != nil {
					return Result{}, err
				}
			} else {
				state.Lots = append(state.Lots, Lot{ID: t.Lot, Source: t.Source, AcquiredAt: t.Date, Sequence: t.Sequence, Quantity: t.Quantity, Cost: t.Amount})
			}
			continue
		}
		d := Disposal{Source: t.Source, Quantity: t.Quantity, Allocations: []Allocation{}}
		if method == MovingAverage {
			if len(t.Specific) > 0 {
				return Result{}, fmt.Errorf("%s: specific delivery constraints cannot be applied to the generic average pool", t.Source)
			}
			if t.Quantity > state.Pool.Quantity {
				return Result{}, fmt.Errorf("%s: insufficient inventory", t.Source)
			}
			d.Cost = allocatedCost(state.Pool.Cost, t.Quantity, state.Pool.Quantity)
			state.Pool.Quantity -= t.Quantity
			state.Pool.Cost -= d.Cost
			d.Allocations = append(d.Allocations, Allocation{Quantity: t.Quantity, Cost: d.Cost})
		} else {
			requested := append([]Portion(nil), t.Specific...)
			if method == Specific && len(requested) == 0 {
				return Result{}, fmt.Errorf("%s: specific matching needs explicit portions", t.Source)
			}
			if method == FIFO {
				remaining := t.Quantity
				fifo := []Portion{}
				for _, l := range state.Lots {
					if l.AcquiredAt.After(t.Date) {
						continue
					}
					q := min(remaining, l.Quantity)
					if q > 0 {
						fifo = append(fifo, Portion{Lot: l.ID, Quantity: q})
						remaining -= q
					}
					if remaining == 0 {
						break
					}
				}
				if remaining != 0 {
					return Result{}, fmt.Errorf("%s: insufficient inventory", t.Source)
				}
				if len(requested) > 0 {
					expected := map[string]int64{}
					for _, p := range fifo {
						expected[p.Lot] = p.Quantity
					}
					if len(expected) != len(requested) {
						return Result{}, fmt.Errorf("%s: source lot constraint conflicts with FIFO", t.Source)
					}
					for _, p := range requested {
						if expected[p.Lot] != p.Quantity {
							return Result{}, fmt.Errorf("%s: source lot constraint conflicts with FIFO", t.Source)
						}
					}
				}
				requested = fifo
			}
			var total int64
			selected := map[string]bool{}
			for _, p := range requested {
				if p.Quantity <= 0 || selected[p.Lot] {
					return Result{}, fmt.Errorf("%s: invalid specific portion", t.Source)
				}
				selected[p.Lot] = true
				var err error
				if total, err = add(total, p.Quantity); err != nil {
					return Result{}, err
				}
				found := false
				for i := range state.Lots {
					l := &state.Lots[i]
					if l.ID != p.Lot {
						continue
					}
					found = true
					if p.Quantity > l.Quantity || l.AcquiredAt.After(t.Date) {
						return Result{}, fmt.Errorf("%s: insufficient lot %s", t.Source, p.Lot)
					}
					cost := allocatedCost(l.Cost, p.Quantity, l.Quantity)
					l.Quantity -= p.Quantity
					l.Cost -= cost
					if d.Cost, err = add(d.Cost, cost); err != nil {
						return Result{}, err
					}
					d.Allocations = append(d.Allocations, Allocation{Lot: p.Lot, Quantity: p.Quantity, Cost: cost})
					break
				}
				if !found {
					return Result{}, fmt.Errorf("%s: unknown lot %s", t.Source, p.Lot)
				}
			}
			if total != t.Quantity {
				return Result{}, fmt.Errorf("%s: selected portions do not match sold quantity", t.Source)
			}
		}
		heldQuantity -= t.Quantity
		heldCost -= d.Cost
		d.Gain = t.Amount - d.Cost
		out.Disposals = append(out.Disposals, d)
	}
	if method != MovingAverage {
		remaining := make([]Lot, 0, len(state.Lots))
		for _, l := range state.Lots {
			if l.Quantity > 0 {
				remaining = append(remaining, l)
			}
		}
		state.Lots = remaining
	}
	out.State = state
	return out, nil
}
