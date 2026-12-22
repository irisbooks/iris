package accounting

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/money"
)

// SumBy is the generic group-by aggregation over posted journal lines —
// the universal primitive behind jurisdiction-specific figure assembly
// (e.g. a JP 消費税申告 needs sums per 税区分 × 税率: group by
// `tax.category,tax.rate`). The engine owns the summing because it must
// be exact over thousands of lines; which groups a filing wants is the
// caller's (the LLM's) concern, so the keys are caller-chosen and the
// engine never names a jurisdiction concept.

// SumRow is one group: the key values (in the caller's group-by order)
// plus raw debit/credit totals, the debit-positive net, and how many
// lines contributed.
type SumRow struct {
	Keys   []string `json:"keys"`
	Debit  int64    `json:"debit" amount:"currency"`
	Credit int64    `json:"credit" amount:"currency"`
	Net    int64    `json:"net" amount:"currency"`
	Lines  int      `json:"lines"`
}

// SumStatement is a SumBy result. Rows are sorted by key tuple so output
// is stable across filesystem walk order; totals cover every included
// line, so they double as a completeness check against the trial balance.
type SumStatement struct {
	GroupBy     []string `json:"groupBy"`
	From        string   `json:"from,omitempty"`
	To          string   `json:"to,omitempty"`
	Rows        []SumRow `json:"rows"`
	TotalDebit  int64    `json:"totalDebit" amount:"currency"`
	TotalCredit int64    `json:"totalCredit" amount:"currency"`
	TotalNet    int64    `json:"totalNet" amount:"currency"`
	TotalLines  int      `json:"totalLines"`
	// Diagnostics say that the figures leave lines out: the amounts were too
	// large to add up.
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
}

// SumBy aggregates posted journal lines dated in [from, to] into one row per
// distinct key tuple. A zero from means from the first entry, as in every
// statement.
func SumBy(journals []book.Journal, keys []string, from, to time.Time, mode ...ReportMode) SumStatement {
	requireEnd("a sum", to)
	a := NewSumAccumulator(keys, from, to, mode...)
	for _, j := range journals {
		if err := a.Add(context.Background(), j, SumLimits{}); err != nil {
			a.st.Diagnostics = totalsDiagnostics(journals)
			break
		}
	}
	return a.Statement()
}

// SumLimits bounds server-side aggregation; zero fields are unbounded.
type SumLimits struct {
	Groups   int
	Lines    int
	KeyBytes int
}

type SumCapacityError struct {
	Resource string
	Limit    int
}

func (e *SumCapacityError) Error() string {
	return fmt.Sprintf("sum %s budget exceeded (%d)", e.Resource, e.Limit)
}

// SumAccumulator shares exactly the slice-based SumBy semantics while retaining
// only groups. Callers can discard each journal immediately after Add. It is
// a filter rather than a statement: a package's rule may leave either end
// open, so a zero from or to doesn't bound it.
type SumAccumulator struct {
	st       SumStatement
	groups   map[string]*SumRow
	from, to time.Time
	mode     []ReportMode
	keyBytes int
}

func NewSumAccumulator(keys []string, from, to time.Time, mode ...ReportMode) *SumAccumulator {
	a := &SumAccumulator{st: SumStatement{GroupBy: slices.Clone(keys), Rows: []SumRow{}},
		groups: map[string]*SumRow{}, from: from, to: to, mode: mode}
	if !from.IsZero() {
		a.st.From = from.Format("2006-01-02")
	}
	if !to.IsZero() {
		a.st.To = to.Format("2006-01-02")
	}
	return a
}

func (a *SumAccumulator) Add(ctx context.Context, j book.Journal, limits SumLimits) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !includeInReports(j.Status, a.mode...) || (!a.from.IsZero() && j.Date.Before(a.from)) || (!a.to.IsZero() && j.Date.After(a.to)) {
		return nil
	}
	for _, line := range j.Lines {
		if err := ctx.Err(); err != nil {
			return err
		}
		if limits.Lines > 0 && a.st.TotalLines >= limits.Lines {
			return &SumCapacityError{Resource: "lines", Limit: limits.Lines}
		}
		totalDebit, overDebit := money.Add(a.st.TotalDebit, line.Debit)
		totalCredit, overCredit := money.Add(a.st.TotalCredit, line.Credit)
		if overDebit != nil || overCredit != nil {
			return &TotalsError{FilePath: j.FilePath}
		}
		vals := make([]string, len(a.st.GroupBy))
		for i, k := range a.st.GroupBy {
			vals[i] = sumKeyValue(j, line, k)
		}
		// Length prefixes avoid collisions when authored values contain NUL.
		var key strings.Builder
		for _, v := range vals {
			fmt.Fprintf(&key, "%d:%s", len(v), v)
		}
		ck := key.String()
		r, ok := a.groups[ck]
		if !ok {
			if limits.Groups > 0 && len(a.groups) >= limits.Groups {
				return &SumCapacityError{Resource: "groups", Limit: limits.Groups}
			}
			if limits.KeyBytes > 0 && a.keyBytes+len(ck) > limits.KeyBytes {
				return &SumCapacityError{Resource: "key bytes", Limit: limits.KeyBytes}
			}
			a.keyBytes += len(ck)
			r = &SumRow{Keys: vals}
			a.groups[ck] = r
		}
		r.Debit += line.Debit
		r.Credit += line.Credit
		r.Lines++
		a.st.TotalDebit, a.st.TotalCredit = totalDebit, totalCredit
		a.st.TotalLines++
	}
	return nil
}

func (a *SumAccumulator) Statement() SumStatement {
	st := a.st
	st.Rows = make([]SumRow, 0, len(a.groups))
	for _, r := range a.groups {
		row := *r
		row.Net = row.Debit - row.Credit
		st.Rows = append(st.Rows, row)
	}
	sort.Slice(st.Rows, func(i, j int) bool {
		for k, v := range st.Rows[i].Keys {
			if v != st.Rows[j].Keys[k] {
				return v < st.Rows[j].Keys[k]
			}
		}
		return false
	})
	st.TotalNet = st.TotalDebit - st.TotalCredit
	return st
}

// sumKeyValue resolves one group-by key for a line. The universal names
// win; anything else is a (dotted) lookup into the line's opaque Extra
// map, so concern fields like `tax.category` group without the engine
// modeling them. A missing or non-scalar value yields "" — the line still
// aggregates, so e.g. unclassified lines surface as an explicit empty
// bucket instead of silently disappearing.
func sumKeyValue(j book.Journal, line book.JournalLine, key string) string {
	switch key {
	case "account":
		return line.Account
	case "unit":
		return line.Unit
	case "payee":
		return j.Payee
	case "month":
		return j.Date.Format("2006-01")
	}
	return extraScalar(line.Extra, key)
}

// extraScalar walks a dotted path through nested map[string]any (the
// shape yaml.v3 gives Extra) and stringifies the scalar at the end.
// Maps, slices, and nils are not scalars — they yield "".
func extraScalar(extra map[string]any, path string) string {
	var cur any = extra
	for _, seg := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur, ok = m[seg]
		if !ok {
			return ""
		}
	}
	switch cur.(type) {
	case map[string]any, []any, nil:
		return ""
	}
	return fmt.Sprintf("%v", cur)
}
