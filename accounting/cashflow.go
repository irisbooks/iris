package accounting

import (
	"sort"
	"time"

	"github.com/irisbooks/iris/book"
)

// The cash flow statement, direct method: every movement of the accounts
// the chart marks cash (book.Account.Cash), and the accounts beneath them,
// is classified by the other side of its entry, the 相手勘定, through the
// layout's cash flow rules. A chart without sections (a household's) keeps
// the plain statement: receipts and payments by 相手勘定, in one list.

// CashFlowEntry is one journal as the statement reads it.
type CashFlowEntry struct {
	Date     time.Time
	FilePath string
	Lines    []book.JournalLine
	Opening  bool // the opening-balances entry (book.TagOpeningBalance): carried in, not a flow
}

// CashFlowRow is one 相手勘定's receipts and payments in a category.
type CashFlowRow struct {
	Account string `json:"account"`
	Code    string `json:"code,omitempty"`
	Inflow  int64  `json:"inflow" amount:"currency"`
	Outflow int64  `json:"outflow" amount:"currency"`
	Net     int64  `json:"net" amount:"currency"`
}

// CashFlowSection is a category's rows (chart order) and total.
type CashFlowSection struct {
	Rows  []CashFlowRow `json:"rows"`
	Total int64         `json:"total" amount:"currency"`
}

// CashFlowUnclassified is cash the statement can't place: an entry whose
// other side spans categories in a way no exact split resolves (listed
// whole, Account empty), or a line on an account without a section.
type CashFlowUnclassified struct {
	Date     string `json:"date"`
	FilePath string `json:"filePath"`
	Account  string `json:"account,omitempty"`
	Amount   int64  `json:"amount" amount:"currency"`
}

// CashFlowStatement is the cash flow statement for [From, To]: opening
// cash, the operating, investing and financing flows, what can't be
// classified, and closing cash. Balanced says opening + flows = closing,
// and is absent when the chart has no cash account.
type CashFlowStatement struct {
	From         string          `json:"from,omitempty"`
	To           string          `json:"to,omitempty"`
	CashAccounts []string        `json:"cashAccounts"` // the chart's accounts that are cash (isCash)
	OpeningCash  int64           `json:"openingCash" amount:"currency"`
	Operating    CashFlowSection `json:"operating"`
	Investing    CashFlowSection `json:"investing"`
	Financing    CashFlowSection `json:"financing"`
	// Flows replaces the categories for a chart without sections
	// (ChartHasSections): every account cash moved against, in one list,
	// and nothing unclassified, as the plain P/L and balance sheet keep
	// their accounts without lines. Operating, Investing and Financing are
	// then empty.
	Flows        *CashFlowSection       `json:"flows,omitempty"`
	Unclassified []CashFlowUnclassified `json:"unclassified"`
	// UnclassifiedTotal is the sum of Unclassified's amounts.
	UnclassifiedTotal int64 `json:"unclassifiedTotal" amount:"currency"`
	NetChange         int64 `json:"netChange" amount:"currency"`
	ClosingCash       int64 `json:"closingCash" amount:"currency"`
	// Balanced is nil when the chart has no cash account: with no cash to
	// follow there is nothing to check (NO_CASH_ACCOUNTS says so), and a
	// true would claim a check that never ran.
	Balanced *bool `json:"balanced,omitempty"`
	// Diagnostics explain an empty statement (no cash accounts), or say that
	// the amounts were too large to add up, and then Balanced is false.
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
}

// cashFlowIndex answers, for the chart, which accounts are cash and which
// category a movement against any other account belongs to.
type cashFlowIndex struct {
	listed    map[string]book.Account
	sections  sectionIndex
	types     map[string]book.AccountType
	rules     []book.CashFlowRule
	sectioned bool // ChartHasSections; without, every flow is cashFlowPlain
}

// cashFlowPlain is the one category of a chart without sections, listed
// as CashFlowStatement.Flows.
const cashFlowPlain book.CashFlow = "plain"

func newCashFlowIndex(chart []book.Account, layout book.StatementLayout) cashFlowIndex {
	listed := chartAccounts(chart)
	return cashFlowIndex{listed: listed, sections: sectionIndex(listed), types: ChartTypes(chart), rules: layout.CashFlow, sectioned: ChartHasSections(chart)}
}

// isCash: an asset account marked cash, or beneath (or contra to) one,
// by the same inheritance as sections (inherit), so a sub-account the
// chart lists only to describe it stays cash.
func (x cashFlowIndex) isCash(path string) bool {
	return inherit(x.listed, path, func(a book.Account) bool { return a.Cash }) &&
		Classify(path, x.types) == book.AccountAsset
}

// flow is the category of cash moved against account: its cash_flow,
// inherited like a section (inherit), else the first layout rule matching
// its section and type. Owner accounts move the owner's own money in and
// out, so they classify like equity. An account with no section and no
// cash_flow is unclassified (""): the statement never guesses (S2). Equity
// has no sections and goes by the rules. A chart without sections puts
// every account in cashFlowPlain.
func (x cashFlowIndex) flow(account string) book.CashFlow {
	if !x.sectioned {
		return cashFlowPlain
	}
	if f := inherit(x.listed, account, func(a book.Account) book.CashFlow { return a.CashFlow }); f != "" {
		return f
	}
	typ := Classify(account, x.types)
	if x.sections.owner(account) {
		typ = book.AccountEquity
	}
	section := x.sections.of(account)
	if section == "" && typ != book.AccountEquity {
		return ""
	}
	for _, r := range x.rules {
		if (r.Section == "" || r.Section == section) && (r.Type == "" || r.Type == typ) {
			return r.Flow
		}
	}
	return ""
}

// cashFlowAccumulator gathers rows per category and account.
type cashFlowAccumulator struct {
	rows map[book.CashFlow]map[string]*CashFlowRow
}

func (a *cashFlowAccumulator) add(flow book.CashFlow, account string, amount int64) {
	if a.rows[flow] == nil {
		a.rows[flow] = map[string]*CashFlowRow{}
	}
	r := a.rows[flow][account]
	if r == nil {
		r = &CashFlowRow{Account: account}
		a.rows[flow][account] = r
	}
	if amount >= 0 {
		r.Inflow += amount
	} else {
		r.Outflow -= amount
	}
	r.Net += amount
}

func (a *cashFlowAccumulator) section(flow book.CashFlow, chart []book.Account) CashFlowSection {
	s := CashFlowSection{Rows: []CashFlowRow{}}
	var accounts []string
	for account := range a.rows[flow] {
		accounts = append(accounts, account)
	}
	NewChartOrder(chart).Sort(accounts)
	listed := chartAccounts(chart)
	for _, account := range accounts {
		r := *a.rows[flow][account]
		r.Code = listed[account].Code
		s.Rows = append(s.Rows, r)
		s.Total += r.Net
	}
	return s
}

// CashFlowFromEntries builds the statement for [from, to] from the entries
// that move cash, dated on or before to, plus carried: the cash balance
// from entries left out because they predate from. Entries before from
// and opening-balances entries count toward opening cash.
//
// Each entry moving cash is placed by the lines on the other accounts. A
// line on another account moved its credit − debit through cash, so: when
// those lines all share one category, the whole movement is that
// category's; when the cash lines stand alone on one side of the entry,
// each opposite line is its own category's, exactly. Otherwise the entry
// is listed as unclassified, never apportioned. Moves between cash
// accounts are not flows. A chart without sections has one category, so
// every entry splits exactly into Flows.
func CashFlowFromEntries(entries []CashFlowEntry, carried int64, chart []book.Account, layout book.StatementLayout, from, to time.Time) CashFlowStatement {
	x := newCashFlowIndex(chart, layout)
	st := CashFlowStatement{CashAccounts: []string{}, Unclassified: []CashFlowUnclassified{}, OpeningCash: carried}
	if !from.IsZero() {
		st.From = from.Format("2006-01-02")
	}
	if !to.IsZero() {
		st.To = to.Format("2006-01-02")
	}
	for _, a := range chart {
		if x.isCash(a.Path) {
			st.CashAccounts = append(st.CashAccounts, a.Path)
		}
	}
	acc := cashFlowAccumulator{rows: map[book.CashFlow]map[string]*CashFlowRow{}}
	sort.SliceStable(entries, func(i, k int) bool {
		if !entries[i].Date.Equal(entries[k].Date) {
			return entries[i].Date.Before(entries[k].Date)
		}
		return entries[i].FilePath < entries[k].FilePath
	})
	closing := carried
	var size Totals
	tooLarge := size.count(carried)
	for _, e := range entries {
		if !to.IsZero() && e.Date.After(to) {
			continue
		}
		if tooLarge == nil {
			tooLarge = size.countLines(e.FilePath, e.Lines)
		}
		var net int64
		var others []book.JournalLine
		cashDebit, cashCredit, otherOnDebit, otherOnCredit := false, false, false, false
		for _, l := range e.Lines {
			if x.isCash(l.Account) {
				net += l.Debit - l.Credit
				cashDebit = cashDebit || l.Debit != 0
				cashCredit = cashCredit || l.Credit != 0
				continue
			}
			others = append(others, l)
			otherOnDebit = otherOnDebit || l.Debit != 0
			otherOnCredit = otherOnCredit || l.Credit != 0
		}
		closing += net
		if e.Opening || (!from.IsZero() && e.Date.Before(from)) {
			st.OpeningCash += net
			continue
		}
		if net == 0 || len(others) == 0 {
			continue // no cash moved, or only between cash accounts
		}
		flows := make([]book.CashFlow, len(others))
		same := true
		for i, l := range others {
			flows[i] = x.flow(l.Account)
			same = same && flows[i] == flows[0]
		}
		aloneOnItsSide := (cashDebit && !cashCredit && !otherOnDebit) || (cashCredit && !cashDebit && !otherOnCredit)
		date := e.Date.Format("2006-01-02")
		if !same && !aloneOnItsSide {
			st.Unclassified = append(st.Unclassified, CashFlowUnclassified{Date: date, FilePath: e.FilePath, Amount: net})
			continue
		}
		for i, l := range others {
			amount := l.Credit - l.Debit
			if flows[i] == "" {
				st.Unclassified = append(st.Unclassified, CashFlowUnclassified{Date: date, FilePath: e.FilePath, Account: l.Account, Amount: amount})
				continue
			}
			acc.add(flows[i], l.Account, amount)
		}
	}
	st.Operating = acc.section(book.CashFlowOperating, chart)
	st.Investing = acc.section(book.CashFlowInvesting, chart)
	st.Financing = acc.section(book.CashFlowFinancing, chart)
	for _, u := range st.Unclassified {
		st.UnclassifiedTotal += u.Amount
	}
	st.NetChange = st.Operating.Total + st.Investing.Total + st.Financing.Total + st.UnclassifiedTotal
	if !x.sectioned {
		flows := acc.section(cashFlowPlain, chart)
		st.Flows = &flows
		st.NetChange += flows.Total
	}
	st.ClosingCash = closing
	if len(st.CashAccounts) > 0 {
		balanced := tooLarge == nil && st.OpeningCash+st.NetChange == st.ClosingCash
		st.Balanced = &balanced
	}
	st.Diagnostics = append(overflowDiagnostics(tooLarge), cashFlowDiagnostics(st)...)
	return st
}

// CashFlow builds the statement from posted journals (by report mode)
// dated on or before to; chart marks the cash accounts and places the
// rest.
func CashFlow(journals []book.Journal, chart []book.Account, from, to time.Time, mode ...ReportMode) CashFlowStatement {
	requireEnd("a cash flow statement", to)
	x := newCashFlowIndex(chart, book.UniversalLayout())
	var entries []CashFlowEntry
	for _, j := range journals {
		if !includeInReports(j.Status, mode...) || j.Date.After(to) {
			continue
		}
		touches := false
		for _, l := range j.Lines {
			touches = touches || x.isCash(l.Account)
		}
		if touches {
			entries = append(entries, CashFlowEntry{Date: j.Date.Time, FilePath: j.FilePath, Lines: j.Lines, Opening: j.HasTag(book.TagOpeningBalance)})
		}
	}
	return CashFlowFromEntries(entries, 0, chart, book.UniversalLayout(), from, to)
}

// CashAccountsAmong is the subset of accounts that are cash (isCash), so
// the server can fetch only what moves cash.
func CashAccountsAmong(accounts []string, chart []book.Account) []string {
	x := newCashFlowIndex(chart, book.UniversalLayout())
	var out []string
	for _, a := range accounts {
		if x.isCash(a) {
			out = append(out, a)
		}
	}
	return out
}
