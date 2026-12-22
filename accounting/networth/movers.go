package networth

import (
	"math/big"
	"sort"
	"time"

	"github.com/irisbooks/iris/money"
)

// MoverKind classifies why a position's value moved over the period, so the
// UI can read a price swing differently from a buy/sell.
type MoverKind string

const (
	// MoverPrice — quantity unchanged; the value moved purely on revaluation.
	// For a currency unit the price IS the FX rate, so its price effect is its
	// FX move.
	MoverPrice MoverKind = "PRICE"
	// MoverFlow — quantity or book value changed (a buy/sell, money in or
	// out), possibly alongside a price move.
	MoverFlow MoverKind = "FLOW"
	// MoverNew — the position was not counted in the prior statement (a
	// first appearance).
	MoverNew MoverKind = "NEW"
	// MoverClosed — the position was counted before and is gone now (fully
	// disposed, or no longer counted).
	MoverClosed MoverKind = "CLOSED"
)

// Mover is one position's contribution to the period change in net worth,
// keyed by (Account, Unit) across every counted book — so a year-end, where
// the same holding moves from one year's book to the next, is not read as a
// sale and a purchase. DeltaMinor is the headline change in the reporting
// currency's minor units; QuantityEffect + PriceEffect decompose it EXACTLY
// (the flow valued at the prior price + the revaluation at the current
// quantity — a standard two-factor split with no residual).
type Mover struct {
	Account        string    `json:"account"`
	Unit           string    `json:"unit"`
	DeltaMinor     int64     `json:"deltaMinor" amount:"currency,as=delta"`
	QuantityEffect int64     `json:"quantityEffect" amount:"currency"`
	PriceEffect    int64     `json:"priceEffect" amount:"currency"`
	PrevValue      int64     `json:"prevValue" amount:"currency"`
	CurrValue      int64     `json:"currValue" amount:"currency"`
	Kind           MoverKind `json:"kind"`
}

// MoversResult is the period-over-period attribution behind the hero delta:
// the per-position movers (ranked by absolute change, largest first) plus the
// period bounds and the two totals they explain. The sum of every mover's
// DeltaMinor equals CurrTotal − PrevTotal — movers partition the headline
// change, they don't sample it.
type MoversResult struct {
	Currency      string    `json:"currency"`
	CurrencyScale int       `json:"currencyScale" amountscale:"currency"`
	AsOf          time.Time `json:"asOf"`
	ComparedTo    time.Time `json:"comparedTo"`
	PrevTotal     int64     `json:"prevTotal" amount:"currency"`
	CurrTotal     int64     `json:"currTotal" amount:"currency"`
	DeltaMinor    int64     `json:"deltaMinor" amount:"currency,as=delta"`
	Movers        []Mover   `json:"movers"`
}

// moverKey identifies a position across books.
type moverKey struct{ account, unit string }

// moverPos is the per-key sum of a statement's counted positions.
type moverPos struct {
	value      int64
	quantity   int64
	scale      int
	valueMicro int64 // the unit's price when every counted part was priced, else 0
}

// sumByKey sums a statement's counted positions per (account, unit) across
// books. The price is per unit (prices are per user, not per book), so a
// key's price-basis parts share one ValueMicro; a key that mixes bases has
// no single price and its change is attributed to the flow. Quantities of
// the same unit recorded at different scales in two books are brought to
// the larger scale before they add.
func sumByKey(st Statement) map[moverKey]moverPos {
	out := make(map[moverKey]moverPos, len(st.Positions))
	mixed := map[moverKey]bool{}
	for _, vp := range st.Positions {
		if !vp.Priced {
			continue
		}
		k := moverKey{vp.Account, vp.Unit}
		cur, seen := out[k]
		micro := int64(0)
		if vp.Basis == BasisPrice {
			micro = vp.ValueMicro
		}
		if !seen {
			out[k] = moverPos{value: vp.Value, quantity: vp.Quantity, scale: vp.UnitScale, valueMicro: micro}
			continue
		}
		cur.value += vp.Value
		q := vp.Quantity
		var err error
		switch {
		case vp.UnitScale > cur.scale:
			cur.quantity, err = rescale(cur.quantity, vp.UnitScale-cur.scale)
			cur.scale = vp.UnitScale
		case vp.UnitScale < cur.scale:
			q, err = rescale(q, cur.scale-vp.UnitScale)
		}
		var tooMany error
		cur.quantity, tooMany = money.Add(cur.quantity, q)
		// A quantity too large to hold can't split the change by price.
		if micro != cur.valueMicro || err != nil || tooMany != nil {
			mixed[k] = true
		}
		out[k] = cur
	}
	for k := range mixed {
		p := out[k]
		p.valueMicro = 0
		out[k] = p
	}
	return out
}

func rescale(q int64, digits int) (int64, error) {
	return money.Ratio(new(big.Int).Mul(big.NewInt(q), money.Pow10(digits)), big.NewInt(1), money.Down)
}

func sameQuantity(a, b moverPos) bool {
	return new(big.Int).Mul(big.NewInt(a.quantity), money.Pow10(b.scale)).Cmp(new(big.Int).Mul(big.NewInt(b.quantity), money.Pow10(a.scale))) == 0
}

// quantityEffect is the change in quantity from prev to curr, valued at the
// old price.
func quantityEffect(curr, prev moverPos, currencyScale int) (int64, error) {
	now, err := valueMinor(curr.quantity, curr.scale, prev.valueMicro, currencyScale)
	if err != nil {
		return 0, err
	}
	before, err := valueMinor(prev.quantity, prev.scale, prev.valueMicro, currencyScale)
	if err != nil {
		return 0, err
	}
	return money.Sub(now, before)
}

// Movers explains the change in net worth from prev to curr by diffing the two
// valued statements per (account, unit), summed across books. It is PURE — the
// caller hands it two statements (current + a prior month-end), both already
// valued in the same reporting currency. Zero-change positions are dropped;
// the rest sort by absolute change, largest first.
//
// Decomposition: a priced holding's change is q_c·p_c − q_p·p_p. The quantity
// effect is the flow valued at the OLD price, (q_c − q_p)·p_p; the price
// effect is the remainder, which equals q_c·(p_c − p_p) — the revaluation at
// the NEW quantity. The two sum to the delta exactly. A position valued at
// book value has no price, so its whole change is flow; so is the change of
// a position with no prior priced anchor (new, newly priced, or gone).
func Movers(curr, prev Statement) MoversResult {
	res := MoversResult{
		Currency:      curr.Currency,
		CurrencyScale: curr.CurrencyScale,
		AsOf:          curr.AsOf,
		ComparedTo:    prev.AsOf,
		PrevTotal:     prev.Total,
		CurrTotal:     curr.Total,
		DeltaMinor:    curr.Total - prev.Total,
		Movers:        []Mover{},
	}

	c := sumByKey(curr)
	p := sumByKey(prev)

	seen := make(map[moverKey]struct{}, len(c)+len(p))
	consider := func(k moverKey) {
		if _, ok := seen[k]; ok {
			return
		}
		seen[k] = struct{}{}

		cv, hasC := c[k]
		pv, hasP := p[k]
		delta := cv.value - pv.value
		if delta == 0 {
			return
		}

		m := Mover{
			Account:    k.account,
			Unit:       k.unit,
			DeltaMinor: delta,
			PrevValue:  pv.value,
			CurrValue:  cv.value,
		}
		switch {
		case !hasP:
			m.QuantityEffect = delta
			m.Kind = MoverNew
		case !hasC:
			m.QuantityEffect = delta
			m.Kind = MoverClosed
		case pv.valueMicro == 0 || cv.valueMicro == 0:
			// Book value, or no price on one side: no price to split by.
			m.QuantityEffect = delta
			m.Kind = MoverFlow
		default:
			effect, err := quantityEffect(cv, pv, curr.CurrencyScale)
			var rest int64
			if err == nil {
				rest, err = money.Sub(delta, effect)
			}
			if err != nil {
				// Too large to split: the whole change is flow.
				m.QuantityEffect = delta
				m.Kind = MoverFlow
				break
			}
			m.QuantityEffect, m.PriceEffect = effect, rest
			if sameQuantity(cv, pv) {
				m.Kind = MoverPrice
			} else {
				m.Kind = MoverFlow
			}
		}
		res.Movers = append(res.Movers, m)
	}
	for k := range c {
		consider(k)
	}
	for k := range p {
		consider(k)
	}

	sort.Slice(res.Movers, func(i, j int) bool {
		a, b := res.Movers[i], res.Movers[j]
		ai, bi := abs64(a.DeltaMinor), abs64(b.DeltaMinor)
		if ai != bi {
			return ai > bi
		}
		if a.Unit != b.Unit {
			return a.Unit < b.Unit
		}
		return a.Account < b.Account
	})
	return res
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
