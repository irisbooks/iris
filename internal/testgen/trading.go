package testgen

import (
	"fmt"
	"regexp"
	"time"

	"github.com/irisbooks/iris/accounting/inventory"
	"github.com/irisbooks/iris/book"
)

// Holding is a position a trading book trades: an account and a unit.
type Holding struct{ Account, Unit string }

// Holdings are the positions a trading book trades: two units in one
// account, and one of them in a second account, so neither the account nor
// the unit alone identifies a position.
var Holdings = []Holding{{"Assets:Investments", "FUND"}, {"Assets:Investments", "COIN"}, {"Assets:Crypto", "COIN"}}

// The trading book's money accounts.
const (
	TradingBank = "Assets:Bank"
	TradingGain = "Income:Gain"
)

// TradingUnits are the units a trading book declares.
var TradingUnits = book.Units{Units: []book.UnitDef{{Symbol: "FUND", Scale: 0}, {Symbol: "COIN", Scale: 8}}}

// TradingChart is the chart a trading book posts to.
var TradingChart = book.ChartOfAccounts{SchemaVersion: 1, Accounts: []book.Account{
	{Path: "Assets:Investments", Type: book.AccountAsset},
	{Path: "Assets:Crypto", Type: book.AccountAsset},
	{Path: TradingBank, Type: book.AccountAsset},
	{Path: TradingGain, Type: book.AccountIncome},
}}

type tradingLot struct {
	id       string
	quantity int64
}

// TradingBook is a year of buying and selling in config/book.yaml's
// inventory method, each sale recorded at a cost a replay will correct,
// plus drafts that sell more than is held, which no calculation may count.
//
// Trades often share a day. A day's movements are calculated in file-name
// order, so the journals of a shared day are numbered after the date in the
// order they were generated, which keeps every holding at or above zero; the
// payee part of every name is random letters, so only those numbers order a
// day.
type TradingBook struct {
	Method   inventory.Method
	Journals []book.Journal
	Sales    map[Holding]int // posted sale lines
}

// NewTradingBook builds a trading book from data.
func NewTradingBook(data []byte) TradingBook {
	s := NewSource(data)
	b := TradingBook{Method: Pick(s, []inventory.Method{inventory.FIFO, inventory.Specific, inventory.MovingAverage}), Sales: map[Holding]int{}}
	held := map[Holding][]tradingLot{}
	total := func(h Holding) int64 {
		var q int64
		for _, l := range held[h] {
			q += l.quantity
		}
		return q
	}
	day := From.AddDate(0, 0, s.Intn(25))
	for i := range 1 + s.Intn(30) {
		// A third of the trades share the previous one's day.
		if i > 0 && !s.Chance(3) {
			day = day.AddDate(0, 0, 1+s.Intn(24))
		}
		if day.After(To) {
			break
		}
		j := book.Journal{
			SchemaVersion: 1,
			Date:          book.Date{Time: day},
			Status:        book.StatusPosted,
		}
		var sellable []Holding
		for _, h := range Holdings {
			if total(h) > 0 {
				sellable = append(sellable, h)
			}
		}
		switch {
		case s.Chance(8):
			// An unfinished sale of more than the book holds.
			h := Pick(s, Holdings)
			j.Status = book.StatusDraft
			j.Lines = []book.JournalLine{
				{Account: h.Account, Unit: h.Unit, Side: book.SideCredit, Quantity: total(h) + 1 + s.Int64n(10), Credit: 1 + Money(s)},
				{Account: TradingBank, Side: book.SideDebit},
			}
			j.Lines[1].Debit = j.Lines[0].Credit
		case len(sellable) == 0 || s.Chance(2):
			var paid int64
			for range 1 + s.Intn(2) {
				h := Pick(s, Holdings)
				q := 1 + s.Int64n(1000)
				// A cost of at least one minor unit per unit of quantity
				// keeps every allocation above zero, which the ledger's
				// comparison needs (it refuses a zero-cost disposal posting).
				l := book.JournalLine{Account: h.Account, Unit: h.Unit, Side: book.SideDebit, Quantity: q, Debit: q + Money(s)}
				if b.Method == inventory.Specific || s.Chance(3) {
					l.Lot = fmt.Sprintf("lot-%03d-%d", i, len(j.Lines))
				}
				held[h] = append(held[h], tradingLot{l.Lot, q})
				paid += l.Debit
				j.Lines = append(j.Lines, l)
			}
			j.Lines = append(j.Lines, book.JournalLine{Account: TradingBank, Side: book.SideCredit, Credit: paid})
		default:
			var proceeds, recorded int64
			for range 1 + s.Intn(2) {
				var candidates []Holding
				for _, h := range Holdings {
					if total(h) > 0 {
						candidates = append(candidates, h)
					}
				}
				if len(candidates) == 0 {
					break
				}
				h := Pick(s, candidates)
				l := book.JournalLine{Account: h.Account, Unit: h.Unit, Side: book.SideCredit, Credit: 1 + Money(s)}
				if b.Method == inventory.Specific {
					var open []int
					for k, x := range held[h] {
						if x.quantity > 0 {
							open = append(open, k)
						}
					}
					k := Pick(s, open)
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
				b.Sales[h]++
				recorded += l.Credit
				proceeds += 1 + Money(s)
				j.Lines = append(j.Lines, l)
			}
			j.Lines = append(j.Lines, book.JournalLine{Account: TradingBank, Side: book.SideDebit, Debit: proceeds})
			// The recorded gain, sometimes broken into two lines, which a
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
					j.Lines = append(j.Lines, book.JournalLine{Account: TradingGain, Side: book.SideCredit, Credit: part})
				case part < 0:
					j.Lines = append(j.Lines, book.JournalLine{Account: TradingGain, Side: book.SideDebit, Debit: -part})
				}
			}
		}
		b.Journals = append(b.Journals, j)
	}
	// Journals that share a day are consecutive.
	for i := 0; i < len(b.Journals); {
		n := i + 1
		for n < len(b.Journals) && b.Journals[n].Date.Equal(b.Journals[i].Date.Time) {
			n++
		}
		for k := i; k < n; k++ {
			place := 0
			if n-i > 1 || s.Chance(2) {
				place = k - i + 1
			}
			b.Journals[k].FilePath = TradingPath(s, b.Journals[k].Date.Time, place, k)
		}
		i = n
	}
	return b
}

// TradingPath names journal i, dated day, in its month's folder: the date,
// then place (the journal's place in its day, from 1) unless it is 0, then
// random letters for the payee, then i, which keeps the name unique.
func TradingPath(s *Source, day time.Time, place, i int) string {
	number := ""
	if place > 0 {
		number = fmt.Sprintf("%02d-", place)
	}
	return fmt.Sprintf("journals/%d-%02d/%s-%s%s-%03d.md", day.Year(), day.Month(), day.Format("2006-01-02"), number, payee(s), i)
}

// tradingName splits a TradingPath around its payee.
var tradingName = regexp.MustCompile(`^(.*/[0-9]{4}-[0-9]{2}-[0-9]{2}-(?:[0-9]{2}-)?)[a-z]+(-[0-9]{3}\.md)$`)

// RenameTrading gives a TradingPath another payee: its date and its place in
// the day stay, so the day's order does too.
func RenameTrading(s *Source, path string) string {
	m := tradingName.FindStringSubmatch(path)
	if m == nil {
		panic("not a trading path: " + path)
	}
	return m[1] + payee(s) + m[2]
}

func payee(s *Source) string {
	name := make([]byte, 1+s.Intn(3))
	for k := range name {
		name[k] = byte('a' + s.Intn(26))
	}
	return string(name)
}

// Money is an amount in minor units, mostly small, sometimes large.
func Money(s *Source) int64 {
	switch s.Intn(10) {
	case 9:
		return s.Int64n(1_000_000_000)
	case 5, 6, 7, 8:
		return s.Int64n(100_000)
	default:
		return s.Int64n(100)
	}
}

// Config is the trading book's config/book.yaml: its units, and the
// inventory method for both holding accounts.
func (b TradingBook) Config() string {
	return fmt.Sprintf(`schema_version: 1
book_id: trading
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
`, FiscalYear, b.Method, TradingGain)
}
