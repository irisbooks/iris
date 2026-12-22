// Package accounting provides the double-entry engine and chart-of-accounts
// resolution used by both the CLI (file mode) and the server (Lambda).
//
// All monetary arithmetic uses integer minor units — no floating point.
// The integer representation is the currency's smallest unit: yen (1 JPY
// = 1 unit), cents (1 USD = 100 units), mils (1 BHD = 1000 units). The
// `scale` field on book.Config encodes the exponent (JPY=0, USD=2,
// BHD=3); display.FormatAmount renders int64 minor units
// back to a currency-appropriate human string.
package accounting

import (
	"sort"
	"time"

	"github.com/irisbooks/iris/book"
)

// requireEnd stops a statement asked for without its last day. "Today" is the
// caller's to decide, once, in the book's time zone (book.Today,
// book.DefaultReportWindow): a builder that filled it in would answer in
// another zone or another moment than the rest of the report, and one that
// took zero for "no end" would count entries dated ahead. So a zero date here
// is a mistake in the program, not in the book.
//
// A zero from is different: it means from the first entry, in every builder.
func requireEnd(statement string, end time.Time) {
	if end.IsZero() {
		panic("accounting: " + statement + " needs the last day it covers")
	}
}

// ReportMode controls inclusion after a coherent ledger has been selected.
// Comparisons may include validated virtual drafts without changing their status.
type ReportMode string

const (
	Approved   ReportMode = "approved"
	Comparison ReportMode = "comparison"
)

// Balance is the signed balance of a single account.
//
// Debits and Credits are raw totals. A classified Type makes Net use the
// account's native direction; without Type, Net is Debits - Credits. Zero
// is always serialized as a number rather than confused with a missing value.
type Balance struct {
	Account string `json:"account"`
	// Code is the chart's optional account code, filled by the statement
	// builders (OrderBalances); empty when the chart gives none.
	Code string `json:"code,omitempty"`
	// Contra is the path this contra account is deducted from (the
	// chart's contra), so a statement shows it as a deduction there.
	Contra string `json:"contra,omitempty"`
	// Section is where the statements place the account (Sections: its
	// own, its contra target's or its nearest listed parent's); empty when
	// the chart gives none.
	Section book.Section     `json:"section,omitempty"`
	Debits  int64            `json:"debits" amount:"currency"`
	Credits int64            `json:"credits" amount:"currency"`
	Type    book.AccountType `json:"type,omitempty"`
	Net     int64            `json:"net" amount:"currency"`
	// Prior is last year's figure for the same months (P/L) or month-end
	// (B/S), native-signed like Net, when the statement compares with
	// last year (ComparePL, CompareBS).
	Prior *int64 `json:"prior,omitempty" amount:"currency"`
}

// Signed returns the debits-minus-credits balance.
func (b Balance) Signed() int64 { return b.Debits - b.Credits }

// TrialBalance returns a sorted slice of Balance entries over every
// posted journal dated on or before asOf. A book covers one fiscal year
// and its opening balances are its first entry, so the sum is opening
// plus the year's movements — the balances as of asOf.
func TrialBalance(journals []book.Journal, asOf time.Time, mode ...ReportMode) []Balance {
	requireEnd("a trial balance", asOf)
	agg := aggregate(journals, time.Time{}, asOf, mode...)
	out := make([]Balance, 0, len(agg))
	for _, b := range agg {
		out = append(out, *b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Account < out[j].Account })
	return out
}

// AccountBalance returns the single-account balance over the date range
// [from, to] (inclusive). A zero from means from the first entry, so
// (zero, to) is the as-of balance.
func AccountBalance(journals []book.Journal, accountPath string, from, to time.Time, mode ...ReportMode) Balance {
	requireEnd("an account balance", to)
	b := Balance{Account: accountPath}
	for _, j := range journals {
		if !includeInReports(j.Status, mode...) {
			continue
		}
		if !from.IsZero() && j.Date.Before(from) {
			continue
		}
		if j.Date.After(to) {
			continue
		}
		for _, line := range j.Lines {
			if line.Account != accountPath {
				continue
			}
			b.Debits += line.Debit
			b.Credits += line.Credit
		}
	}
	b.Net = b.Signed()
	return b
}

// includeInReports reports whether a journal with the given status should
// contribute to trial balance and report computations. Draft entries
// are excluded (still in progress).
func includeInReports(s book.JournalStatus, mode ...ReportMode) bool {
	if len(mode) > 0 && mode[0] == Comparison {
		return s == book.StatusPosted || s == book.StatusDraft
	}
	return s == book.StatusPosted
}
