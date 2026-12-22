package accounting

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/irisbooks/iris/book"
)

// TrendRow is one account across the months of a 月次推移表. Values are
// native-signed like Balance.Net: for an income or expense account each
// month's movement, with Total the period's sum; for an asset, liability or
// equity account the balance at each month's end, with Total the closing
// balance.
type TrendRow struct {
	Account string           `json:"account"`
	Code    string           `json:"code,omitempty"`
	Contra  string           `json:"contra,omitempty"`
	Type    book.AccountType `json:"type,omitempty"`
	Values  []int64          `json:"values" amount:"currency"`
	Total   int64            `json:"total" amount:"currency"`
}

// TrendLine is a line across a 推移表's months that no single account
// owns: a section total, net income, current earnings. Total is the
// period's sum for a profit-and-loss line and the closing figure for a
// balance-sheet line, like TrendRow's.
type TrendLine struct {
	Values []int64 `json:"values" amount:"currency"`
	Total  int64   `json:"total" amount:"currency"`
}

// TrendStatement is the monthly trend (月次推移表) over whole calendar
// months, from the month of From to the month of To: profit and loss per
// month and the balance sheet at each month's end, in chart order, each
// section with its total. The balance-sheet half closes the way
// BSStatement does: CurrentEarnings (当期純利益 up to each month-end) sits
// with equity, so every month-end column ties and Balanced says so.
type TrendStatement struct {
	From             string     `json:"from"`
	To               string     `json:"to"`
	Months           []string   `json:"months"` // YYYY-MM
	Income           []TrendRow `json:"income"`
	TotalIncome      TrendLine  `json:"totalIncome"`
	Expenses         []TrendRow `json:"expenses"`
	TotalExpenses    TrendLine  `json:"totalExpenses"`
	NetIncome        TrendLine  `json:"netIncome"` // each month's income − expenses
	Assets           []TrendRow `json:"assets"`
	TotalAssets      TrendLine  `json:"totalAssets"`
	Liabilities      []TrendRow `json:"liabilities"`
	TotalLiabilities TrendLine  `json:"totalLiabilities"`
	Equity           []TrendRow `json:"equity"`
	TotalEquity      TrendLine  `json:"totalEquity"`
	CurrentEarnings  TrendLine  `json:"currentEarnings"` // income − expenses up to each month-end
	Balanced         bool       `json:"balanced"`        // assets = liabilities + equity + current earnings at every month-end
	// Lines lays the months out by section, as PLLines and BSLayout lay
	// out the statements (TrendLayout); absent when the chart sets no
	// section.
	Lines *TrendLines `json:"lines,omitempty"`
	// Diagnostics say that the figures are wrong: the amounts were too large
	// to add up (DiagAmountOverflow), and then Balanced is false.
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
}

// MonthlyNet is one account's signed debit−credit movement in a calendar
// month (YYYY-MM). The server fetches these grouped; several for one
// account and month add up.
type MonthlyNet struct {
	Account string
	Month   string
	Net     int64
}

// MonthlyTrend builds the 月次推移表 from posted journals dated on or before
// to. chart is the chart's accounts as listed and may be nil.
func MonthlyTrend(journals []book.Journal, chart []book.Account, from, to time.Time, mode ...ReportMode) TrendStatement {
	requireEnd("a monthly trend", to)
	var nets []MonthlyNet
	for _, j := range journals {
		if !includeInReports(j.Status, mode...) || j.Date.After(to) {
			continue
		}
		month := j.Date.Format("2006-01")
		for _, l := range j.Lines {
			nets = append(nets, MonthlyNet{Account: l.Account, Month: month, Net: l.Debit - l.Credit})
		}
	}
	st := TrendFromNets(nets, chart, from, to)
	if overflow := totalsDiagnostics(journals); overflow != nil {
		st.Balanced, st.Diagnostics = false, overflow
	}
	return st
}

// MaxTrendMonths caps a 推移表's columns. Every column costs a value per
// account and per total line, so an open-ended span (to in year 9999) would
// allocate hundreds of megabytes; ten years is far more than a book (one
// business × one fiscal year) needs.
const MaxTrendMonths = 120

// TrendMonths is the number of calendar months a trend from from to to
// spans, counting both ends; zero or less when to's month is before from's.
func TrendMonths(from, to time.Time) int {
	return monthOrdinal(to) - monthOrdinal(from) + 1
}

// CheckTrendSpan refuses a trend span over MaxTrendMonths months or past
// year 9999, so callers can reject the request before building anything.
func CheckTrendSpan(from, to time.Time) error {
	if from.Year() > 9999 || to.Year() > 9999 {
		return fmt.Errorf("trend dates must be in year 9999 or earlier")
	}
	if n := TrendMonths(from, to); n > MaxTrendMonths {
		return fmt.Errorf("trend spans %d months; the most is %d", n, MaxTrendMonths)
	}
	return nil
}

// monthOrdinal numbers calendar months so they compare as integers, which
// formatted YYYY-MM strings do not past year 9999 ("10000-01" < "9999-12").
func monthOrdinal(t time.Time) int { return t.Year()*12 + int(t.Month()) - 1 }

// parseMonthOrdinal is monthOrdinal for a MonthlyNet's YYYY-MM.
func parseMonthOrdinal(month string) (int, bool) {
	y, m, ok := strings.Cut(month, "-")
	if !ok {
		return 0, false
	}
	year, err1 := strconv.Atoi(y)
	mon, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || mon < 1 || mon > 12 {
		return 0, false
	}
	return year*12 + mon - 1, true
}

// TrendFromNets assembles the 推移表 from monthly movements. Movements in
// months before from's count toward the balance-sheet balances and current
// earnings only; months after to's are ignored. A span over MaxTrendMonths
// is cut to its first MaxTrendMonths months (To then reads the last
// month's end); callers that take the span from a request refuse it first
// with CheckTrendSpan.
func TrendFromNets(nets []MonthlyNet, chart []book.Account, from, to time.Time) TrendStatement {
	first, last := monthOrdinal(from), monthOrdinal(to)
	if last-first+1 > MaxTrendMonths {
		last = first + MaxTrendMonths - 1
		to = time.Date(last/12, time.Month(last%12+1), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, -1)
	}
	st := TrendStatement{From: from.Format("2006-01-02"), To: to.Format("2006-01-02"),
		Months: []string{}, Income: []TrendRow{}, Expenses: []TrendRow{},
		Assets: []TrendRow{}, Liabilities: []TrendRow{}, Equity: []TrendRow{}}
	for o := first; o <= last; o++ {
		st.Months = append(st.Months, time.Date(o/12, time.Month(o%12+1), 1, 0, 0, 0, 0, time.UTC).Format("2006-01"))
	}
	n := len(st.Months)
	line := func() TrendLine { return TrendLine{Values: make([]int64, n)} }
	st.TotalIncome, st.TotalExpenses, st.NetIncome = line(), line(), line()
	st.TotalAssets, st.TotalLiabilities, st.TotalEquity, st.CurrentEarnings = line(), line(), line(), line()
	type acc struct {
		before int64   // movement before the first month
		months []int64 // movement per month
	}
	byAccount := map[string]*acc{}
	var paths []string
	var size Totals
	var tooLarge error
	for _, net := range nets {
		if tooLarge == nil {
			tooLarge = size.count(net.Net)
		}
		o, ok := parseMonthOrdinal(net.Month)
		if !ok || o > last {
			continue
		}
		a := byAccount[net.Account]
		if a == nil {
			a = &acc{months: make([]int64, n)}
			byAccount[net.Account] = a
			paths = append(paths, net.Account)
		}
		if o < first {
			a.before += net.Net
		} else {
			a.months[o-first] += net.Net
		}
	}
	NewChartOrder(chart).Sort(paths)
	types := ChartTypes(chart)
	listed := chartAccounts(chart)
	totals := map[book.AccountType]*TrendLine{
		book.AccountIncome: &st.TotalIncome, book.AccountExpense: &st.TotalExpenses,
		book.AccountAsset: &st.TotalAssets, book.AccountLiability: &st.TotalLiabilities, book.AccountEquity: &st.TotalEquity,
	}
	rows := map[book.AccountType]*[]TrendRow{
		book.AccountIncome: &st.Income, book.AccountExpense: &st.Expenses,
		book.AccountAsset: &st.Assets, book.AccountLiability: &st.Liabilities, book.AccountEquity: &st.Equity,
	}
	for _, p := range paths {
		a := byAccount[p]
		t := Classify(p, types)
		total, ok := totals[t]
		if !ok {
			continue
		}
		sign := NativeSign(t)
		row := TrendRow{Account: p, Code: listed[p].Code, Contra: listed[p].Contra, Type: t, Values: make([]int64, n)}
		nonzero := false
		if t == book.AccountIncome || t == book.AccountExpense {
			earned := -a.before // income − expense = −(debit − credit)
			for i, net := range a.months {
				row.Values[i] = sign * net
				row.Total += row.Values[i]
				st.NetIncome.Values[i] -= net
				earned -= net
				st.CurrentEarnings.Values[i] += earned
				nonzero = nonzero || net != 0
			}
		} else {
			balance := a.before
			for i, net := range a.months {
				balance += net
				row.Values[i] = sign * balance
				nonzero = nonzero || balance != 0
			}
			row.Total = sign * balance
		}
		for i, v := range row.Values {
			total.Values[i] += v
		}
		if !nonzero {
			continue
		}
		*rows[t] = append(*rows[t], row)
	}
	st.Balanced, st.Diagnostics = tooLarge == nil, overflowDiagnostics(tooLarge)
	for i := range st.Months {
		if st.TotalAssets.Values[i] != st.TotalLiabilities.Values[i]+st.TotalEquity.Values[i]+st.CurrentEarnings.Values[i] {
			st.Balanced = false
		}
	}
	for _, l := range []*TrendLine{&st.TotalIncome, &st.TotalExpenses, &st.NetIncome} {
		for _, v := range l.Values {
			l.Total += v
		}
	}
	for _, l := range []*TrendLine{&st.TotalAssets, &st.TotalLiabilities, &st.TotalEquity, &st.CurrentEarnings} {
		if n > 0 {
			l.Total = l.Values[n-1]
		}
	}
	st.Lines = TrendLayout(st, chart, book.UniversalLayout())
	return st
}
