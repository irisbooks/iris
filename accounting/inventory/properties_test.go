package inventory_test

// Property-based tests for I9 (TESTING.md): inventory and lots conserve
// quantity and cost basis, and rounding neither creates nor loses a minor
// unit except where a basis policy rounds a unit cost on purpose. Plain
// `go test` checks each property on testgen.Seeds; `go test -fuzz=FuzzX
// ./accounting/inventory` searches further.

import (
	"fmt"
	"math"
	"math/big"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/irisbooks/iris/accounting/inventory"
	"github.com/irisbooks/iris/internal/testgen"
)

const seedCount = 300

func addSeeds(f *testing.F) {
	for _, seed := range testgen.Seeds(seedCount) {
		f.Add(seed)
	}
}

// quantity is mostly a few units, so proportional costs rarely divide
// evenly, and sometimes many.
func quantity(s *testgen.Source) int64 {
	switch s.Intn(8) {
	case 7:
		return 1 + s.Int64n(1_000_000)
	case 5, 6:
		return 1 + s.Int64n(1000)
	default:
		return 1 + s.Int64n(12)
	}
}

// money is a cost or proceeds in minor units, zero included.
func money(s *testgen.Source) int64 {
	switch s.Intn(10) {
	case 9:
		return s.Int64n(1_000_000_000_000)
	case 6, 7, 8:
		return s.Int64n(1_000_000)
	case 0:
		return 0
	default:
		return s.Int64n(100)
	}
}

// history is a valid trade history: no sale takes more than is held on its
// date, and a sale by portions names lots that hold them.
type history struct {
	method  inventory.Method
	opening inventory.State
	trades  []inventory.Trade // in the order they happen
}

type heldLot struct {
	id       string
	quantity int64
}

func newHistory(data []byte) history {
	s := testgen.NewSource(data)
	h := history{method: testgen.Pick(s, []inventory.Method{inventory.FIFO, inventory.Specific, inventory.MovingAverage})}
	var lots []heldLot // in matching order: by acquisition
	var pooled int64
	if s.Chance(3) {
		if h.method == inventory.MovingAverage {
			pooled = quantity(s)
			h.opening.Pool = &inventory.Pool{Quantity: pooled, Cost: money(s)}
		} else {
			for i := range 1 + s.Intn(3) {
				l := inventory.Lot{ID: fmt.Sprintf("open-%d", i), Source: "opening", AcquiredAt: time.Date(2025, time.Month(1+i), 1, 0, 0, 0, 0, time.UTC), Sequence: i, Quantity: quantity(s), Cost: money(s)}
				h.opening.Lots = append(h.opening.Lots, l)
				lots = append(lots, heldLot{l.ID, l.Quantity})
			}
		}
	}
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 1 + s.Intn(30) {
		day = day.AddDate(0, 0, s.Intn(3))
		t := inventory.Trade{Source: fmt.Sprintf("t%02d", i), Date: day, Sequence: i, Amount: money(s)}
		held := pooled
		if h.method != inventory.MovingAverage {
			held = 0
			for _, l := range lots {
				held += l.quantity
			}
		}
		if held == 0 || s.Chance(2) {
			t.Buy, t.Quantity = true, quantity(s)
			if s.Chance(3) {
				t.Lot = fmt.Sprintf("lot-%02d", i)
			}
			pooled += t.Quantity
			lots = append(lots, heldLot{either(t.Lot, t.Source), t.Quantity})
			h.trades = append(h.trades, t)
			continue
		}
		t.Quantity = 1 + s.Int64n(held)
		switch h.method {
		case inventory.MovingAverage:
			pooled -= t.Quantity
		case inventory.FIFO:
			left := t.Quantity
			for i := range lots {
				take := min(left, lots[i].quantity)
				lots[i].quantity -= take
				left -= take
			}
		case inventory.Specific:
			// Take a random part of lots in a random order, then whatever
			// is still needed from the front.
			taken := map[string]int64{}
			var order []string
			left := t.Quantity
			for _, k := range s.Perm(len(lots)) {
				if lots[k].quantity == 0 || left == 0 {
					continue
				}
				take := min(left, 1+s.Int64n(lots[k].quantity))
				taken[lots[k].id] += take
				order = append(order, lots[k].id)
				lots[k].quantity -= take
				left -= take
			}
			for k := range lots {
				take := min(left, lots[k].quantity)
				if take == 0 {
					continue
				}
				if taken[lots[k].id] == 0 {
					order = append(order, lots[k].id)
				}
				taken[lots[k].id] += take
				lots[k].quantity -= take
				left -= take
			}
			for _, id := range order {
				t.Specific = append(t.Specific, inventory.Portion{Lot: id, Quantity: taken[id]})
			}
		}
		h.trades = append(h.trades, t)
	}
	return h
}

// either is a, or b when a is empty: a purchase's lot is its source unless
// it names one.
func either(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// FuzzReplayConserves checks I9 for lot matching and the moving-average
// pool: quantity and cost are conserved in total and lot by lot, each
// allocation is the lot's cost in proportion to the quantity taken, rounded
// down, and a lot or pool that empties keeps no cost. FIFO takes the oldest
// lots first and agrees with matching by the same portions; neither the
// order trades arrive in nor replaying in two parts, carrying the state
// across as between books, changes the result; and selling more than is
// held is refused.
func FuzzReplayConserves(f *testing.F) {
	addSeeds(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		h := newHistory(data)
		r, err := inventory.Replay(h.trades, h.opening, h.method)
		if err != nil {
			t.Fatalf("a valid %s history was refused: %v", h.method, err)
		}
		checkConservation(t, h, r)

		shuffled := slices.Clone(h.trades)
		testgen.NewSource(data).Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		if again, err := inventory.Replay(shuffled, h.opening, h.method); err != nil || !reflect.DeepEqual(again, r) {
			t.Fatalf("the order trades arrive in changed the result (%v)", err)
		}

		split := len(h.trades) / 2
		first, err := inventory.Replay(h.trades[:split], h.opening, h.method)
		if err != nil {
			t.Fatalf("the first part was refused: %v", err)
		}
		second, err := inventory.Replay(h.trades[split:], first.State, h.method)
		if err != nil {
			t.Fatalf("the second part was refused: %v", err)
		}
		if !reflect.DeepEqual(second.State, r.State) || !reflect.DeepEqual(append(slices.Clone(first.Disposals), second.Disposals...), r.Disposals) {
			t.Fatalf("replaying in two parts differs from one run")
		}

		if h.method == inventory.FIFO {
			portions := map[string][]inventory.Portion{}
			for _, d := range r.Disposals {
				for _, a := range d.Allocations {
					portions[d.Source] = append(portions[d.Source], inventory.Portion{Lot: a.Lot, Quantity: a.Quantity})
				}
			}
			named := slices.Clone(h.trades)
			for i := range named {
				named[i].Specific = portions[named[i].Source]
			}
			for _, method := range []inventory.Method{inventory.Specific, inventory.FIFO} {
				again, err := inventory.Replay(named, h.opening, method)
				if err != nil || !reflect.DeepEqual(again.State, r.State) || !reflect.DeepEqual(again.Disposals, r.Disposals) {
					t.Fatalf("%s with FIFO's own portions named differs from FIFO (%v)", method, err)
				}
			}
		}

		if h.method != inventory.Specific {
			held := heldQuantity(r.State)
			last := h.trades[len(h.trades)-1]
			oversell := inventory.Trade{Source: "oversell", Date: last.Date.AddDate(0, 0, 1), Quantity: held + 1}
			if _, err := inventory.Replay(append(slices.Clone(h.trades), oversell), h.opening, h.method); err == nil {
				t.Fatalf("selling %d when %d are held was accepted", held+1, held)
			}
		}
	})
}

func heldQuantity(s inventory.State) int64 {
	if s.Pool != nil {
		return s.Pool.Quantity
	}
	var q int64
	for _, l := range s.Lots {
		q += l.Quantity
	}
	return q
}

// lotState is a lot's quantity and cost as the trades consume it.
type lotState struct{ quantity, cost int64 }

func checkConservation(t *testing.T, h history, r inventory.Result) {
	t.Helper()
	const poolLot = "" // the moving-average pool's allocations name no lot
	lots := map[string]*lotState{}
	var order []string // acquisition order, the order FIFO takes lots in
	var inQ, inC int64
	if h.opening.Pool != nil {
		lots[poolLot] = &lotState{h.opening.Pool.Quantity, h.opening.Pool.Cost}
		inQ, inC = h.opening.Pool.Quantity, h.opening.Pool.Cost
	}
	for _, l := range h.opening.Lots {
		lots[l.ID] = &lotState{l.Quantity, l.Cost}
		order = append(order, l.ID)
		inQ += l.Quantity
		inC += l.Cost
	}
	amounts := map[string]int64{}
	disposals := map[string]inventory.Disposal{}
	for _, d := range r.Disposals {
		disposals[d.Source] = d
	}
	var outQ, outC int64
	for _, trade := range h.trades {
		amounts[trade.Source] = trade.Amount
		if trade.Buy {
			id := either(trade.Lot, trade.Source)
			if h.method == inventory.MovingAverage {
				id = poolLot
			}
			if lots[id] == nil {
				lots[id] = &lotState{}
				order = append(order, id)
			}
			lots[id].quantity += trade.Quantity
			lots[id].cost += trade.Amount
			inQ += trade.Quantity
			inC += trade.Amount
			continue
		}
		d, ok := disposals[trade.Source]
		if !ok || d.Quantity != trade.Quantity {
			t.Fatalf("%s: sold %d, disposal %+v", trade.Source, trade.Quantity, d)
		}
		if h.method == inventory.FIFO {
			// Oldest first: whole lots in acquisition order, then part of one.
			var want []inventory.Portion
			left := trade.Quantity
			for _, id := range order {
				if take := min(left, lots[id].quantity); take > 0 {
					want = append(want, inventory.Portion{Lot: id, Quantity: take})
					left -= take
				}
			}
			var got []inventory.Portion
			for _, a := range d.Allocations {
				got = append(got, inventory.Portion{Lot: a.Lot, Quantity: a.Quantity})
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s: FIFO took %v, the oldest lots are %v", trade.Source, got, want)
			}
		}
		var q, c int64
		for _, a := range d.Allocations {
			lot := lots[a.Lot]
			if lot == nil || a.Quantity <= 0 || a.Quantity > lot.quantity || a.Cost < 0 {
				t.Fatalf("%s: allocation %+v from lot %+v", trade.Source, a, lot)
			}
			// a.Cost = ⌊lot.cost × a.Quantity / lot.quantity⌋
			share := new(big.Int).Mul(big.NewInt(lot.cost), big.NewInt(a.Quantity))
			low := new(big.Int).Mul(big.NewInt(a.Cost), big.NewInt(lot.quantity))
			high := new(big.Int).Add(low, big.NewInt(lot.quantity))
			if low.Cmp(share) > 0 || share.Cmp(high) >= 0 {
				t.Fatalf("%s: %d of lot %q (%d for %d) cost %d, not its share rounded down", trade.Source, a.Quantity, a.Lot, lot.cost, lot.quantity, a.Cost)
			}
			lot.quantity -= a.Quantity
			lot.cost -= a.Cost
			if lot.quantity == 0 && lot.cost != 0 {
				t.Fatalf("%s: lot %q emptied with %d of cost left", trade.Source, a.Lot, lot.cost)
			}
			q += a.Quantity
			c += a.Cost
		}
		if q != d.Quantity || c != d.Cost || d.Gain != amounts[d.Source]-d.Cost {
			t.Fatalf("%s: allocations total %d for %d, disposal says %d for %d with gain %d on %d", d.Source, q, c, d.Quantity, d.Cost, d.Gain, amounts[d.Source])
		}
		outQ += q
		outC += c
	}

	var heldQ, heldC int64
	if p := r.State.Pool; p != nil {
		heldQ, heldC = p.Quantity, p.Cost
		if want := lots[poolLot]; want != nil && (p.Quantity != want.quantity || p.Cost != want.cost) {
			t.Fatalf("pool %+v, allocations leave %+v", *p, *want)
		}
	}
	remaining := map[string]lotState{}
	for _, l := range r.State.Lots {
		remaining[l.ID] = lotState{l.Quantity, l.Cost}
		heldQ += l.Quantity
		heldC += l.Cost
	}
	if inQ != heldQ+outQ || inC != heldC+outC {
		t.Fatalf("in %d units for %d; out %d for %d; held %d for %d", inQ, inC, outQ, outC, heldQ, heldC)
	}
	if h.method != inventory.MovingAverage {
		want := map[string]lotState{}
		for id, lot := range lots {
			if lot.quantity > 0 {
				want[id] = *lot
			}
		}
		if !reflect.DeepEqual(remaining, want) {
			t.Fatalf("lots held %v, allocations leave %v", remaining, want)
		}
	}
}

// basisHistory is a valid custody history: no disposal or transfer takes
// more than the account holds, and an account that empties records no
// carrying amount left.
type basisHistory struct {
	policy  inventory.BasisPolicy
	opening []inventory.Holding
	moves   []inventory.Movement
	// held is each account's quantity and carrying amount at the end.
	held map[string][2]int64
}

func newBasisHistory(data []byte) basisHistory {
	s := testgen.NewSource(data)
	h := basisHistory{
		policy: inventory.BasisPolicy{
			Method:       testgen.Pick(s, []string{"moving-average", "unit-average"}),
			RoundUp:      s.Chance(2),
			UnitQuantity: testgen.Pick(s, []int64{1, 100, 10_000}),
			PoolAccounts: s.Chance(2),
		},
		held: map[string][2]int64{},
	}
	accounts := []string{"bank", "broker", "rsu"}
	for _, a := range accounts {
		if s.Chance(4) {
			q, carrying := quantity(s), money(s)
			h.opening = append(h.opening, inventory.Holding{Account: a, Quantity: q, Basis: money(s), Carrying: carrying})
			h.held[a] = [2]int64{q, carrying}
		}
	}
	// recorded is what leaves the carrying amount with q of an account's
	// holding: all of it when the holding empties.
	recorded := func(a string, q int64) int64 {
		held := h.held[a]
		if q == held[0] {
			return held[1]
		}
		return s.Int64n(held[1] + 1)
	}
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 1 + s.Intn(30) {
		day = day.AddDate(0, 0, s.Intn(3))
		var holders []string
		for _, a := range accounts {
			if h.held[a][0] > 0 {
				holders = append(holders, a)
			}
		}
		m := inventory.Movement{Source: fmt.Sprintf("m%02d", i), Date: day, Sequence: i}
		switch {
		case len(holders) == 0 || s.Chance(3):
			m.Account, m.Acquire, m.Quantity, m.Amount = testgen.Pick(s, accounts), true, quantity(s), money(s)
			held := h.held[m.Account]
			h.held[m.Account] = [2]int64{held[0] + m.Quantity, held[1] + m.Amount}
			h.moves = append(h.moves, m)
		case s.Chance(3):
			from := testgen.Pick(s, holders)
			to := testgen.Pick(s, slices.DeleteFunc(slices.Clone(accounts), func(a string) bool { return a == from }))
			q := 1 + s.Int64n(h.held[from][0])
			amount := recorded(from, q)
			out := inventory.Movement{Source: m.Source + "-out", Account: from, Transfer: m.Source, Date: day, Sequence: i, Quantity: q, Amount: amount}
			in := inventory.Movement{Source: m.Source + "-in", Account: to, Transfer: m.Source, Date: day, Sequence: i, Acquire: true, Quantity: q, Amount: amount}
			held, dest := h.held[from], h.held[to]
			h.held[from] = [2]int64{held[0] - q, held[1] - amount}
			h.held[to] = [2]int64{dest[0] + q, dest[1] + amount}
			h.moves = append(h.moves, out, in)
		default:
			m.Account = testgen.Pick(s, holders)
			m.Quantity = 1 + s.Int64n(h.held[m.Account][0])
			m.Amount = recorded(m.Account, m.Quantity)
			held := h.held[m.Account]
			h.held[m.Account] = [2]int64{held[0] - m.Quantity, held[1] - m.Amount}
			h.moves = append(h.moves, m)
		}
	}
	return h
}

// FuzzReplayBasisConserves checks I9 for tax basis: each account keeps the
// quantity and carrying amount its movements leave; an acquisition adds its
// amount to basis and a transfer moves basis without changing the total; the
// exact moving average conserves basis to the minor unit; a rounded unit
// average moves it at each disposal by no more than rounding the unit cost
// allows; and replaying one movement at a time, carrying holdings across, or
// in another order gives the same result.
func FuzzReplayBasisConserves(f *testing.F) {
	addSeeds(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		h := newBasisHistory(data)
		r, err := inventory.ReplayBasis(h.moves, h.opening, h.policy)
		if err != nil {
			t.Fatalf("a valid history was refused under %+v: %v", h.policy, err)
		}
		got := map[string][2]int64{}
		for _, holding := range r.Holdings {
			got[holding.Account] = [2]int64{holding.Quantity, holding.Carrying}
			if holding.Basis < 0 {
				t.Fatalf("%s: negative basis %d", holding.Account, holding.Basis)
			}
		}
		for a, held := range h.held {
			if held[0] == 0 {
				delete(h.held, a)
			}
		}
		if !reflect.DeepEqual(got, h.held) {
			t.Fatalf("holdings (quantity, carrying) %v, movements leave %v", got, h.held)
		}

		shuffled := slices.Clone(h.moves)
		testgen.NewSource(data).Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		if again, err := inventory.ReplayBasis(shuffled, h.opening, h.policy); err != nil || !reflect.DeepEqual(again, r) {
			t.Fatalf("the order movements arrive in changed the result (%v)", err)
		}

		holdings := h.opening
		var disposals []inventory.BasisDisposal
		var acquired, disposed int64
		for i := 0; i < len(h.moves); i++ {
			step := h.moves[i : i+1]
			if h.moves[i].Transfer != "" {
				step = h.moves[i : i+2]
				i++
			}
			before := holdings
			next, err := inventory.ReplayBasis(step, holdings, h.policy)
			if err != nil {
				t.Fatalf("%s alone was refused: %v", step[0].Source, err)
			}
			holdings, disposals = next.Holdings, append(disposals, next.Disposals...)
			m := step[0]
			switch {
			case m.Transfer != "":
				if total(before, "", true) != total(holdings, "", true) {
					t.Fatalf("transfer %s changed total basis from %d to %d", m.Transfer, total(before, "", true), total(holdings, "", true))
				}
				// The source's basis moves in proportion, rounded down.
				from, to := m.Account, step[1].Account
				if m.Acquire {
					from, to = to, from
				}
				want, err := inventory.MulDiv(total(before, from, false), m.Quantity, quantityOf(before, from, false), false)
				if moved := total(holdings, to, false) - total(before, to, false); err != nil || moved != want {
					t.Fatalf("transfer %s moved %d of basis, its share is %d (%v)", m.Transfer, moved, want, err)
				}
			case m.Acquire:
				acquired += m.Amount
				if total(holdings, m.Account, false) != total(before, m.Account, false)+m.Amount {
					t.Fatalf("%s: acquiring %d moved basis from %d to %d", m.Source, m.Amount, total(before, m.Account, false), total(holdings, m.Account, false))
				}
			default:
				cost := next.Disposals[0].Cost
				disposed += cost
				was, now := total(before, m.Account, h.policy.PoolAccounts), total(holdings, m.Account, h.policy.PoolAccounts)
				drift := was - cost - now
				if h.policy.Method == "moving-average" && drift != 0 {
					t.Fatalf("%s: basis %d less cost %d left %d", m.Source, was, cost, now)
				}
				// The unit cost is the average rounded to a whole minor unit
				// per UnitQuantity, so over the q units held it is off by
				// less than q/UnitQuantity either way; rounding the cost and
				// the remainder down loses less than two more.
				q, unit := quantityOf(before, m.Account, h.policy.PoolAccounts), h.policy.UnitQuantity
				if drift*unit >= q+2*unit || -drift*unit >= q {
					t.Fatalf("%s: basis %d less cost %d left %d, off by more than rounding allows for %d units at %d per unit cost", m.Source, was, cost, now, q, unit)
				}
			}
		}
		if !reflect.DeepEqual(holdings, r.Holdings) || !reflect.DeepEqual(nonNil(disposals), r.Disposals) {
			t.Fatalf("replaying one movement at a time differs from one run")
		}
		if h.policy.Method == "moving-average" && total(h.opening, "", true)+acquired-disposed != total(r.Holdings, "", true) {
			t.Fatalf("basis in %d + %d, out %d, held %d", total(h.opening, "", true), acquired, disposed, total(r.Holdings, "", true))
		}
	})
}

// total is the basis of account, or of every account when pooled.
func total(holdings []inventory.Holding, account string, pooled bool) int64 {
	var sum int64
	for _, h := range holdings {
		if pooled || h.Account == account {
			sum += h.Basis
		}
	}
	return sum
}

func quantityOf(holdings []inventory.Holding, account string, pooled bool) int64 {
	var sum int64
	for _, h := range holdings {
		if pooled || h.Account == account {
			sum += h.Quantity
		}
	}
	return sum
}

func nonNil(d []inventory.BasisDisposal) []inventory.BasisDisposal {
	if d == nil {
		return []inventory.BasisDisposal{}
	}
	return d
}

// FuzzMulDiv checks the ratio every basis calculation uses: the result is
// a × b / d rounded down, or up when asked, and it is refused only for
// negative inputs, a zero denominator or a result beyond int64.
func FuzzMulDiv(f *testing.F) {
	for _, v := range [][3]int64{{0, 0, 1}, {7, 3, 2}, {10, 1, 3}, {math.MaxInt64, 2, 2}, {math.MaxInt64, 2, 1}, {math.MaxInt64, math.MaxInt64, math.MaxInt64}, {-1, 1, 1}, {1, 1, 0}} {
		f.Add(v[0], v[1], v[2], false)
		f.Add(v[0], v[1], v[2], true)
	}
	f.Fuzz(func(t *testing.T, a, b, d int64, up bool) {
		q, err := inventory.MulDiv(a, b, d, up)
		product := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
		if a < 0 || b < 0 || d <= 0 {
			if err == nil {
				t.Fatalf("MulDiv(%d, %d, %d) accepted", a, b, d)
			}
			return
		}
		want, rem := new(big.Int).QuoRem(product, big.NewInt(d), new(big.Int))
		if up && rem.Sign() != 0 {
			want.Add(want, big.NewInt(1))
		}
		if !want.IsInt64() {
			if err == nil {
				t.Fatalf("MulDiv(%d, %d, %d, %v) = %d, the ratio is %s", a, b, d, up, q, want)
			}
			return
		}
		if err != nil || q != want.Int64() {
			t.Fatalf("MulDiv(%d, %d, %d, %v) = %d (%v), want %s", a, b, d, up, q, err, want)
		}
	})
}
