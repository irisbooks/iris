package accounting

import (
	"sort"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/clock"
)

// EffectiveAsOf resolves a stock-report cutoff: zero means "now"
// (clock.Now, honoring the IRIS_NOW test override), never "no cutoff",
// so a balance stated without a date never includes entries dated after
// today. Every stock-report entry point resolves its cutoff through
// this, so no caller can make a stock figure unbounded by passing
// time.Time{}. Flow statements (ProfitAndLoss, SumBy) keep
// zero-unbounded range semantics — their caller names the period.
func EffectiveAsOf(asOf time.Time) time.Time {
	if asOf.IsZero() {
		return clock.Now()
	}
	return asOf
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
	// Section is where the statements place the account (SectionOf: its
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
// plus the year's movements — the balances as of asOf. Zero asOf
// resolves to now (EffectiveAsOf).
func TrialBalance(journals []book.Journal, asOf time.Time, mode ...ReportMode) []Balance {
	agg := aggregate(journals, time.Time{}, EffectiveAsOf(asOf), mode...)
	out := make([]Balance, 0, len(agg))
	for _, b := range agg {
		out = append(out, *b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Account < out[j].Account })
	return out
}

// AccountBalance returns the single-account balance over the date range
// [from, to] (inclusive). A zero `to` resolves to now (EffectiveAsOf); a
// zero `from` is unbounded, so (zero, to) is the as-of balance.
func AccountBalance(journals []book.Journal, accountPath string, from, to time.Time, mode ...ReportMode) Balance {
	to = EffectiveAsOf(to)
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

// IsBalanced reports whether trial balance sums to zero (debits == credits
// across all accounts) — a fundamental double-entry invariant.
func IsBalanced(journals []book.Journal, mode ...ReportMode) bool {
	var d, c int64
	for _, j := range journals {
		if !includeInReports(j.Status, mode...) {
			continue
		}
		for _, line := range j.Lines {
			d += line.Debit
			c += line.Credit
		}
	}
	return d == c
}
