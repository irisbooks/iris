package inventory

import (
	"math"
	"reflect"
	"testing"
	"time"
)

func trades() []Trade {
	date := func(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }
	return []Trade{
		{Source: "A", Date: date("2026-01-01"), Buy: true, Quantity: 10, Amount: 100000, Lot: "A"},
		{Source: "B", Date: date("2026-06-01"), Buy: true, Quantity: 10, Amount: 200000, Lot: "B"},
		{Source: "sale", Date: date("2026-12-31"), Quantity: 5, Amount: 120000},
	}
}

func TestAllocationAndInputImmutability(t *testing.T) {
	for _, tc := range []struct {
		method Method
		cost   int64
	}{{FIFO, 50000}, {MovingAverage, 75000}, {Specific, 100000}} {
		input := trades()
		if tc.method == Specific {
			input[2].Specific = []Portion{{Lot: "B", Quantity: 5}}
		}
		before := append([]Trade(nil), input...)
		r, err := Replay(input, State{}, tc.method)
		if err != nil {
			t.Fatal(err)
		}
		if r.Disposals[0].Cost != tc.cost || r.Disposals[0].Gain != 120000-tc.cost {
			t.Fatal(r)
		}
		if !reflect.DeepEqual(input, before) {
			t.Fatal("input mutated")
		}
		reversed := []Trade{input[2], input[1], input[0]}
		again, err := Replay(reversed, State{}, tc.method)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(r, again) {
			t.Fatal("file order changed result")
		}
	}
}

func TestImplicitFIFOAndAcquisitionIdentities(t *testing.T) {
	input := trades()
	input[0].Lot, input[1].Lot = "", ""
	got, err := Replay(input, State{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Method != FIFO || got.Disposals[0].Cost != 50000 || got.Disposals[0].Gain != 70000 || got.Disposals[0].Allocations[0].Lot != "A" {
		t.Fatalf("implicit FIFO: %+v", got)
	}
	if input[0].Lot != "" || input[1].Lot != "" {
		t.Fatal("derived identities mutated source trades")
	}
}

func TestRoundingAndStandaloneRemainingState(t *testing.T) {
	date := trades()[0].Date
	input := []Trade{{Source: "buy", Date: date, Buy: true, Quantity: 3, Amount: 100, Lot: "A"}}
	for i := 0; i < 3; i++ {
		input = append(input, Trade{Source: string(rune('a' + i)), Date: date.AddDate(0, 0, i+1), Quantity: 1, Amount: 50})
	}
	for _, m := range []Method{FIFO, MovingAverage} {
		r, err := Replay(input[:2], State{}, m)
		if err != nil {
			t.Fatal(err)
		}
		before := r.State
		continued, err := Replay(input[2:], before, m)
		if err != nil {
			t.Fatal(err)
		}
		full, err := Replay(input, State{}, m)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(continued.State, full.State) || continued.Disposals[1].Cost != 34 {
			t.Fatal(continued)
		}
		if m == MovingAverage && before.Pool.Quantity != 2 || m == FIFO && before.Lots[0].Quantity != 2 {
			t.Fatal("opening mutated")
		}
		var total int64
		for _, d := range full.Disposals {
			total += d.Cost
		}
		if total != 100 {
			t.Fatal(total)
		}
	}
}

func TestInventoryErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func([]Trade) []Trade
		method Method
	}{
		{"oversell", func(t []Trade) []Trade { t[2].Quantity = 21; return t }, FIFO},
		{"duplicate source", func(t []Trade) []Trade { t[1].Source = t[0].Source; return t }, FIFO},
		{"duplicate lot", func(t []Trade) []Trade { t[1].Lot = t[0].Lot; return t }, FIFO},
		{"missing specific", func(t []Trade) []Trade { return t }, Specific},
		{"unknown specific", func(t []Trade) []Trade { t[2].Specific = []Portion{{Lot: "missing", Quantity: 5}}; return t }, Specific},
		{"generic average", func(t []Trade) []Trade { return t }, "average"},
		{"FIFO constraint conflict", func(t []Trade) []Trade { t[2].Specific = []Portion{{Lot: "B", Quantity: 5}}; return t }, FIFO},
		{"overflow", func(t []Trade) []Trade { t[0].Amount = math.MaxInt64; return t }, FIFO},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Replay(tc.change(trades()), State{}, tc.method); err == nil {
				t.Fatal("accepted invalid inventory")
			}
		})
	}
}

func TestSameDaySequenceSurvivesContinuation(t *testing.T) {
	date := trades()[0].Date
	input := []Trade{
		{Source: "first", Date: date, Sequence: 1, Buy: true, Quantity: 2, Amount: 20, Lot: "Z"},
		{Source: "second", Date: date, Sequence: 2, Buy: true, Quantity: 2, Amount: 40, Lot: "A"},
		{Source: "sale", Date: date.AddDate(0, 0, 1), Quantity: 1, Amount: 30},
	}
	opening, err := Replay(input[:2], State{}, FIFO)
	if err != nil {
		t.Fatal(err)
	}
	continued, err := Replay(input[2:], opening.State, FIFO)
	if err != nil {
		t.Fatal(err)
	}
	if continued.Disposals[0].Cost != 10 || continued.Disposals[0].Allocations[0].Lot != "Z" {
		t.Fatal(continued)
	}
}
