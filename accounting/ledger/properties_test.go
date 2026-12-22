package ledger_test

// A property-based test for I9 (TESTING.md) where a book meets the inventory
// engine. Plain `go test` checks it on testgen.Seeds; `go test
// -fuzz=FuzzInventoryComparisonConserves ./accounting/ledger` searches
// further.

import (
	"reflect"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/ledger"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
	"github.com/irisbooks/iris/internal/testgen"
)

func inputs(t *testing.T, b testgen.TradingBook) ledger.Inputs {
	t.Helper()
	d, err := booktext.ParseDocument(book.FileBook, []byte(b.Config()))
	if err != nil {
		t.Fatal(err)
	}
	in := ledger.Inputs{Config: d}
	for _, j := range b.Journals {
		written, err := book.SerializeJournal(j, 0, testgen.TradingUnits)
		if err != nil {
			t.Fatal(err)
		}
		d, err := booktext.ParseDocument(j.FilePath, written)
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
		b := testgen.NewTradingBook(data)
		in := inputs(t, b)
		before := make([]*yaml.Node, len(in.Journals))
		for i, d := range in.Journals {
			before[i] = d.Root()
		}
		r, err := ledger.Build(in, ledger.Selection{Mode: accounting.Comparison})
		if err != nil {
			t.Fatalf("a %s trading book was refused: %v", b.Method, err)
		}
		for i, d := range in.Journals {
			if !reflect.DeepEqual(before[i], d.Root()) {
				t.Fatalf("%s: the comparison changed its source", d.Path)
			}
		}

		type position struct{ quantity, cost int64 }
		carried := map[testgen.Holding]position{}
		var gainBefore, gainAfter int64
		for _, j := range b.Journals {
			if j.Status != book.StatusPosted {
				continue
			}
			for _, l := range j.Lines {
				if l.Account == testgen.TradingGain {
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
					h, p := testgen.Holding{Account: l.Account, Unit: l.Unit}, carried[testgen.Holding{Account: l.Account, Unit: l.Unit}]
					p.cost += l.Debit - l.Credit
					if l.Side == book.SideCredit {
						p.quantity -= l.Quantity
					} else {
						p.quantity += l.Quantity
					}
					carried[h] = p
				case l.Account == testgen.TradingGain:
					gainAfter += l.Credit - l.Debit
				}
			}
			if debits != credits {
				t.Fatalf("%s: debits %d, credits %d after the comparison", j.FilePath, debits, credits)
			}
		}

		var corrections int64
		for _, h := range testgen.Holdings {
			result, ok := r.Inventory[h.Account][h.Unit]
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
			if len(result.Disposals) != b.Sales[h] {
				t.Fatalf("%v: %d disposals for %d posted sale lines", h, len(result.Disposals), b.Sales[h])
			}
			for _, d := range result.Disposals {
				corrections += d.Gain
			}
		}
		if gainAfter-gainBefore != corrections {
			t.Fatalf("the gain account moved by %d, the replay corrects recorded costs by %d", gainAfter-gainBefore, corrections)
		}

		reversed := in
		reversed.Journals = make([]*booktext.Document, len(in.Journals))
		for i, d := range in.Journals {
			reversed.Journals[len(in.Journals)-1-i] = d
		}
		again, err := ledger.Build(reversed, ledger.Selection{Mode: accounting.Comparison})
		if err != nil || !reflect.DeepEqual(again.Inventory, r.Inventory) {
			t.Fatalf("the order files arrive in changed the replay (%v)", err)
		}
	})
}
