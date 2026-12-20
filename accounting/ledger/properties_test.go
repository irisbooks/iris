package ledger_test

// A property-based test for I9 (TESTING.md) where a book meets the inventory
// engine. Plain `go test` checks it on testgen.Seeds; `go test
// -fuzz=FuzzInventoryComparisonConserves ./accounting/ledger` searches
// further.

import (
	"bytes"
	"fmt"
	"reflect"
	"testing"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/inventory"
	"github.com/irisbooks/iris/accounting/ledger"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/testgen"
)

type holding struct{ account, unit string }

// holdings are the positions a generated book trades: two units in one
// account, and one of them in a second account, so neither the account nor
// the unit alone identifies a position.
var holdings = []holding{{"Assets:Investments", "FUND"}, {"Assets:Investments", "COIN"}, {"Assets:Crypto", "COIN"}}

const (
	bank = "Assets:Bank"
	gain = "Income:Gain"
)

var units = book.Units{Units: []book.UnitDef{{Symbol: "FUND", Scale: 0}, {Symbol: "COIN", Scale: 8}}}

type lot struct {
	id       string
	quantity int64
}

// tradingBook is a year of buying and selling in config/book.yaml's
// inventory method, each sale recorded at a cost the replay will correct,
// plus drafts that sell more than is held, which no calculation may count.
type tradingBook struct {
	method   inventory.Method
	journals []book.Journal
	sales    map[holding]int // posted sale lines
}

func newTradingBook(data []byte) tradingBook {
	s := testgen.NewSource(data)
	b := tradingBook{method: testgen.Pick(s, []inventory.Method{inventory.FIFO, inventory.Specific, inventory.MovingAverage}), sales: map[holding]int{}}
	held := map[holding][]lot{}
	total := func(h holding) int64 {
		var q int64
		for _, l := range held[h] {
			q += l.quantity
		}
		return q
	}
	day := testgen.From
	for i := range 1 + s.Intn(30) {
		day = day.AddDate(0, 0, s.Intn(25))
		if day.After(testgen.To) {
			break
		}
		j := book.Journal{
			SchemaVersion: 1,
			Date:          book.Date{Time: day},
			Status:        book.StatusPosted,
			// Same-day trades replay in file order, which is generation
			// order here.
			FilePath: fmt.Sprintf("journals/%d-%02d/t%03d.md", day.Year(), day.Month(), i),
		}
		var sellable []holding
		for _, h := range holdings {
			if total(h) > 0 {
				sellable = append(sellable, h)
			}
		}
		draft := s.Chance(8)
		switch {
		case draft:
			// An unfinished sale of more than the book holds.
			h := testgen.Pick(s, holdings)
			j.Status = book.StatusDraft
			j.Lines = []book.JournalLine{
				{Account: h.account, Unit: h.unit, Side: book.SideCredit, Quantity: total(h) + 1 + s.Int64n(10), Credit: 1 + money(s)},
				{Account: bank, Side: book.SideDebit},
			}
			j.Lines[1].Debit = j.Lines[0].Credit
		case len(sellable) == 0 || s.Chance(2):
			var paid int64
			for range 1 + s.Intn(2) {
				h := testgen.Pick(s, holdings)
				q := 1 + s.Int64n(1000)
				// A cost of at least one minor unit per unit of quantity
				// keeps every allocation above zero, which the comparison
				// needs (it refuses a zero-cost disposal posting).
				l := book.JournalLine{Account: h.account, Unit: h.unit, Side: book.SideDebit, Quantity: q, Debit: q + money(s)}
				if b.method == inventory.Specific || s.Chance(3) {
					l.Lot = fmt.Sprintf("lot-%03d-%d", i, len(j.Lines))
				}
				id := l.Lot
				if id == "" {
					id = fmt.Sprintf("%s#%d", j.FilePath, len(j.Lines))
				}
				held[h] = append(held[h], lot{id, q})
				paid += l.Debit
				j.Lines = append(j.Lines, l)
			}
			j.Lines = append(j.Lines, book.JournalLine{Account: bank, Side: book.SideCredit, Credit: paid})
		default:
			var proceeds, recorded int64
			for range 1 + s.Intn(2) {
				var candidates []holding
				for _, h := range holdings {
					if total(h) > 0 {
						candidates = append(candidates, h)
					}
				}
				if len(candidates) == 0 {
					break
				}
				h := testgen.Pick(s, candidates)
				l := book.JournalLine{Account: h.account, Unit: h.unit, Side: book.SideCredit, Credit: 1 + money(s)}
				if b.method == inventory.Specific {
					var open []int
					for k, x := range held[h] {
						if x.quantity > 0 {
							open = append(open, k)
						}
					}
					k := testgen.Pick(s, open)
					l.Lot, l.Quantity = held[h][k].id, 1+s.Int64n(held[h][k].quantity)
					held[h][k].quantity -= l.Quantity
				} else {
					l.Quantity = 1 + s.Int64n(total(h))
					left := l.Quantity
					for k := range held[h] {
						take := min(left, held[h][k].quantity)
						held[h][k].quantity -= take
						left -= take
					}
				}
				b.sales[h]++
				recorded += l.Credit
				proceeds += 1 + money(s)
				j.Lines = append(j.Lines, l)
			}
			j.Lines = append(j.Lines, book.JournalLine{Account: bank, Side: book.SideDebit, Debit: proceeds})
			// The recorded gain, sometimes broken into two lines, which the
			// correction must leave as they are and add its own beside.
			diff := proceeds - recorded
			parts := []int64{diff}
			if (diff >= 2 || diff <= -2) && s.Chance(4) {
				first := 1 + s.Int64n(max(diff, -diff)-1)
				if diff < 0 {
					first = -first
				}
				parts = []int64{first, diff - first}
			}
			for _, part := range parts {
				switch {
				case part > 0:
					j.Lines = append(j.Lines, book.JournalLine{Account: gain, Side: book.SideCredit, Credit: part})
				case part < 0:
					j.Lines = append(j.Lines, book.JournalLine{Account: gain, Side: book.SideDebit, Debit: -part})
				}
			}
		}
		b.journals = append(b.journals, j)
	}
	return b
}

func money(s *testgen.Source) int64 {
	switch s.Intn(10) {
	case 9:
		return s.Int64n(1_000_000_000)
	case 5, 6, 7, 8:
		return s.Int64n(100_000)
	default:
		return s.Int64n(100)
	}
}

func (b tradingBook) inputs(t *testing.T) ledger.Inputs {
	t.Helper()
	config := fmt.Sprintf(`schema_version: 1
name: Trading
region: US
currency: JPY
fiscal_year: %d
fiscal_start_month: 1
units: [{symbol: FUND, scale: 0}, {symbol: COIN, scale: 8}]
inventory:
  params:
    method: %s
    accounts: {exact: [Assets:Investments, Assets:Crypto]}
    gain_account: %s
`, testgen.FiscalYear, b.method, gain)
	d, err := book.ParseDocument(book.FileBook, []byte(config))
	if err != nil {
		t.Fatal(err)
	}
	in := ledger.Inputs{Config: d}
	for _, j := range b.journals {
		written, err := book.SerializeJournal(j, 0, units)
		if err != nil {
			t.Fatal(err)
		}
		d, err := book.ParseDocument(j.FilePath, written)
		if err != nil {
			t.Fatal(err)
		}
		in.Journals = append(in.Journals, d)
	}
	return in
}

// FuzzInventoryComparisonConserves checks I9 through the ledger's
// calculated-inventory comparison, which replays each holding and replaces
// every sale's recorded cost with the replayed one: each journal still
// balances; each holding's account carries exactly the quantity and cost
// the replay still holds; the gain account moves by the recorded cost less
// the replayed cost, to the minor unit; drafts count for nothing; the source
// files are left as they were; and the order files arrive in changes no
// figure.
func FuzzInventoryComparisonConserves(f *testing.F) {
	for _, seed := range testgen.Seeds(200) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		b := newTradingBook(data)
		in := b.inputs(t)
		before := make([][]byte, len(in.Journals))
		for i, d := range in.Journals {
			before[i], _ = d.Serialize()
		}
		r, err := ledger.Build(in, ledger.Selection{Mode: accounting.Comparison})
		if err != nil {
			t.Fatalf("a %s trading book was refused: %v", b.method, err)
		}
		for i, d := range in.Journals {
			if after, _ := d.Serialize(); !bytes.Equal(before[i], after) {
				t.Fatalf("%s: the comparison changed its source", d.Path)
			}
		}

		type position struct{ quantity, cost int64 }
		carried := map[holding]position{}
		var gainBefore, gainAfter int64
		for _, j := range b.journals {
			if j.Status != book.StatusPosted {
				continue
			}
			for _, l := range j.Lines {
				if l.Account == gain {
					gainBefore += l.Credit - l.Debit
				}
			}
		}
		for _, j := range r.Journals {
			var debits, credits int64
			for _, l := range j.Lines {
				debits += l.Debit
				credits += l.Credit
				switch {
				case l.Unit != "":
					h, p := holding{l.Account, l.Unit}, carried[holding{l.Account, l.Unit}]
					p.cost += l.Debit - l.Credit
					if l.Side == book.SideCredit {
						p.quantity -= l.Quantity
					} else {
						p.quantity += l.Quantity
					}
					carried[h] = p
				case l.Account == gain:
					gainAfter += l.Credit - l.Debit
				}
			}
			if debits != credits {
				t.Fatalf("%s: debits %d, credits %d after the comparison", j.FilePath, debits, credits)
			}
		}

		var corrections int64
		for _, h := range holdings {
			result, ok := r.Inventory[h.account][h.unit]
			if !ok {
				if carried[h] != (position{}) {
					t.Fatalf("%v: no replay, but the journals carry %+v", h, carried[h])
				}
				continue
			}
			var want position
			if p := result.State.Pool; p != nil {
				want = position{p.Quantity, p.Cost}
			}
			for _, l := range result.State.Lots {
				want.quantity += l.Quantity
				want.cost += l.Cost
			}
			if carried[h] != want {
				t.Fatalf("%v: the journals carry %+v, the replay holds %+v", h, carried[h], want)
			}
			if len(result.Disposals) != b.sales[h] {
				t.Fatalf("%v: %d disposals for %d posted sale lines", h, len(result.Disposals), b.sales[h])
			}
			for _, d := range result.Disposals {
				corrections += d.Gain
			}
		}
		if gainAfter-gainBefore != corrections {
			t.Fatalf("the gain account moved by %d, the replay corrects recorded costs by %d", gainAfter-gainBefore, corrections)
		}

		reversed := in
		reversed.Journals = make([]*book.Document, len(in.Journals))
		for i, d := range in.Journals {
			reversed.Journals[len(in.Journals)-1-i] = d
		}
		again, err := ledger.Build(reversed, ledger.Selection{Mode: accounting.Comparison})
		if err != nil || !reflect.DeepEqual(again.Inventory, r.Inventory) {
			t.Fatalf("the order files arrive in changed the replay (%v)", err)
		}
	})
}
