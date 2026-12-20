package accounting

import (
	"strings"

	"github.com/irisbooks/iris/book"
)

// Statement lines: the profit and loss statement and the balance sheet
// laid out by the chart's sections and the book's layout, with the
// layout's subtotals. Every surface builds them here from the rows it
// already has, so the lines are the same everywhere.

// LineKind says what a statement line is.
type LineKind string

const (
	// LineSection holds the accounts of the layout line's sections.
	LineSection LineKind = "section"
	// LineSubtotal is profit so far: everything above it, income minus
	// expenses. Unclassified accounts count only in the last one.
	LineSubtotal LineKind = "subtotal"
	// LineUnclassified holds accounts without a section the layout places,
	// so no intermediate subtotal rests on a guess.
	LineUnclassified LineKind = "unclassified"
	// LineOwner holds a balance sheet side's owner accounts
	// (book.Account.Owner) that set no section: the owner's own money, which
	// a set of accounts lists after the business's sections, not as an
	// account it failed to place.
	LineOwner LineKind = "owner"
)

// StatementLine is one line of a laid-out statement.
type StatementLine struct {
	Kind LineKind `json:"kind"`
	// ID is the subtotal's ID, a section line's sections joined by "+", or
	// "unclassified".
	ID    string      `json:"id"`
	Label book.Labels `json:"label,omitempty"`
	// Type is the accounts' type on a section or unclassified line; empty
	// when a section line holds both income and expenses.
	Type     book.AccountType `json:"type,omitempty"`
	Accounts []string         `json:"accounts,omitempty"` // its rows, in chart order
	// Amount is a section line's total in its accounts' own direction
	// (income and expenses both positive; income − expenses when it holds
	// both) and a subtotal's profit.
	Amount int64 `json:"amount" amount:"currency"`
	// Prior is the same figure for last year when the statement compares.
	Prior *int64 `json:"prior,omitempty" amount:"currency"`
}

// BSLines lays out the balance sheet's two sectioned sides. Equity has no
// sections; the chart's path tree groups it.
type BSLines struct {
	Assets      []StatementLine `json:"assets"`
	Liabilities []StatementLine `json:"liabilities"`
}

// ChartHasSections reports whether any chart account sets a section. A
// chart without one keeps the unsectioned statements: no lines at all.
func ChartHasSections(chart []book.Account) bool {
	for _, a := range chart {
		if a.Section != "" {
			return true
		}
	}
	return false
}

// sectionIndex resolves an account's section by the chart's one
// inheritance rule (inherit).
type sectionIndex map[string]book.Account

func newSectionIndex(chart []book.Account) sectionIndex { return sectionIndex(chartAccounts(chart)) }

func (x sectionIndex) of(path string) book.Section {
	return inherit(x, path, func(a book.Account) book.Section { return a.Section })
}

// owner reports whether an account holds the owner's own money: owner: true
// on it, its contra target or a listed parent (inherit).
func (x sectionIndex) owner(path string) bool {
	return inherit(x, path, func(a book.Account) bool { return a.Owner })
}

// OwnerAccount is the chart's rule for the owner's own money (book.Account
// Owner, inherited like a section): the balance sheet lists these accounts
// on their own line, the cash flow statement counts them as equity, and
// iris yearend folds them into the retained-earnings account.
func OwnerAccount(chart []book.Account) func(path string) bool {
	return newSectionIndex(chart).owner
}

// inherit resolves a statement attribute of an account (its section, cash
// mark or cash flow category): its own, else its contra target's (a
// deduction sits with what it reduces), else its nearest listed parent's;
// the zero value when none. The account need not be listed: a journal may
// use a sub-account the chart doesn't name.
func inherit[T comparable](listed map[string]book.Account, path string, get func(book.Account) T) T {
	return inheritFrom(listed, path, get, 0)
}

func inheritFrom[T comparable](listed map[string]book.Account, path string, get func(book.Account) T, depth int) T {
	var zero T
	if a, ok := listed[path]; ok {
		if v := get(a); v != zero {
			return v
		}
		// Validation refuses contra chains; the depth guard keeps an
		// unvalidated chart from looping.
		if a.Contra != "" && depth < 4 {
			if v := inheritFrom(listed, a.Contra, get, depth+1); v != zero {
				return v
			}
		}
	}
	for p := path; ; {
		i := strings.LastIndex(p, ":")
		if i < 0 {
			return zero
		}
		p = p[:i]
		if a, ok := listed[p]; ok {
			if v := get(a); v != zero {
				return v
			}
		}
	}
}

// UnsectionedAccounts lists, in chart order, the accounts of used (the
// accounts journals use, see UsedAccounts) that the statements can't place:
// income, expense, asset and liability accounts with no section of their
// own, their contra target's or a listed parent's. Empty unless the chart
// sets sections; owner accounts (book.Account.Owner) stand outside the
// business's sections, on their own balance sheet line, and are left out.
func UnsectionedAccounts(used []string, chart []book.Account) []string {
	if !ChartHasSections(chart) {
		return nil
	}
	x := newSectionIndex(chart)
	types := ChartTypes(chart)
	var out []string
	for _, account := range used {
		if x.owner(account) || x.of(account) != "" {
			continue
		}
		switch Classify(account, types) {
		case book.AccountIncome, book.AccountExpense, book.AccountAsset, book.AccountLiability:
			out = append(out, account)
		}
	}
	NewChartOrder(chart).Sort(out)
	return out
}

// UsedAccounts lists the accounts journals' lines use, each once, in the
// order they first appear.
func UsedAccounts(journals []book.Journal) []string {
	seen := map[string]bool{}
	var out []string
	for _, j := range journals {
		for _, l := range j.Lines {
			if l.Account != "" && !seen[l.Account] {
				seen[l.Account] = true
				out = append(out, l.Account)
			}
		}
	}
	return out
}

// SectionOf is an account's resolved section in chart (see sectionIndex).
func SectionOf(path string, chart []book.Account) book.Section {
	return newSectionIndex(chart).of(path)
}

// placeRow is a statement row as placement sees it.
type placeRow struct {
	account string
	typ     book.AccountType
	section book.Section
	owner   bool
}

func placeRows(x sectionIndex, groups ...[]Balance) []placeRow {
	var rows []placeRow
	for _, g := range groups {
		for _, b := range g {
			rows = append(rows, placeRow{account: b.Account, typ: b.Type, section: x.of(b.Account), owner: x.owner(b.Account)})
		}
	}
	return rows
}

// slot is a laid-out line before its figures: the line itself (kind, ID,
// label, type) and the rows on it, by index. A subtotal has no rows.
type slot struct {
	line StatementLine
	rows []int
}

// placePL decides where each P/L row goes: on the first layout line whose
// sections hold its section (and its type, when the line has one). Rows no
// line takes go on unclassified lines (income, then expenses) just before
// the last subtotal, so only that one counts them. Lines with no rows are
// dropped; subtotals stay. This is the one placement rule every laid-out
// P/L uses (PLLines, the 推移表).
func placePL(rows []placeRow, lines []book.LayoutLine) []slot {
	placed := make([]bool, len(rows))
	var out []slot
	take := func(line StatementLine, match func(placeRow) bool) {
		s := slot{line: line}
		for i, r := range rows {
			if !placed[i] && match(r) {
				placed[i] = true
				s.rows = append(s.rows, i)
			}
		}
		if len(s.rows) > 0 {
			out = append(out, s)
		}
	}
	unclassified := func() {
		for _, t := range []book.AccountType{book.AccountIncome, book.AccountExpense} {
			take(StatementLine{Kind: LineUnclassified, ID: "unclassified", Type: t}, func(r placeRow) bool { return r.typ == t })
		}
	}
	for i, ll := range lines {
		if ll.Subtotal != "" {
			if i == len(lines)-1 {
				unclassified()
			}
			out = append(out, slot{line: StatementLine{Kind: LineSubtotal, ID: ll.Subtotal, Label: ll.Label}})
			continue
		}
		take(StatementLine{Kind: LineSection, ID: sectionsID(ll.Sections), Label: ll.Label, Type: ll.Type},
			func(r placeRow) bool { return ll.Sections.Has(r.section) && (ll.Type == "" || r.typ == ll.Type) })
	}
	unclassified() // a layout that doesn't end in a subtotal
	return out
}

// placeSide decides where each row of a balance sheet side goes: the first
// layout line holding its section, else one unclassified line, then the
// owner accounts without a section on an owner line at the end.
func placeSide(rows []placeRow, lines []book.LayoutLine) []slot {
	placed := make([]bool, len(rows))
	var out []slot
	take := func(line StatementLine, match func(placeRow) bool) {
		s := slot{line: line}
		for i, r := range rows {
			if !placed[i] && match(r) {
				placed[i] = true
				s.rows = append(s.rows, i)
			}
		}
		if len(s.rows) > 0 {
			out = append(out, s)
		}
	}
	for _, ll := range lines {
		if ll.Subtotal == "" {
			take(StatementLine{Kind: LineSection, ID: sectionsID(ll.Sections), Label: ll.Label, Type: ll.Type},
				func(r placeRow) bool { return ll.Sections.Has(r.section) })
		}
	}
	take(StatementLine{Kind: LineUnclassified, ID: "unclassified"}, func(r placeRow) bool { return !r.owner })
	take(StatementLine{Kind: LineOwner, ID: "owner"}, func(placeRow) bool { return true })
	return out
}

// profitSign is a row's direction in profit: income adds, expenses take
// away.
func profitSign(t book.AccountType) int64 {
	if t == book.AccountExpense {
		return -1
	}
	return 1
}

// lineSign is how a row adds to its line: in its own direction on a typed
// line, as profit on a line holding both income and expenses.
func lineSign(line StatementLine, t book.AccountType) int64 {
	if line.Kind != LineSubtotal && line.Type == "" {
		return profitSign(t)
	}
	return 1
}

func sectionsID(s book.Sections) string {
	parts := make([]string, len(s))
	for i, x := range s {
		parts[i] = string(x)
	}
	return strings.Join(parts, "+")
}

// PLLines lays out a profit and loss statement's rows (already in chart
// order, Net in each account's own direction) by placePL: a section line
// totals its rows, a subtotal is the profit above it, and the last
// subtotal is the statement's net. Nil when the chart sets no section.
func PLLines(income, expenses []Balance, chart []book.Account, layout book.StatementLayout) []StatementLine {
	if !ChartHasSections(chart) {
		return nil
	}
	all := append(append([]Balance{}, income...), expenses...)
	compare := false
	for _, b := range all {
		compare = compare || b.Prior != nil
	}
	ptr := func(v int64) *int64 {
		if !compare {
			return nil
		}
		return &v
	}
	var out []StatementLine
	var profit, priorProfit int64
	for _, s := range placePL(placeRows(newSectionIndex(chart), income, expenses), layout.ProfitAndLoss) {
		line := s.line
		if line.Kind == LineSubtotal {
			line.Amount, line.Prior = profit, ptr(priorProfit)
			out = append(out, line)
			continue
		}
		var amount, prior int64
		for _, i := range s.rows {
			b := all[i]
			line.Accounts = append(line.Accounts, b.Account)
			amount += lineSign(line, b.Type) * b.Net
			profit += profitSign(b.Type) * b.Net
			if b.Prior != nil {
				prior += lineSign(line, b.Type) * *b.Prior
				priorProfit += profitSign(b.Type) * *b.Prior
			}
		}
		line.Amount, line.Prior = amount, ptr(prior)
		out = append(out, line)
	}
	return out
}

// BSLayout lays out a balance sheet's asset and liability rows by
// placeSide. Nil when the chart sets no section.
func BSLayout(assets, liabilities []Balance, chart []book.Account, layout book.StatementLayout) *BSLines {
	if !ChartHasSections(chart) {
		return nil
	}
	x := newSectionIndex(chart)
	side := func(rows []Balance, lines []book.LayoutLine) []StatementLine {
		compare := false
		for _, b := range rows {
			compare = compare || b.Prior != nil
		}
		out := []StatementLine{}
		for _, s := range placeSide(placeRows(x, rows), lines) {
			line := s.line
			var prior int64
			for _, i := range s.rows {
				line.Accounts = append(line.Accounts, rows[i].Account)
				line.Amount += rows[i].Net
				if rows[i].Prior != nil {
					prior += *rows[i].Prior
				}
			}
			if compare {
				line.Prior = &prior
			}
			out = append(out, line)
		}
		return out
	}
	return &BSLines{
		Assets:      side(assets, layout.BalanceSheet.Assets),
		Liabilities: side(liabilities, layout.BalanceSheet.Liabilities),
	}
}

// TrendLayoutLine is a laid-out line across a 推移表's months: Values per
// month like TrendRow's, Total the period's sum for a profit-and-loss line
// and the closing figure for a balance-sheet line.
type TrendLayoutLine struct {
	Kind     LineKind         `json:"kind"`
	ID       string           `json:"id"`
	Label    book.Labels      `json:"label,omitempty"`
	Type     book.AccountType `json:"type,omitempty"`
	Accounts []string         `json:"accounts,omitempty"`
	Values   []int64          `json:"values" amount:"currency"`
	Total    int64            `json:"total" amount:"currency"`
}

// TrendLines lays out a 推移表 by section: the P/L lines per month, and
// the asset and liability sides at each month-end.
type TrendLines struct {
	ProfitAndLoss []TrendLayoutLine `json:"profitAndLoss"`
	Assets        []TrendLayoutLine `json:"assets"`
	Liabilities   []TrendLayoutLine `json:"liabilities"`
}

func trendPlaceRows(x sectionIndex, groups ...[]TrendRow) ([]placeRow, []TrendRow) {
	var rows []placeRow
	var all []TrendRow
	for _, g := range groups {
		for _, r := range g {
			rows = append(rows, placeRow{account: r.Account, typ: r.Type, section: x.of(r.Account), owner: x.owner(r.Account)})
			all = append(all, r)
		}
	}
	return rows, all
}

// TrendLayout lays out a 推移表 the way PLLines and BSLayout lay out the
// statements, month by month. Nil when the chart sets no section.
func TrendLayout(st TrendStatement, chart []book.Account, layout book.StatementLayout) *TrendLines {
	if !ChartHasSections(chart) {
		return nil
	}
	n := len(st.Months)
	x := newSectionIndex(chart)
	out := &TrendLines{ProfitAndLoss: []TrendLayoutLine{}, Assets: []TrendLayoutLine{}, Liabilities: []TrendLayoutLine{}}
	rows, all := trendPlaceRows(x, st.Income, st.Expenses)
	profit := make([]int64, n)
	for _, s := range placePL(rows, layout.ProfitAndLoss) {
		line := TrendLayoutLine{Kind: s.line.Kind, ID: s.line.ID, Label: s.line.Label, Type: s.line.Type, Values: make([]int64, n)}
		if line.Kind == LineSubtotal {
			copy(line.Values, profit)
		}
		for _, i := range s.rows {
			r := all[i]
			line.Accounts = append(line.Accounts, r.Account)
			for m, v := range r.Values {
				line.Values[m] += lineSign(s.line, r.Type) * v
				profit[m] += profitSign(r.Type) * v
			}
		}
		for _, v := range line.Values {
			line.Total += v
		}
		out.ProfitAndLoss = append(out.ProfitAndLoss, line)
	}
	side := func(group []TrendRow, lines []book.LayoutLine) []TrendLayoutLine {
		rows, all := trendPlaceRows(x, group)
		res := []TrendLayoutLine{}
		for _, s := range placeSide(rows, lines) {
			line := TrendLayoutLine{Kind: s.line.Kind, ID: s.line.ID, Label: s.line.Label, Type: s.line.Type, Values: make([]int64, n)}
			for _, i := range s.rows {
				line.Accounts = append(line.Accounts, all[i].Account)
				for m, v := range all[i].Values {
					line.Values[m] += v
				}
			}
			if n > 0 {
				line.Total = line.Values[n-1]
			}
			res = append(res, line)
		}
		return res
	}
	out.Assets = side(st.Assets, layout.BalanceSheet.Assets)
	out.Liabilities = side(st.Liabilities, layout.BalanceSheet.Liabilities)
	return out
}
