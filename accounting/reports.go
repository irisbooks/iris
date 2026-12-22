package accounting

import (
	"sort"
	"time"

	"github.com/irisbooks/iris/book"
)

// This file holds the pure, in-memory financial-statement builders that
// operate directly on a parsed []book.Journal plus an optional chart-type
// map. They are the file-mode counterparts to the SQLite-backed report
// methods in internal/index — same classification rules (via Classify +
// NativeSign), same posted-only inclusion — so `iris report` (offline,
// no index) and the desktop/web (indexed) agree on every number.
//
// Inclusion follows includeInReports (posted only); see engine.go.

// NativeSign returns +1 for debit-normal account types (asset, expense)
// and -1 for credit-normal types (liability, equity, income). Unknown
// types return +1, so an unclassified account presents on the debit side
// rather than getting a confusing sign flip.
//
// This is the single source of truth for native-direction presentation;
// the index report layer delegates to it.
func NativeSign(t book.AccountType) int64 {
	switch t {
	case book.AccountLiability, book.AccountEquity, book.AccountIncome:
		return -1
	}
	return 1
}

// TBStatement is a classified trial balance as of a date.
type TBStatement struct {
	AsOf        string    `json:"asOf,omitempty"`
	Rows        []Balance `json:"rows"`
	TotalDebit  int64     `json:"totalDebit" amount:"currency"`
	TotalCredit int64     `json:"totalCredit" amount:"currency"`
	Balanced    bool      `json:"balanced"`
	// Diagnostics explain balances standing on the unusual side.
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
}

// PLStatement is a profit-and-loss report over a date range. Net values on
// each Balance are native-signed (income/expense both present as positive
// accumulations); list rows with a zero net are omitted.
type PLStatement struct {
	From         string    `json:"from,omitempty"`
	To           string    `json:"to,omitempty"`
	Income       []Balance `json:"income"`
	Expenses     []Balance `json:"expenses"`
	TotalIncome  int64     `json:"totalIncome" amount:"currency"`
	TotalExpense int64     `json:"totalExpense" amount:"currency"`
	Net          int64     `json:"net" amount:"currency"`
	// Prior is last year's totals, when the statement compares with it.
	Prior *PLPrior `json:"prior,omitempty"`
	// Lines lays the statement out by the chart's sections and the book's
	// layout, with its subtotals (PLLines); absent when the chart sets no
	// section.
	Lines []StatementLine `json:"lines,omitempty"`
	// ContraNets nets each contra account's target (ContraNets): a net
	// sales figure, say. Absent without contra accounts.
	ContraNets []ContraNet `json:"contraNets,omitempty"`
	// Diagnostics say why a figure is missing (no prior-year file).
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
}

// BSStatement is a balance sheet as of a date. CurrentEarnings (当期純利益)
// is the period's income-minus-expense up to AsOf, folded into the
// liabilities-and-equity side so the sheet balances even mid-year before a
// seal closes earnings into retained equity — the same fold the year-end
// carry-forward performs at seal time.
type BSStatement struct {
	AsOf             string    `json:"asOf,omitempty"`
	Assets           []Balance `json:"assets"`
	Liabilities      []Balance `json:"liabilities"`
	Equity           []Balance `json:"equity"`
	TotalAssets      int64     `json:"totalAssets" amount:"currency"`
	TotalLiabilities int64     `json:"totalLiabilities" amount:"currency"`
	TotalEquity      int64     `json:"totalEquity" amount:"currency"`
	CurrentEarnings  int64     `json:"currentEarnings" amount:"currency"`
	Balanced         bool      `json:"balanced"`
	// Prior is last year's totals, when the statement compares with it.
	Prior *BSPrior `json:"prior,omitempty"`
	// Lines lays the asset and liability sides out by section (BSLayout);
	// absent when the chart sets no section.
	Lines *BSLines `json:"lines,omitempty"`
	// ContraNets nets each contra account's target (ContraNets): equipment
	// less its accumulated depreciation. Absent without contra accounts.
	ContraNets []ContraNet `json:"contraNets,omitempty"`
	// Diagnostics say why a figure is missing or likely off (unusual
	// balance sides, no prior-year file).
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
}

// LedgerEntry is one posting in a Ledger. Account is the account the line
// hit: the ledger's own, or a sub-account in a parent's ledger. Counter is
// its 相手勘定, with the entry's other lines in Opposite and SameSide when
// they say more than the label (Counterpart). Balance is the running
// balance after the row in the 残高式 layout: never negative, standing on
// BalanceSide (omitted at zero).
type LedgerEntry struct {
	Date        string      `json:"date"`
	FilePath    string      `json:"filePath"`
	Account     string      `json:"account"`
	Payee       string      `json:"payee"`
	Status      string      `json:"status"`
	Memo        string      `json:"memo,omitempty"`
	Summary     string      `json:"summary,omitempty"` // the journal's book.BodySummary; the 摘要 when Memo is empty
	Counter     Counter     `json:"counter"`
	Opposite    []EntryLine `json:"opposite,omitempty"`
	SameSide    []EntryLine `json:"sameSide,omitempty"`
	Debit       int64       `json:"debit" amount:"currency"`
	Credit      int64       `json:"credit" amount:"currency"`
	Balance     int64       `json:"balance" amount:"currency"`
	BalanceSide book.Side   `json:"balanceSide,omitempty"`
}

// Ledger is the general ledger (総勘定元帳) for one account and the accounts
// beneath it (InLedger) over From to To: every posting in date order with
// its running balance, 月計 / 累計 per month and debit/credit totals. Every
// surface returns this one shape: the CLI, local and remote MCP, iris view
// and the web API. OpeningBalance is what postings before From carried in
// and ClosingBalance the balance after the last row, both 残高式 like each
// entry's. From is empty when the ledger lists from the start, To when it
// has no end.
type Ledger struct {
	Account            string        `json:"account"`
	From               string        `json:"from,omitempty"`
	To                 string        `json:"to,omitempty"`
	OpeningBalance     int64         `json:"openingBalance" amount:"currency"`
	OpeningBalanceSide book.Side     `json:"openingBalanceSide,omitempty"`
	Entries            []LedgerEntry `json:"entries"`
	Months             []LedgerMonth `json:"months"`
	TotalDebit         int64         `json:"totalDebit" amount:"currency"`
	TotalCredit        int64         `json:"totalCredit" amount:"currency"`
	ClosingBalance     int64         `json:"closingBalance" amount:"currency"`
	ClosingBalanceSide book.Side     `json:"closingBalanceSide,omitempty"`
}

// LedgerFromRows assembles a Ledger from rows LedgerRows computed from
// carried.Net. The server builds its ledgers with it too, so every lens
// shapes rows the same way. Zero from or to leaves From or To empty.
func LedgerFromRows(account string, from, to time.Time, carried Carried, rows []LedgerRow) Ledger {
	st := Ledger{Account: account, Entries: make([]LedgerEntry, 0, len(rows)), Months: LedgerMonths(carried, rows)}
	if !from.IsZero() {
		st.From = from.Format("2006-01-02")
	}
	if !to.IsZero() {
		st.To = to.Format("2006-01-02")
	}
	st.OpeningBalance, st.OpeningBalanceSide = Sided(carried.Net)
	net := carried.Net
	for _, r := range rows {
		bal, side := Sided(r.Net)
		st.Entries = append(st.Entries, LedgerEntry{
			Date: r.Date.Format("2006-01-02"), FilePath: r.FilePath, Account: r.Lines[r.Index].Account, Payee: r.Payee, Status: r.Status,
			Memo: r.Lines[r.Index].Memo, Summary: book.BodySummary(r.Body),
			Counter: r.Counter, Opposite: r.Opposite, SameSide: r.SameSide,
			Debit: r.Debit, Credit: r.Credit, Balance: bal, BalanceSide: side,
		})
		st.TotalDebit += r.Debit
		st.TotalCredit += r.Credit
		net = r.Net
	}
	st.ClosingBalance, st.ClosingBalanceSide = Sided(net)
	return st
}

// AccountLedger builds the ledger for account (and the accounts beneath it,
// InLedger) over the journals included in the report mode and dated in
// [from, to]; a zero from lists from the first entry. Postings before from
// count toward the balance and the 累計 but aren't listed. A
// carried book's opening-balances entry is its first entry, so a ledger
// from the start shows it as the first row with 前期繰越 as its 相手勘定, the
// paper-ledger convention. Entries are sorted by date then file path, each
// journal's lines in their order, so output is stable across filesystem
// walk order.
func AccountLedger(journals []book.Journal, account string, from, to time.Time, mode ...ReportMode) Ledger {
	requireEnd("a ledger", to)
	carried, listed := SplitCarriedIn(accountPostings(journals, account, to, mode...), from)
	return LedgerFromRows(account, from, to, carried, LedgerRows(carried.Net, listed))
}

// TrialBalanceReport returns a classified trial balance: raw debit/credit
// totals per posted account plus a native-signed Net and the account Type,
// with a balanced flag. Rows follow the chart's order (ChartOrder) and
// carry its codes. chart is the chart's accounts as listed and may be nil.
func TrialBalanceReport(journals []book.Journal, chart []book.Account, asOf time.Time, mode ...ReportMode) TBStatement {
	rows := TrialBalance(journals, asOf, mode...)
	OrderBalances(rows, chart)
	types := ChartTypes(chart)
	st := TBStatement{}
	st.AsOf = asOf.Format("2006-01-02")
	for i := range rows {
		rows[i].Type = Classify(rows[i].Account, types)
		rows[i].Net = NativeSign(rows[i].Type) * rows[i].Signed()
		st.TotalDebit += rows[i].Debits
		st.TotalCredit += rows[i].Credits
	}
	st.Rows = rows
	overflow := totalsDiagnostics(journals)
	st.Balanced = len(overflow) == 0 && st.TotalDebit == st.TotalCredit
	st.Diagnostics = append(overflow, BalanceDiagnostics(rows, OpeningAccounts(journals))...)
	return st
}

// ProfitAndLoss aggregates posted income and expense accounts over the
// inclusive date range [from, to]; a zero from means from the first entry.
// Rows follow
// the chart's order and carry its codes. chart is the chart's accounts as
// listed and may be nil — accounts then classify by path prefix alone
// (ClassifyByPrefix).
func ProfitAndLoss(journals []book.Journal, chart []book.Account, from, to time.Time, mode ...ReportMode) PLStatement {
	requireEnd("a profit and loss statement", to)
	agg := aggregate(journals, from, to, mode...)
	types := ChartTypes(chart)
	// Initialize to empty (non-nil) slices so the JSON contract is always
	// an array, never null — friendlier for the LLM / scripting consumers.
	pl := PLStatement{Income: []Balance{}, Expenses: []Balance{}}
	if !from.IsZero() {
		pl.From = from.Format("2006-01-02")
	}
	pl.To = to.Format("2006-01-02")
	for _, acct := range sortedAccounts(agg) {
		b := agg[acct]
		switch Classify(acct, types) {
		case book.AccountIncome:
			net := b.Credits - b.Debits
			if net == 0 {
				continue
			}
			pl.Income = append(pl.Income, classified(acct, b, book.AccountIncome, net))
			pl.TotalIncome += net
		case book.AccountExpense:
			net := b.Debits - b.Credits
			if net == 0 {
				continue
			}
			pl.Expenses = append(pl.Expenses, classified(acct, b, book.AccountExpense, net))
			pl.TotalExpense += net
		}
	}
	OrderBalances(pl.Income, chart)
	OrderBalances(pl.Expenses, chart)
	pl.Net = pl.TotalIncome - pl.TotalExpense
	pl.Lines = PLLines(pl.Income, pl.Expenses, chart, book.UniversalLayout())
	pl.ContraNets = ContraNets(chart, pl.Income, pl.Expenses)
	pl.Diagnostics = totalsDiagnostics(journals)
	return pl
}

// BalanceSheet aggregates every posted balance dated on or before asOf
// into assets / liabilities / equity, folding period earnings (income
// minus expense) into CurrentEarnings so assets == liabilities + equity +
// current earnings. A book covers one fiscal year and its opening
// balances entry carries balance-sheet accounts only (prior earnings are
// already in its equity lines), so CurrentEarnings is the year's own net
// income. Rows follow the chart's order and carry its codes. chart is the chart's accounts as
// listed and may be nil (prefix classification).
func BalanceSheet(journals []book.Journal, chart []book.Account, asOf time.Time, mode ...ReportMode) BSStatement {
	requireEnd("a balance sheet", asOf)
	agg := aggregate(journals, time.Time{}, asOf, mode...)
	types := ChartTypes(chart)
	bs := BSStatement{Assets: []Balance{}, Liabilities: []Balance{}, Equity: []Balance{}}
	bs.AsOf = asOf.Format("2006-01-02")
	var incomeNet, expenseNet int64
	for _, acct := range sortedAccounts(agg) {
		b := agg[acct]
		t := Classify(acct, types)
		switch t {
		case book.AccountAsset:
			net := b.Debits - b.Credits
			if net == 0 {
				continue
			}
			bs.Assets = append(bs.Assets, classified(acct, b, t, net))
			bs.TotalAssets += net
		case book.AccountLiability:
			net := b.Credits - b.Debits
			if net == 0 {
				continue
			}
			bs.Liabilities = append(bs.Liabilities, classified(acct, b, t, net))
			bs.TotalLiabilities += net
		case book.AccountEquity:
			net := b.Credits - b.Debits
			if net == 0 {
				continue
			}
			bs.Equity = append(bs.Equity, classified(acct, b, t, net))
			bs.TotalEquity += net
		case book.AccountIncome:
			incomeNet += b.Credits - b.Debits
		case book.AccountExpense:
			expenseNet += b.Debits - b.Credits
		}
	}
	OrderBalances(bs.Assets, chart)
	OrderBalances(bs.Liabilities, chart)
	OrderBalances(bs.Equity, chart)
	bs.CurrentEarnings = incomeNet - expenseNet
	overflow := totalsDiagnostics(journals)
	bs.Balanced = len(overflow) == 0 && bs.TotalAssets == bs.TotalLiabilities+bs.TotalEquity+bs.CurrentEarnings
	bs.Lines = BSLayout(bs.Assets, bs.Liabilities, chart, book.UniversalLayout())
	bs.ContraNets = ContraNets(chart, bs.Assets, bs.Liabilities, bs.Equity)
	bs.Diagnostics = append(overflow, BalanceDiagnostics(append(append([]Balance(nil), bs.Assets...), bs.Liabilities...), OpeningAccounts(journals))...)
	return bs
}

// aggregate sums raw debit/credit per account over posted journals in the
// inclusive date range [from, to] (a zero from means from the first entry).
func aggregate(journals []book.Journal, from, to time.Time, mode ...ReportMode) map[string]*Balance {
	agg := make(map[string]*Balance)
	for _, j := range journals {
		if !includeInReports(j.Status, mode...) {
			continue
		}
		if !from.IsZero() && j.Date.Before(from) {
			continue
		}
		if !to.IsZero() && j.Date.After(to) {
			continue
		}
		for _, line := range j.Lines {
			b, ok := agg[line.Account]
			if !ok {
				b = &Balance{Account: line.Account}
				agg[line.Account] = b
			}
			b.Debits += line.Debit
			b.Credits += line.Credit
			b.Net = b.Signed()
		}
	}
	return agg
}

func classified(account string, b *Balance, t book.AccountType, net int64) Balance {
	return Balance{Account: account, Debits: b.Debits, Credits: b.Credits, Type: t, Net: net}
}

func sortedAccounts(agg map[string]*Balance) []string {
	out := make([]string, 0, len(agg))
	for k := range agg {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// PeriodBalance is one account's row in a period trial balance (月次試算表):
// the balance carried in, the period's debits and credits, and the closing
// balance. Opening and Closing are native-signed like Balance.Net.
type PeriodBalance struct {
	Account string           `json:"account"`
	Code    string           `json:"code,omitempty"`
	Contra  string           `json:"contra,omitempty"`
	Type    book.AccountType `json:"type,omitempty"`
	Opening int64            `json:"opening" amount:"currency"`
	Debits  int64            `json:"debits" amount:"currency"`
	Credits int64            `json:"credits" amount:"currency"`
	Closing int64            `json:"closing" amount:"currency"`
}

// PeriodTBStatement is a trial balance over [From, To]. Each pair of
// totals ties in a sound book: debit-side and credit-side opening
// balances, the period's debits and credits, and the closing balances.
type PeriodTBStatement struct {
	From               string          `json:"from"`
	To                 string          `json:"to"`
	Rows               []PeriodBalance `json:"rows"`
	TotalOpeningDebit  int64           `json:"totalOpeningDebit" amount:"currency"`
	TotalOpeningCredit int64           `json:"totalOpeningCredit" amount:"currency"`
	TotalDebit         int64           `json:"totalDebit" amount:"currency"`
	TotalCredit        int64           `json:"totalCredit" amount:"currency"`
	TotalClosingDebit  int64           `json:"totalClosingDebit" amount:"currency"`
	TotalClosingCredit int64           `json:"totalClosingCredit" amount:"currency"`
	Balanced           bool            `json:"balanced"`
	// Diagnostics say that the figures are wrong: the amounts were too large
	// to add up (DiagAmountOverflow), and then Balanced is false.
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
}

// PeriodAmounts is one account's raw totals for a period trial balance,
// split by CarriedIn. The server fetches them grouped; several entries for
// one account add up.
type PeriodAmounts struct {
	Account                     string
	OpeningDebit, OpeningCredit int64
	Debit, Credit               int64
}

// CarriedIn reports whether a line belongs in a period trial balance's
// opening column: dated before the period, or on the book's
// opening-balances entry whatever its date (前期繰越, identified by tag).
func CarriedIn(beforeFrom, openingEntry bool) bool { return beforeFrom || openingEntry }

// PeriodTrialBalance builds the trial balance over [from, to] from posted
// journals; a zero from means from the first entry. chart is the chart's accounts as listed and may be nil.
func PeriodTrialBalance(journals []book.Journal, chart []book.Account, from, to time.Time, mode ...ReportMode) PeriodTBStatement {
	requireEnd("a period trial balance", to)
	var amounts []PeriodAmounts
	index := map[string]int{}
	for _, j := range journals {
		if !includeInReports(j.Status, mode...) || j.Date.After(to) {
			continue
		}
		carried := CarriedIn(j.Date.Before(from), j.HasTag(book.TagOpeningBalance))
		for _, l := range j.Lines {
			i, ok := index[l.Account]
			if !ok {
				i = len(amounts)
				index[l.Account] = i
				amounts = append(amounts, PeriodAmounts{Account: l.Account})
			}
			if carried {
				amounts[i].OpeningDebit += l.Debit
				amounts[i].OpeningCredit += l.Credit
			} else {
				amounts[i].Debit += l.Debit
				amounts[i].Credit += l.Credit
			}
		}
	}
	st := PeriodTrialBalanceFromAmounts(amounts, chart, from, to)
	if overflow := totalsDiagnostics(journals); overflow != nil {
		st.Balanced, st.Diagnostics = false, overflow
	}
	return st
}

// PeriodTrialBalanceFromAmounts assembles the statement: rows in chart
// order with the chart's codes, native-signed balances, and the totals.
// An account with no balance carried in and no movement is left out.
func PeriodTrialBalanceFromAmounts(amounts []PeriodAmounts, chart []book.Account, from, to time.Time) PeriodTBStatement {
	merged := map[string]*PeriodAmounts{}
	var paths []string
	var size Totals
	var tooLarge error
	for _, a := range amounts {
		if tooLarge == nil {
			tooLarge = size.count(a.OpeningDebit, a.OpeningCredit, a.Debit, a.Credit)
		}
		m := merged[a.Account]
		if m == nil {
			m = &PeriodAmounts{Account: a.Account}
			merged[a.Account] = m
			paths = append(paths, a.Account)
		}
		m.OpeningDebit += a.OpeningDebit
		m.OpeningCredit += a.OpeningCredit
		m.Debit += a.Debit
		m.Credit += a.Credit
	}
	NewChartOrder(chart).Sort(paths)
	types := ChartTypes(chart)
	listed := chartAccounts(chart)
	st := PeriodTBStatement{From: from.Format("2006-01-02"), To: to.Format("2006-01-02"), Rows: []PeriodBalance{}}
	side := func(net int64, debit, credit *int64) {
		if net > 0 {
			*debit += net
		} else {
			*credit -= net
		}
	}
	for _, p := range paths {
		m := merged[p]
		opening := m.OpeningDebit - m.OpeningCredit
		if opening == 0 && m.Debit == 0 && m.Credit == 0 {
			continue
		}
		closing := opening + m.Debit - m.Credit
		t := Classify(p, types)
		sign := NativeSign(t)
		st.Rows = append(st.Rows, PeriodBalance{Account: p, Code: listed[p].Code, Contra: listed[p].Contra, Type: t, Opening: sign * opening, Debits: m.Debit, Credits: m.Credit, Closing: sign * closing})
		side(opening, &st.TotalOpeningDebit, &st.TotalOpeningCredit)
		side(closing, &st.TotalClosingDebit, &st.TotalClosingCredit)
		st.TotalDebit += m.Debit
		st.TotalCredit += m.Credit
	}
	st.Diagnostics = overflowDiagnostics(tooLarge)
	st.Balanced = tooLarge == nil && st.TotalOpeningDebit == st.TotalOpeningCredit && st.TotalDebit == st.TotalCredit && st.TotalClosingDebit == st.TotalClosingCredit
	return st
}
