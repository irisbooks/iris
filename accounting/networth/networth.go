// Package networth is the Net Worth management lens: it values a book's
// balance-sheet positions — unit-tracked holdings at the user's recorded
// prices, everything else at its recorded book value — to produce a figure
// in the reporting currency.
//
// This package is PURE — it never fetches a price or touches the network.
// Prices are resolved by the caller (from the prices the user recorded,
// `iris price add` and the cloud's price table) and passed in. That keeps the
// "prices never touch the tax path" wall intact and makes valuation
// trivially testable. It is also base-currency agnostic: the caller passes
// the reporting currency's scale; nothing here assumes JPY.
package networth

import (
	"maps"
	"math"
	"math/big"
	"slices"
	"strings"

	"sort"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/money"
)

// PriceScaleDigits is the fixed precision of a stored price: value_micro is
// the value of one whole unit × 10^PriceScaleDigits, in the reporting
// currency. It keeps sub-minor-unit FX precision in the BIGINT convention;
// values round to the currency's minor unit only at the end of Value.
const PriceScaleDigits = 6

// Basis says how a position was valued.
const (
	// BasisPrice — quantity × the unit's recorded price.
	BasisPrice = "price"
	// BasisBook — the lines' recorded money (book value): every
	// book-currency position, and a unit position with no recorded price.
	BasisBook = "book"
)

// Position is one balance-sheet position to value: the posted balance of
// Account in Unit. Unit "" is a book-currency position (cash, receivables,
// fixed assets, loans) and has no quantity. For a unit position, Quantity
// is at the unit's declared scale (UnitScale). Quantity and BookValue are
// both signed debit-positive, so a liability is negative; BookValue is the
// lines' recorded money in the book currency's minor units.
type Position struct {
	Account   string
	Unit      string
	Quantity  int64
	UnitScale int
	BookValue int64
}

// Price is the value of one whole unit in the reporting currency.
// ValueMicro is that value × 10^PriceScaleDigits.
type Price struct {
	Unit       string
	ValueMicro int64
	PriceDate  time.Time
	Source     string
}

// ValuedPosition is a Position with its valuation attached, in the
// reporting currency's minor units (e.g. yen for JPY, cents for USD).
//
// Value is signed (liabilities negative). Basis says how it was reached;
// BookValue is the recorded value converted to the reporting currency
// whatever the basis. Priced is true when the position counts toward
// Statement.Total. It is false only when its value can't be put in the
// reporting currency at all — a unit with no recorded price in a book whose
// currency has no recorded rate either — and then Value and BookValue are 0
// and the book currency is listed in Statement.Unpriced, or when the value is
// too large to add up, which Statement.Diagnostics says.
type ValuedPosition struct {
	// Book is the source book id. Empty in a single-book Statement (the
	// book is implied); set by Aggregate so a cross-book statement can tell
	// which book a position came from.
	Book    string `json:"book,omitempty"`
	Account string `json:"account"`
	// Unit is "" for a book-currency position (cash, receivables, fixed
	// assets, loans).
	Unit string `json:"unit"`
	// Currency is the source book's own currency, set on every position:
	// what a unit "" position is denominated in, and what BookValue was
	// recorded in before conversion to the reporting currency.
	Currency   string    `json:"currency"`
	Quantity   int64     `json:"quantity" amount:"unit"`
	UnitScale  int       `json:"unitScale" amountscale:"unit"`
	Priced     bool      `json:"priced"`
	Basis      string    `json:"basis"`
	ValueMicro int64     `json:"valueMicro,omitzero" amount:"micro,as=price"`
	PriceDate  time.Time `json:"priceDate,omitzero"`
	Source     string    `json:"source,omitempty"`
	BookValue  int64     `json:"bookValue" amount:"currency"`
	Value      int64     `json:"value" amount:"currency"`
	CostMethod string    `json:"costMethod,omitempty"`
}

// Excluded reasons: why a book Net Worth knows about isn't counted at a date.
const (
	// ExcludedYearEnded — the date is after the book's fiscal year (its next
	// year's book, if any, counts instead).
	ExcludedYearEnded = "year_ended"
	// ExcludedYearNotStarted — the date is before the book's fiscal year.
	ExcludedYearNotStarted = "year_not_started"
	// ExcludedUnreadable — the book's files could not be compiled, so it
	// counts at no date until they are fixed. Detail says what failed.
	ExcludedUnreadable = "unreadable"
	// ExcludedNotSynced — the book's settings aren't in the cloud, so there
	// is nothing to count until it is synced.
	ExcludedNotSynced = "not_synced"
	// ExcludedCatchingUp — the cloud hadn't finished reading the book's files
	// when the figures were worked out; the next run counts it.
	ExcludedCatchingUp = "catching_up"
)

// ExcludedBook is an included book that does not count at a statement's
// date: the date is outside its fiscal year, or the book could not be read.
// FYStart / FYEnd are the year's first and last days as YYYY-MM-DD.
type ExcludedBook struct {
	BookID     string `json:"bookId"`
	FiscalYear int    `json:"fiscalYear"`
	Reason     string `json:"reason"`
	FYStart    string `json:"fyStart"`
	FYEnd      string `json:"fyEnd"`
	Detail     string `json:"detail,omitempty"`
}

// Statement is the valued balance sheet as of a date, in Currency (at
// CurrencyScale minor-unit precision). Total sums the counted (Priced)
// positions. Unpriced names the units that had no recorded price — valued
// at book value instead — plus any book currency with no recorded rate,
// whose positions could not be counted; a caller surfaces it as "value
// approximate / incomplete" rather than silently under-count. Excluded
// lists the cross-book statement's books that don't count at AsOf.
type Statement struct {
	AsOf          time.Time        `json:"asOf"`
	Currency      string           `json:"currency"`
	CurrencyScale int              `json:"currencyScale" amountscale:"currency"`
	Positions     []ValuedPosition `json:"positions"`
	Total         int64            `json:"total" amount:"currency"`
	Unpriced      []string         `json:"unpriced,omitempty"`
	Excluded      []ExcludedBook   `json:"excluded"`
	// Diagnostics explain a total that is likely off: positions standing
	// on the unusual side (accounting.DiagUnusualSign), or left out because
	// their value is too large (accounting.DiagAmountOverflow).
	Diagnostics []accounting.Diagnostic `json:"diagnostics,omitempty"`
}

// Value values one book's positions in the reporting currency
// (currency, currencyScale). bookCurrency / bookScale are what the
// positions' BookValue is recorded in; a book in another currency converts
// through the recorded rate — prices[bookCurrency], the same store every
// unit is priced from (see ConvertCurrency).
//
//   - a unit position with a price: quantity × price (BasisPrice);
//   - a unit position without one: its book value (BasisBook), and the unit
//     is listed in Unpriced;
//   - a book-currency position (Unit ""): its book value (BasisBook).
//
// A book value that can't be converted (no rate) leaves the position
// uncounted and the book currency in Unpriced. Positions are returned
// sorted by unit then account for stable output.
func Value(positions []Position, prices map[string]Price, bookCurrency string, bookScale int, currency string, currencyScale int, asOf time.Time) Statement {
	st := Statement{
		AsOf:          asOf,
		Currency:      currency,
		CurrencyScale: currencyScale,
		Positions:     make([]ValuedPosition, 0, len(positions)),
		Excluded:      []ExcludedBook{},
	}
	var rates map[string]int64
	if p, ok := prices[bookCurrency]; ok && bookCurrency != currency {
		rates = map[string]int64{bookCurrency: p.ValueMicro}
	}
	unpriced := map[string]struct{}{}
	var sum total
	for _, p := range positions {
		vp := ValuedPosition{
			Account:   p.Account,
			Unit:      p.Unit,
			Currency:  bookCurrency,
			Quantity:  p.Quantity,
			UnitScale: p.UnitScale,
			Basis:     BasisBook,
		}
		bookValue, converted, tooLarge := convert(p.BookValue, bookCurrency, bookScale, currency, currencyScale, rates)
		if converted && tooLarge == nil {
			vp.BookValue = bookValue
		}
		pr, hasPrice := prices[p.Unit]
		switch {
		case p.Unit != "" && hasPrice:
			vp.Basis = BasisPrice
			vp.Priced = true
			vp.ValueMicro = pr.ValueMicro
			vp.PriceDate = pr.PriceDate
			vp.Source = pr.Source
			vp.Value, tooLarge = valueMinor(p.Quantity, p.UnitScale, pr.ValueMicro, currencyScale)
		case converted:
			if p.Unit != "" {
				unpriced[p.Unit] = struct{}{}
			}
			vp.Priced = true
			vp.Value = bookValue
		default:
			if p.Unit != "" {
				unpriced[p.Unit] = struct{}{}
			}
			unpriced[bookCurrency] = struct{}{}
		}
		if tooLarge != nil {
			sum.leaveOut(vp.Account)
			vp.Priced, vp.Value = false, 0
		} else if vp.Priced && !sum.add(vp.Account, vp.Value) {
			vp.Priced = false
		}
		st.Positions = append(st.Positions, vp)
	}
	st.Total, st.Diagnostics = sum.sum, sum.diagnostics()
	sort.Slice(st.Positions, func(i, j int) bool {
		if st.Positions[i].Unit != st.Positions[j].Unit {
			return st.Positions[i].Unit < st.Positions[j].Unit
		}
		return st.Positions[i].Account < st.Positions[j].Account
	})
	for u := range unpriced {
		st.Unpriced = append(st.Unpriced, u)
	}
	sort.Strings(st.Unpriced)
	return st
}

// valueMinor converts a holding to the reporting currency's minor units:
//
//	value = quantity / 10^unitScale  ×  valueMicro / 10^PriceScaleDigits
//	        × 10^currencyScale        (express in minor units)
//
// computed exactly (quantity and price are each up to ~1e18) and rounded
// half-away-from-zero; a value too large to hold is an error. Negative
// quantities (a reduced / short position) value to a negative figure.
func valueMinor(quantity int64, unitScale int, valueMicro int64, currencyScale int) (int64, error) {
	num := new(big.Int).Mul(big.NewInt(quantity), big.NewInt(valueMicro))
	num.Mul(num, money.Pow10(currencyScale))
	return money.Ratio(num, money.Pow10(unitScale+PriceScaleDigits), money.HalfAway)
}

// unitRateMicro is "rate of 1.0" in the value_micro convention (10^PriceScaleDigits) —
// the multiplier ConvertCurrency uses for a same-currency rescale.
var unitRateMicro = money.Pow10(PriceScaleDigits).Int64()

// ConvertCurrency restates `amount` from (fromCur, fromScale) into (toCur,
// toScale) minor units, rounding half away from zero as Value does:
//
//   - same currency, same scale → identity;
//   - same currency, different scale → rescale at a unit rate of 1;
//   - different currency → fromCur's per-unit rate in `rates`, the value of
//     one whole `from` unit in the target currency × 10^PriceScaleDigits (the
//     convention every recorded price carries).
//
// ok is false when no usable rate exists or the result is too large to hold,
// so the caller surfaces the amount as unconverted rather than
// under-counting it.
//
// This is the FX primitive behind the consolidated P&L path: a book's totals
// in its own currency are converted into the reporting currency before they
// sum.
func ConvertCurrency(amount int64, fromCur string, fromScale int, toCur string, toScale int, rates map[string]int64) (int64, bool) {
	converted, ok, err := convert(amount, fromCur, fromScale, toCur, toScale, rates)
	return converted, ok && err == nil
}

// convert is ConvertCurrency that tells a missing rate (ok is false) from a
// result too large to hold (err).
func convert(amount int64, fromCur string, fromScale int, toCur string, toScale int, rates map[string]int64) (converted int64, ok bool, err error) {
	rate := unitRateMicro
	if fromCur == toCur {
		if fromScale == toScale {
			return amount, true, nil
		}
	} else if rate, ok = rates[fromCur]; !ok || rate == 0 {
		return 0, false, nil
	}
	converted, err = valueMinor(amount, fromScale, rate, toScale)
	return converted, true, err
}

// total adds up a statement's counted values and names the accounts whose
// value it couldn't take. It keeps the size of what it holds within half an
// int64, so the difference between any two statements' figures fits too.
type total struct {
	sum, size int64
	left      map[string]struct{}
}

func (t *total) add(account string, value int64) bool {
	size := value
	if size < 0 {
		size = -size // the smallest int64 stays negative and is refused below
	}
	next, err := money.Add(t.size, size)
	if size < 0 || err != nil || next > math.MaxInt64/2 {
		t.leaveOut(account)
		return false
	}
	t.size, t.sum = next, t.sum+value
	return true
}

func (t *total) leaveOut(account string) {
	if t.left == nil {
		t.left = map[string]struct{}{}
	}
	t.left[account] = struct{}{}
}

func (t *total) diagnostics() []accounting.Diagnostic {
	if len(t.left) == 0 {
		return nil
	}
	accounts := slices.Sorted(maps.Keys(t.left))
	return []accounting.Diagnostic{{Code: accounting.DiagAmountOverflow, Accounts: accounts,
		Message: "The value of " + strings.Join(accounts, ", ") + " is too large for iris to add up exactly, so the total leaves it out. Check the quantity and the recorded price."}}
}

// BookStatement pairs a per-book Statement with its source book id, the
// input to Aggregate.
type BookStatement struct {
	BookID    string
	Statement Statement
}

// Aggregate combines per-book statements — each already valued in the SAME
// reporting currency — into one cross-book statement as of asOf. Totals sum;
// positions concatenate (each tagged with its source book); Unpriced unions
// (deduped). The caller guarantees every input shares currency +
// currencyScale: values are minor-unit integers in that one currency, so
// they add directly. Positions sort by (unit, book, account) so the same
// unit across books reads together; Unpriced sorts lexically. Excluded is
// left empty for the caller to fill — which books count at a date is the
// caller's policy, not valuation.
//
// This is where cross-book aggregation lives — the union the Net Worth top
// screen sums over the user's counted books. It stays pure: the service
// values each book (balances × recorded prices) then hands the statements
// here.
func Aggregate(currency string, currencyScale int, asOf time.Time, books []BookStatement) Statement {
	st := Statement{
		AsOf:          asOf,
		Currency:      currency,
		CurrencyScale: currencyScale,
		Positions:     []ValuedPosition{},
		Excluded:      []ExcludedBook{},
	}
	unpriced := map[string]struct{}{}
	var sum total
	for _, b := range books {
		for _, p := range b.Statement.Positions {
			p.Book = b.BookID
			if p.Priced && !sum.add(p.Account, p.Value) {
				p.Priced = false
			}
			st.Positions = append(st.Positions, p)
		}
		for _, d := range b.Statement.Diagnostics {
			if d.Code == accounting.DiagAmountOverflow {
				for _, account := range d.Accounts {
					sum.leaveOut(account)
				}
			}
		}
		for _, u := range b.Statement.Unpriced {
			unpriced[u] = struct{}{}
		}
	}
	st.Total, st.Diagnostics = sum.sum, sum.diagnostics()
	sort.Slice(st.Positions, func(i, j int) bool {
		a, b := st.Positions[i], st.Positions[j]
		if a.Unit != b.Unit {
			return a.Unit < b.Unit
		}
		if a.Book != b.Book {
			return a.Book < b.Book
		}
		return a.Account < b.Account
	})
	for u := range unpriced {
		st.Unpriced = append(st.Unpriced, u)
	}
	sort.Strings(st.Unpriced)
	return st
}
