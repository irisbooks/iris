package accounting

import (
	"time"

	"github.com/irisbooks/iris/book"
)

// PriorYearFromJournals summarizes the fiscal year [from, to] for the next
// book's book.FilePriorYear: per account, the opening-balances entry (by its
// tag) as Opening and every other posted line as its month's movement.
// Accounts follow the chart.
func PriorYearFromJournals(journals []book.Journal, chart []book.Account, fy int, from, to time.Time) book.PriorYear {
	p := book.PriorYear{SchemaVersion: 1, FiscalYear: fy, From: book.Date{Time: from}, To: book.Date{Time: to}, Accounts: []book.PriorYearAccount{}}
	type acc struct {
		opening book.PriorYearAmounts
		months  map[string]*book.PriorYearMonth
		order   []string
	}
	byAccount := map[string]*acc{}
	var paths []string
	for _, j := range journals {
		if j.Status != book.StatusPosted || j.Date.After(to) {
			continue
		}
		opening := j.HasTag(book.TagOpeningBalance)
		if !opening && j.Date.Before(from) {
			continue
		}
		month := j.Date.Format("2006-01")
		for _, l := range j.Lines {
			a := byAccount[l.Account]
			if a == nil {
				a = &acc{months: map[string]*book.PriorYearMonth{}}
				byAccount[l.Account] = a
				paths = append(paths, l.Account)
			}
			if opening {
				a.opening.Debit += l.Debit
				a.opening.Credit += l.Credit
				continue
			}
			m := a.months[month]
			if m == nil {
				m = &book.PriorYearMonth{Month: month}
				a.months[month] = m
				a.order = append(a.order, month)
			}
			m.Debit += l.Debit
			m.Credit += l.Credit
		}
	}
	NewChartOrder(chart).Sort(paths)
	types := ChartTypes(chart)
	for _, path := range paths {
		a := byAccount[path]
		out := book.PriorYearAccount{Account: path, Type: Classify(path, types), Opening: a.opening}
		for m := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC); !m.After(to); m = m.AddDate(0, 1, 0) {
			if v := a.months[m.Format("2006-01")]; v != nil && (v.Debit != 0 || v.Credit != 0) {
				out.Months = append(out.Months, *v)
			}
		}
		p.Accounts = append(p.Accounts, out)
	}
	return p
}

// PLPrior is last year's P/L over the same calendar months.
type PLPrior struct {
	From         string `json:"from"`
	To           string `json:"to"`
	TotalIncome  int64  `json:"totalIncome" amount:"currency"`
	TotalExpense int64  `json:"totalExpense" amount:"currency"`
	Net          int64  `json:"net" amount:"currency"`
}

// BSPrior is last year's balance sheet at the end of the same month.
type BSPrior struct {
	AsOf             string `json:"asOf"`
	TotalAssets      int64  `json:"totalAssets" amount:"currency"`
	TotalLiabilities int64  `json:"totalLiabilities" amount:"currency"`
	TotalEquity      int64  `json:"totalEquity" amount:"currency"`
	CurrentEarnings  int64  `json:"currentEarnings" amount:"currency"`
}

// priorType classifies a last-year account by this year's chart, falling
// back to the type the file recorded.
func priorType(a book.PriorYearAccount, types map[string]book.AccountType) book.AccountType {
	if t := Classify(a.Account, types); t != "" {
		return t
	}
	return a.Type
}

// withPrior sets each row's Prior from values (accounts in neither keep 0)
// and appends a row for each account only last year had, then puts the
// rows back in chart order.
func withPrior(rows []Balance, values map[string]int64, t book.AccountType, chart []book.Account) []Balance {
	zero := int64(0)
	seen := map[string]bool{}
	for i := range rows {
		seen[rows[i].Account] = true
		if v, ok := values[rows[i].Account]; ok {
			rows[i].Prior = &v
		} else {
			rows[i].Prior = &zero
		}
	}
	for account, v := range values {
		if !seen[account] && v != 0 {
			rows = append(rows, Balance{Account: account, Type: t, Prior: &v})
		}
	}
	OrderBalances(rows, chart)
	return rows
}

// ComparePL adds last year's figures for the same calendar months (from's
// month to to's, a year earlier) to a P/L's rows and returns their totals.
// Months are whole: the file keeps monthly totals.
func ComparePL(income, expenses *[]Balance, p *book.PriorYear, chart []book.Account, from, to time.Time) *PLPrior {
	first, last := from.AddDate(-1, 0, 0), to.AddDate(-1, 0, 0)
	firstMonth, lastMonth := first.Format("2006-01"), last.Format("2006-01")
	types := ChartTypes(chart)
	inc, exp := map[string]int64{}, map[string]int64{}
	out := &PLPrior{
		From: time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02"),
		To:   time.Date(last.Year(), last.Month()+1, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02"),
	}
	for _, a := range p.Accounts {
		var net int64
		for _, m := range a.Months {
			if m.Month >= firstMonth && m.Month <= lastMonth {
				net += m.Debit - m.Credit
			}
		}
		switch priorType(a, types) {
		case book.AccountIncome:
			inc[a.Account] = -net
			out.TotalIncome -= net
		case book.AccountExpense:
			exp[a.Account] = net
			out.TotalExpense += net
		}
	}
	*income = withPrior(*income, inc, book.AccountIncome, chart)
	*expenses = withPrior(*expenses, exp, book.AccountExpense, chart)
	out.Net = out.TotalIncome - out.TotalExpense
	return out
}

// CompareBS adds last year's balances at the end of asOf's month a year
// earlier to a balance sheet's rows and returns their totals.
func CompareBS(assets, liabilities, equity *[]Balance, p *book.PriorYear, chart []book.Account, asOf time.Time) *BSPrior {
	at := asOf.AddDate(-1, 0, 0)
	month := at.Format("2006-01")
	types := ChartTypes(chart)
	values := map[book.AccountType]map[string]int64{book.AccountAsset: {}, book.AccountLiability: {}, book.AccountEquity: {}}
	out := &BSPrior{AsOf: time.Date(at.Year(), at.Month()+1, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")}
	for _, a := range p.Accounts {
		balance := a.Opening.Debit - a.Opening.Credit
		var movement int64
		for _, m := range a.Months {
			if m.Month <= month {
				movement += m.Debit - m.Credit
			}
		}
		t := priorType(a, types)
		switch t {
		case book.AccountAsset:
			values[t][a.Account] = balance + movement
			out.TotalAssets += balance + movement
		case book.AccountLiability, book.AccountEquity:
			values[t][a.Account] = -(balance + movement)
			if t == book.AccountLiability {
				out.TotalLiabilities -= balance + movement
			} else {
				out.TotalEquity -= balance + movement
			}
		case book.AccountIncome, book.AccountExpense:
			out.CurrentEarnings -= movement
		}
	}
	*assets = withPrior(*assets, values[book.AccountAsset], book.AccountAsset, chart)
	*liabilities = withPrior(*liabilities, values[book.AccountLiability], book.AccountLiability, chart)
	*equity = withPrior(*equity, values[book.AccountEquity], book.AccountEquity, chart)
	return out
}

// OpeningDifference is where last year's figures (book.FilePriorYear) and
// this book's opening-balances entry disagree. Expected is what last year
// closed at, Actual what the entry carries, both debit − credit. Account
// is empty for equity, which ties as a total: the year's profit folds into
// one equity account, whichever the chart names.
type OpeningDifference struct {
	Account  string
	Expected int64
	Actual   int64
}

// PriorYearOpeningDifferences ties the prior-year file to the book's posted
// opening-balances entries (by tag). The file's closing balance of each
// asset and liability account (its opening plus every month) must be what
// the entry carries; equity plus the year's profit and the owner's
// accounts must be the entry's equity in total. Both are classified by this
// book's chart, the file's
// recorded type the fallback. A difference means one of them is stale or
// was edited: re-running `iris yearend` in last year's book rewrites both.
// Differences come in chart order, equity last.
func PriorYearOpeningDifferences(p book.PriorYear, journals []book.Journal, chart []book.Account) []OpeningDifference {
	types := ChartTypes(chart)
	// The owner's accounts close into the owner's capital (iris yearend
	// folds them), so they tie in the equity total. Counting them there on
	// both sides also accepts an opening entry that carried them, as older
	// releases wrote.
	owner := OwnerAccount(chart)
	expected, actual := map[string]int64{}, map[string]int64{}
	var expectedEquity, actualEquity int64
	for _, a := range p.Accounts {
		net := a.Opening.Debit - a.Opening.Credit
		for _, m := range a.Months {
			net += m.Debit - m.Credit
		}
		switch t := priorType(a, types); {
		case t == book.AccountEquity, t == book.AccountIncome, t == book.AccountExpense, owner(a.Account):
			expectedEquity += net
		default:
			expected[a.Account] += net
		}
	}
	for _, j := range journals {
		if j.Status != book.StatusPosted || !j.HasTag(book.TagOpeningBalance) {
			continue
		}
		for _, l := range j.Lines {
			if Classify(l.Account, types) == book.AccountEquity || owner(l.Account) {
				actualEquity += l.Debit - l.Credit
			} else {
				actual[l.Account] += l.Debit - l.Credit
			}
		}
	}
	var accounts []string
	for account := range expected {
		accounts = append(accounts, account)
	}
	for account := range actual {
		if _, ok := expected[account]; !ok {
			accounts = append(accounts, account)
		}
	}
	NewChartOrder(chart).Sort(accounts)
	var out []OpeningDifference
	for _, account := range accounts {
		if expected[account] != actual[account] {
			out = append(out, OpeningDifference{Account: account, Expected: expected[account], Actual: actual[account]})
		}
	}
	if expectedEquity != actualEquity {
		out = append(out, OpeningDifference{Expected: expectedEquity, Actual: actualEquity})
	}
	return out
}
