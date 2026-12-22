package accounting_test

// I4 where a book meets the inventory calculations: FuzzReadOrder runs
// inventoryReadOrder on a trading book (internal/testgen), whose trades
// often share a day. Shuffling the journals changes nothing. A day's
// movements are calculated in file-name order, so a rename that keeps each
// day's order (the trading book's days are ordered by a number after the
// date, and the rename changes only the payee) changes no figure. IDs and
// sources made from paths change with the names, so the renamed results are
// compared as figures (end-of-day states, per-day totals, multisets) and
// not by file.

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/autocomplete"
	"github.com/irisbooks/iris/accounting/holdings"
	"github.com/irisbooks/iris/accounting/inventory"
	"github.com/irisbooks/iris/accounting/ledger"
	"github.com/irisbooks/iris/analytics"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
	"github.com/irisbooks/iris/internal/testgen"
)

func inventoryReadOrder(t *testing.T, data []byte) {
	t.Helper()
	b := testgen.NewTradingBook(data)
	cfg, err := book.ParseConfigBytes([]byte(b.Config()))
	if err != nil {
		t.Fatal(err)
	}
	// A separate stream of choices, so the book is the one the ledger's
	// property test builds from the same data.
	src := testgen.NewSource(append([]byte("read order"), data...))
	shuffled := slices.Clone(b.Journals)
	src.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
	renamed := slices.Clone(b.Journals)
	for i := range renamed {
		renamed[i].FilePath = testgen.RenameTrading(src, renamed[i].FilePath)
	}
	policy := holdings.Policy{ID: "p.trading", Source: "p@2026.12.1", Method: testgen.Pick(src, []string{"moving-average", "unit-average"}), RoundUp: src.Chance(2), PoolAccounts: src.Chance(2), Accounts: []string{"Assets:Investments", "Assets:Crypto"}, Commodities: []string{"COIN", "FUND"}}
	sale := -1
	if sales := saleJournals(b.Journals); len(sales) > 0 {
		sale = testgen.Pick(src, sales)
	}

	type results struct {
		Ledger       map[string]map[string]inventory.Result
		Holdings     holdings.Statement
		Analytics    analytics.Dataset
		Autocomplete autocomplete.Result
		CompleteErr  string
		Policy       autocomplete.Result
		PolicyErr    string
	}
	// run calculates journals, in which the sale to complete is named path.
	run := func(journals []book.Journal, path string) results {
		t.Helper()
		var r results
		l, err := ledger.Build(ledgerInputs(t, b.Config(), journals), ledger.Selection{Mode: accounting.Comparison})
		if err != nil {
			t.Fatalf("ledger: a %s trading book was refused: %v", b.Method, err)
		}
		r.Ledger = l.Inventory
		if r.Holdings, err = holdings.Calculate(cfg, policySales(journals), policy, testgen.From, testgen.To); err != nil {
			t.Fatalf("holdings: a trading book was refused under %+v: %v", policy, err)
		}
		in := analytics.Input{Books: []analytics.Book{{Config: cfg, Chart: testgen.TradingChart, Journals: journals}}, Currency: "JPY", GeneratedAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
		if r.Analytics, err = analytics.Compile(in); err != nil {
			t.Fatalf("analytics: a %s trading book was refused: %v", b.Method, err)
		}
		if sale >= 0 {
			x, others := draftSale(journals, path)
			r.Autocomplete, err = autocomplete.Call("inventory", autocomplete.Input{Config: cfg, Chart: testgen.TradingChart, Journal: x, Journals: others}, map[string]any{
				"method": string(b.Method), "gain_account": testgen.TradingGain, "accounts": map[string]any{"exact": []any{"Assets:Investments", "Assets:Crypto"}},
			})
			if err != nil {
				r.CompleteErr = err.Error()
			}
			x, others = draftSale(policySales(journals), path)
			r.Policy, err = autocomplete.Call("inventory-policy", autocomplete.Input{Config: cfg, Chart: testgen.TradingChart, Journal: x, Journals: others, InventoryPolicy: &policy}, map[string]any{
				"policy": policy.ID, "gain_account": testgen.TradingGain,
			})
			if err != nil {
				r.PolicyErr = err.Error()
			}
		}
		return r
	}

	path := func(journals []book.Journal) string {
		if sale < 0 {
			return ""
		}
		return journals[sale].FilePath
	}
	want := run(b.Journals, path(b.Journals))
	if got := run(shuffled, path(b.Journals)); !reflect.DeepEqual(want, got) {
		t.Fatalf("I4 shuffled: the inventory results differ\n%s", firstDifference(want, got))
	}

	got := run(renamed, path(renamed))
	for _, c := range []struct {
		what      string
		want, got any
	}{
		{"ledger", ledgerFigures(want.Ledger, b.Journals), ledgerFigures(got.Ledger, renamed)},
		{"holdings", holdingsFigures(want.Holdings), holdingsFigures(got.Holdings)},
		{"analytics", analyticsFigures(want.Analytics), analyticsFigures(got.Analytics)},
	} {
		if !reflect.DeepEqual(c.want, c.got) {
			t.Fatalf("I4 renamed: the %s figures differ\n%s", c.what, firstDifference(c.want, c.got))
		}
	}
	if sale >= 0 {
		if (want.CompleteErr == "") != (got.CompleteErr == "") {
			t.Fatalf("I4 renamed: completing %s: %q became %q", b.Journals[sale].FilePath, want.CompleteErr, got.CompleteErr)
		}
		if !reflect.DeepEqual(amounts(want.Autocomplete.Journal), amounts(got.Autocomplete.Journal)) {
			t.Fatalf("I4 renamed: completing %s gave %v, then %v", b.Journals[sale].FilePath, amounts(want.Autocomplete.Journal), amounts(got.Autocomplete.Journal))
		}
		if (want.PolicyErr == "") != (got.PolicyErr == "") {
			t.Fatalf("I4 renamed: completing %s by policy: %q became %q", b.Journals[sale].FilePath, want.PolicyErr, got.PolicyErr)
		}
		if !reflect.DeepEqual(amounts(want.Policy.Journal), amounts(got.Policy.Journal)) {
			t.Fatalf("I4 renamed: completing %s by policy gave %v, then %v", b.Journals[sale].FilePath, amounts(want.Policy.Journal), amounts(got.Policy.Journal))
		}
	}
}

func ledgerInputs(t *testing.T, config string, journals []book.Journal) ledger.Inputs {
	t.Helper()
	d, err := booktext.ParseDocument(book.FileBook, []byte(config))
	if err != nil {
		t.Fatal(err)
	}
	in := ledger.Inputs{Config: d}
	for _, j := range journals {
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

// policySales fits the trading book to a policy, which relieves the
// recorded carrying amount and refuses a sale recorded above what is
// carried, or a holding sold out with carrying left. Each purchase line buys
// one unit more at one more, so no holding sells out and every position
// carries at least 1 a unit; each sale is recorded at 1 a line. The gain
// account takes up the difference.
func policySales(journals []book.Journal) []book.Journal {
	out := slices.Clone(journals)
	for i, j := range out {
		if j.Status != book.StatusPosted {
			continue
		}
		var lines []book.JournalLine
		var net int64
		for _, l := range j.Lines {
			switch {
			case l.Account == testgen.TradingGain:
				continue
			case l.Unit != "" && l.Side == book.SideDebit:
				l.Quantity++
				l.Debit++
			case l.Unit != "" && l.Side == book.SideCredit:
				l.Credit = 1
			}
			net += l.Debit - l.Credit
			lines = append(lines, l)
		}
		switch {
		case net > 0:
			lines = append(lines, book.JournalLine{Account: testgen.TradingGain, Side: book.SideCredit, Credit: net})
		case net < 0:
			lines = append(lines, book.JournalLine{Account: testgen.TradingGain, Side: book.SideDebit, Debit: -net})
		}
		out[i].Lines = lines
	}
	return out
}

// saleJournals are the indexes of the posted journals that sell.
func saleJournals(journals []book.Journal) []int {
	var out []int
	for i, j := range journals {
		if j.Status == book.StatusPosted && slices.ContainsFunc(j.Lines, func(l book.JournalLine) bool { return l.Unit != "" && l.Side == book.SideCredit }) {
			out = append(out, i)
		}
	}
	return out
}

// draftSale turns the sale at path into a draft for the inventory completion
// to cost: its costs left blank and its gain lines dropped. The others are
// the rest of the book.
func draftSale(journals []book.Journal, path string) (book.Journal, []book.Journal) {
	var x book.Journal
	var others []book.Journal
	for _, j := range journals {
		if j.FilePath != path {
			others = append(others, j)
			continue
		}
		x = j
		x.Status = book.StatusDraft
		x.Lines = nil
		for _, l := range j.Lines {
			switch {
			case l.Account == testgen.TradingGain:
				continue
			case l.Unit != "" && l.Side == book.SideCredit:
				l.Credit = 0
			}
			x.Lines = append(x.Lines, l)
		}
	}
	return x, others
}

// amounts are a journal's lines as account, debit and credit.
func amounts(j book.Journal) []string {
	out := make([]string, len(j.Lines))
	for i, l := range j.Lines {
		out[i] = fmt.Sprintf("%s %d/%d", l.Account, l.Debit, l.Credit)
	}
	return out
}

// nameless clears an ID made from a file path, which a rename changes;
// an ID the journal states stays.
func nameless(id string) string {
	if strings.Contains(id, ".md") {
		return ""
	}
	return id
}

// ledgerFigures are each position's state, the multiset of its disposals
// by date, and the gain the comparison adds each day.
func ledgerFigures(results map[string]map[string]inventory.Result, journals []book.Journal) any {
	dates := map[string]string{}
	for _, j := range journals {
		dates[j.FilePath] = j.Date.Format("2006-01-02")
	}
	type lot struct {
		ID             string
		AcquiredAt     time.Time
		Quantity, Cost int64
	}
	type disposal struct {
		Date           string
		Quantity, Cost int64
	}
	type position struct {
		Pool      *inventory.Pool
		Lots      []lot
		Disposals []disposal
		Gains     map[string]int64
	}
	out := map[string]position{}
	for account, units := range results {
		for unit, r := range units {
			p := position{Pool: r.State.Pool, Gains: map[string]int64{}}
			for _, l := range r.State.Lots {
				p.Lots = append(p.Lots, lot{nameless(l.ID), l.AcquiredAt, l.Quantity, l.Cost})
			}
			for _, d := range r.Disposals {
				date := dates[d.Source[:strings.Index(d.Source, "#")]]
				p.Disposals = append(p.Disposals, disposal{date, d.Quantity, d.Cost})
				p.Gains[date] += d.Gain
			}
			slices.SortFunc(p.Lots, func(a, b lot) int {
				return cmp.Or(a.AcquiredAt.Compare(b.AcquiredAt), cmp.Compare(a.ID, b.ID), cmp.Compare(a.Quantity, b.Quantity), cmp.Compare(a.Cost, b.Cost))
			})
			slices.SortFunc(p.Disposals, func(a, b disposal) int {
				return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(a.Quantity, b.Quantity), cmp.Compare(a.Cost, b.Cost))
			})
			out[account+" "+unit] = p
		}
	}
	return out
}

// holdingsFigures are the positions and openings, and each day's disposal
// cost and recorded cost.
func holdingsFigures(s holdings.Statement) any {
	type day struct{ Cost, RecordedCost int64 }
	days := map[string]day{}
	for _, d := range s.Disposals {
		x := days[d.Date]
		x.Cost += d.Cost
		x.RecordedCost += d.RecordedCost
		days[d.Date] = x
	}
	return struct {
		Positions []holdings.Position
		Openings  []book.InventoryOpening
		Days      map[string]day
	}{s.Positions, s.Openings, days}
}

// analyticsFigures are the lines as a multiset, each day's last state of
// every position, and the openings carried, without IDs made from paths.
func analyticsFigures(d analytics.Dataset) any {
	lines := make([]analytics.Line, len(d.Lines))
	for i, l := range d.Lines {
		l.Source = ""
		lines[i] = l
	}
	slices.SortFunc(lines, func(a, b analytics.Line) int {
		return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(a.Account, b.Account), cmp.Compare(a.Unit, b.Unit),
			cmp.Compare(a.Debit, b.Debit), cmp.Compare(a.Credit, b.Credit), cmp.Compare(a.Quantity, b.Quantity), cmp.Compare(a.LineIndex, b.LineIndex))
	})
	days := map[string]analytics.State{}
	for _, s := range d.States {
		s.Source, s.Sequence = "", 0
		days[strings.Join([]string{s.Account, s.Unit, s.Date, s.Kind}, " ")] = s
	}
	openings := map[string][]book.InventoryOpening{}
	for id, rows := range d.Openings {
		for _, o := range rows {
			o.Lots = slices.Clone(o.Lots)
			for i := range o.Lots {
				o.Lots[i].ID = nameless(o.Lots[i].ID)
			}
			slices.SortFunc(o.Lots, func(a, b book.InventoryOpeningLot) int {
				return cmp.Or(a.Date.Compare(b.Date.Time), cmp.Compare(a.ID, b.ID), cmp.Compare(a.Quantity, b.Quantity), cmp.Compare(a.CostMinor, b.CostMinor))
			})
			openings[id] = append(openings[id], o)
		}
	}
	return struct {
		Lines    []analytics.Line
		Days     map[string]analytics.State
		Openings map[string][]book.InventoryOpening
	}{lines, days, openings}
}
