package accounting

import (
	"sort"

	"github.com/irisbooks/iris/book"
)

// ChartRow is one account as the Chart of Accounts screens list it, in the
// chart's own order: what the chart says, and the section the statements place
// it in. iris view and the cloud server both answer GET …/accounts with these
// rows, so the screen reads the same either way.
type ChartRow struct {
	Path        string `json:"path"`
	Code        string `json:"code,omitempty"`
	Type        string `json:"type"`
	Contra      string `json:"contra,omitempty"`
	Description string `json:"description,omitempty"`
	Closed      string `json:"closed,omitempty"` // YYYY-MM-DD
	Section     string `json:"section,omitempty"`
	// StatementSection is where the statements place it: its own section,
	// else its contra target's or nearest listed parent's.
	StatementSection string `json:"statementSection,omitempty"`
	Cash             bool   `json:"cash,omitzero"`
	CashFlow         string `json:"cashFlow,omitempty"`
	// Owner marks the owner's own drawings and contributions, which Net Worth
	// leaves out; RetainedEarnings, the account year-end closes the year's
	// profit into.
	Owner            bool `json:"owner,omitzero"`
	RetainedEarnings bool `json:"retainedEarnings,omitzero"`
	// Unlisted marks an account the book's journals use that the chart
	// doesn't list (strict_accounts: false): its type, statement section and
	// owner mark are the ones the statements give it, from its nearest
	// listed parent or its prefix.
	Unlisted bool `json:"unlisted,omitzero"`
}

// ChartRows lists chart in its own order. sectioned says the statements group
// by section; a chart that sets none keeps the plain statements, where a
// missing section changes nothing.
func ChartRows(chart []book.Account) (rows []ChartRow, sectioned bool) {
	rows = make([]ChartRow, 0, len(chart))
	for _, a := range chart {
		row := ChartRow{Path: a.Path, Code: a.Code, Type: string(a.Type), Contra: a.Contra, Description: a.Description,
			Section: string(a.Section), StatementSection: string(SectionOf(a.Path, chart)), Cash: a.Cash, CashFlow: string(a.CashFlow),
			Owner: a.Owner, RetainedEarnings: a.RetainedEarnings}
		if !a.Closed.IsZero() {
			row.Closed = a.Closed.Format("2006-01-02")
		}
		rows = append(rows, row)
	}
	return rows, ChartHasSections(chart)
}

// ChartRowsWithUnlisted is ChartRows with the accounts of used that the chart
// doesn't list, as a book with strict_accounts: false may use them
// (UnlistedAccount), marked Unlisted. Every row is in chart order, an unlisted
// account beside its closest listed relatives (ChartOrder). An account with
// no recognized prefix, which no book may use, is left out.
func ChartRowsWithUnlisted(chart []book.Account, used []string) (rows []ChartRow, sectioned bool) {
	rows, sectioned = ChartRows(chart)
	known := map[string]bool{}
	for _, a := range chart {
		known[a.Path] = true
	}
	types := ChartTypes(chart)
	x := newSectionIndex(chart)
	added := false
	for _, path := range used {
		if known[path] || ClassifyByPrefix(path) == "" {
			continue
		}
		known[path] = true
		added = true
		rows = append(rows, ChartRow{Path: path, Type: string(Classify(path, types)), StatementSection: string(x.of(path)), Owner: x.owner(path), Unlisted: true})
	}
	if added {
		order := NewChartOrder(chart)
		keys := make(map[string]orderKey, len(rows))
		for _, r := range rows {
			keys[r.Path] = order.key(r.Path)
		}
		sort.SliceStable(rows, func(i, j int) bool { return keys[rows[i].Path].less(keys[rows[j].Path]) })
	}
	return rows, sectioned
}
