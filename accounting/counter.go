package accounting

import (
	"sort"
	"strings"
	"time"

	"github.com/irisbooks/iris/book"
)

// This file holds the paper-ledger rules every ledger shares (CLI, local
// MCP, iris view, the server, the CSV): a row's 相手勘定, the 残高式
// balance (an amount with the side it stands on) and the 月計 / 累計
// lines. They are computed when a ledger is read; nothing is stored.

// CounterKind says what a ledger row's 相手勘定 is.
type CounterKind string

const (
	// CounterAccount: every line on the other side is one account.
	CounterAccount CounterKind = "account"
	// CounterVarious: two or more accounts on the other side (諸口).
	CounterVarious CounterKind = "various"
	// CounterOpening: the row is the book's opening-balances entry (前期繰越).
	CounterOpening CounterKind = "opening"
	// CounterNone: the entry has no line on the other side.
	CounterNone CounterKind = "none"
)

// Counter is a ledger row's 相手勘定 label: an account, 諸口 or 前期繰越.
type Counter struct {
	Kind    CounterKind `json:"kind"`
	Account string      `json:"account,omitempty"`
}

// EntryLine is another line of a ledger row's entry, as recorded.
type EntryLine struct {
	Account string `json:"account"`
	Amount  int64  `json:"amount" amount:"currency"`
	Memo    string `json:"memo,omitempty"`
}

// Counterpart is a ledger row's 相手勘定 with the lines behind it: the
// lines on the other side of the entry, and this side's other lines (why
// a 売上 row shows 1,000 when 現金 moved 1,100). Each list is given only
// when it says more than the label: Opposite unless the label names its one
// line (that line's amount is the row's plus SameSide's), SameSide when the
// row has company on its side.
type Counterpart struct {
	Counter  Counter     `json:"counter"`
	Opposite []EntryLine `json:"opposite,omitempty"`
	SameSide []EntryLine `json:"sameSide,omitempty"`
}

// lineIsDebit reports the side a line was recorded on. Validation refuses
// a line with two nonzero amounts, so the nonzero one decides.
func lineIsDebit(l book.JournalLine) bool { return l.Debit != 0 }

func lineAmount(l book.JournalLine) int64 {
	if l.Debit != 0 {
		return l.Debit
	}
	return l.Credit
}

// Counterparts returns line i's 相手勘定 and details. The label is the
// account on the opposite side of the entry, with lines of one account
// merged; 諸口 when there are two or more; 前期繰越 for the opening-balances
// entry (opening, identified by its tag, never its date). The details follow
// Counterpart's rule: nothing the label already says.
func Counterparts(lines []book.JournalLine, i int, opening bool) Counterpart {
	var cp Counterpart
	debit := lineIsDebit(lines[i])
	accounts := map[string]bool{}
	for k, l := range lines {
		if k == i {
			continue
		}
		el := EntryLine{Account: l.Account, Amount: lineAmount(l), Memo: l.Memo}
		if lineIsDebit(l) == debit {
			cp.SameSide = append(cp.SameSide, el)
			continue
		}
		cp.Opposite = append(cp.Opposite, el)
		accounts[l.Account] = true
	}
	switch {
	case opening:
		cp.Counter = Counter{Kind: CounterOpening}
	case len(accounts) == 0:
		cp.Counter = Counter{Kind: CounterNone}
	case len(accounts) == 1:
		cp.Counter = Counter{Kind: CounterAccount, Account: cp.Opposite[0].Account}
		if len(cp.Opposite) == 1 {
			cp.Opposite = nil
		}
	default:
		cp.Counter = Counter{Kind: CounterVarious}
	}
	return cp
}

// Sided presents a signed debit−credit balance the 残高式 way a paper
// ledger does: the amount, never negative, and the side it stands on (""
// at zero). A 現金 balance on the credit side is the classic error signal.
func Sided(net int64) (int64, book.Side) {
	switch {
	case net > 0:
		return net, book.SideDebit
	case net < 0:
		return -net, book.SideCredit
	}
	return 0, ""
}

// LedgerPosting is one line of a ledger's account together with its
// entry, the input every ledger builder shares.
type LedgerPosting struct {
	Date     time.Time
	FilePath string
	Payee    string
	Status   string
	Body     string             // the journal body; its summary is the row's 摘要 when the line has no memo
	Lines    []book.JournalLine // every line of the entry
	Index    int                // this account's line within Lines
	Opening  bool               // the entry carries book.TagOpeningBalance
}

// LedgerRow is one computed ledger row.
type LedgerRow struct {
	LedgerPosting
	Counterpart
	Debit, Credit int64
	Net           int64 // signed debit−credit running balance after this row
}

// LedgerMonth is one month's 月計 and 累計. The opening-balances entry is
// 前期繰越, not movement, so it counts in neither.
type LedgerMonth struct {
	Month            string    `json:"month"` // YYYY-MM
	Debit            int64     `json:"debit" amount:"currency"`
	Credit           int64     `json:"credit" amount:"currency"`
	CumulativeDebit  int64     `json:"cumulativeDebit" amount:"currency"` // from the start of the book's year, months before the ledger's included
	CumulativeCredit int64     `json:"cumulativeCredit" amount:"currency"`
	Balance          int64     `json:"balance" amount:"currency"` // at the month's last row, 残高式
	BalanceSide      book.Side `json:"balanceSide,omitempty"`
}

// Carried is what a ledger's postings before its first listed row carry
// in: the signed balance, and the debits and credits its 累計 starts from.
// The opening-balances entry is in the balance but not the 累計, which
// counts movement. A book holds one fiscal year, so the 累計 runs from the
// year's start whatever date the ledger lists from.
type Carried struct {
	Net           int64
	Debit, Credit int64
}

// SortPostings puts postings in ledger order: by date, then file, keeping
// each entry's line order.
func SortPostings(postings []LedgerPosting) {
	sort.SliceStable(postings, func(i, k int) bool {
		if !postings[i].Date.Equal(postings[k].Date) {
			return postings[i].Date.Before(postings[k].Date)
		}
		if postings[i].FilePath != postings[k].FilePath {
			return postings[i].FilePath < postings[k].FilePath
		}
		return postings[i].Index < postings[k].Index
	})
}

// LedgerRows computes rows for postings already in ledger order, starting
// from opening, the signed balance before the first posting.
func LedgerRows(opening int64, postings []LedgerPosting) []LedgerRow {
	rows := make([]LedgerRow, len(postings))
	net := opening
	for i, p := range postings {
		l := p.Lines[p.Index]
		net += l.Debit - l.Credit
		rows[i] = LedgerRow{LedgerPosting: p, Counterpart: Counterparts(p.Lines, p.Index, p.Opening), Debit: l.Debit, Credit: l.Credit, Net: net}
	}
	return rows
}

// LedgerMonths summarizes rows per month: 月計, 累計 (starting from what
// carried brings in) and the month-end balance. Months with only the
// opening-balances entry are left out.
func LedgerMonths(carried Carried, rows []LedgerRow) []LedgerMonth {
	months := []LedgerMonth{}
	cumDebit, cumCredit := carried.Debit, carried.Credit
	for _, r := range rows {
		if r.Opening {
			continue
		}
		key := r.Date.Format("2006-01")
		if len(months) == 0 || months[len(months)-1].Month != key {
			months = append(months, LedgerMonth{Month: key})
		}
		m := &months[len(months)-1]
		m.Debit += r.Debit
		m.Credit += r.Credit
		cumDebit += r.Debit
		cumCredit += r.Credit
		m.CumulativeDebit, m.CumulativeCredit = cumDebit, cumCredit
		m.Balance, m.BalanceSide = Sided(r.Net)
	}
	return months
}

// LedgerDescription is a row's 摘要: the line's memo, or else the
// entry's body summary.
func LedgerDescription(memo, body string) string {
	if memo != "" {
		return memo
	}
	return book.BodySummary(body)
}

// InLedger reports whether a line on lineAccount belongs to the ledger of
// account: the account itself or any account beneath it, so a parent's
// ledger (総勘定元帳) rolls up its sub-accounts (補助科目).
func InLedger(lineAccount, account string) bool {
	return lineAccount == account || strings.HasPrefix(lineAccount, account+":")
}

// SplitCarriedIn splits postings in ledger order at from: what those dated
// before it carry in, and the rest.
func SplitCarriedIn(postings []LedgerPosting, from time.Time) (Carried, []LedgerPosting) {
	var c Carried
	n := 0
	for n < len(postings) && postings[n].Date.Before(from) {
		p := postings[n]
		l := p.Lines[p.Index]
		c.Net += l.Debit - l.Credit
		if !p.Opening {
			c.Debit += l.Debit
			c.Credit += l.Credit
		}
		n++
	}
	return c, postings[n:]
}

// CarriedFromAmounts is Carried from debit and credit totals SQL grouped by
// whether they belong to the opening-balances entry.
func CarriedFromAmounts(amounts []CarriedAmounts) Carried {
	var c Carried
	for _, a := range amounts {
		c.Net += a.Debit - a.Credit
		if !a.OpeningEntry {
			c.Debit += a.Debit
			c.Credit += a.Credit
		}
	}
	return c
}

// CarriedAmounts is one group of the debits and credits dated before a
// ledger's from: the opening-balances entry's, or every other posting's.
type CarriedAmounts struct {
	OpeningEntry  bool
	Debit, Credit int64
}

// accountPostings collects the lines of account's ledger (InLedger) from
// journals included in the report mode and dated on or before to (zero to:
// no bound), in ledger order.
func accountPostings(journals []book.Journal, account string, to time.Time, mode ...ReportMode) []LedgerPosting {
	var out []LedgerPosting
	for i := range journals {
		j := &journals[i]
		if !includeInReports(j.Status, mode...) || (!to.IsZero() && j.Date.After(to)) {
			continue
		}
		for k := range j.Lines {
			if !InLedger(j.Lines[k].Account, account) {
				continue
			}
			out = append(out, LedgerPosting{
				Date: j.Date.Time, FilePath: j.FilePath, Payee: j.Payee, Status: string(j.Status), Body: j.Body,
				Lines: j.Lines, Index: k, Opening: j.HasTag(book.TagOpeningBalance),
			})
		}
	}
	SortPostings(out)
	return out
}
