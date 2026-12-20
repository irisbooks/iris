package accounting

import (
	"sort"
	"strings"

	"github.com/irisbooks/iris/book"
)

// ChartOrder puts account paths in the order a report shows them: the
// order the chart lists its accounts, as on a paper book (cash first,
// current before non-current). Every report that emits account rows uses
// it, locally and on the server, so the lenses agree by construction.
//
// An account the chart doesn't list goes next to its closest relatives in
// the chart:
//   - before the first listed account beneath it, when it is the parent of
//     listed accounts (it reads as their heading);
//   - otherwise after the last listed account that shares its longest
//     leading path, so `Assets:Commodities:SP500` follows
//     `Assets:Commodities` (and that account's listed sub-accounts), and
//     `資産:暗号資産` ends the 資産 accounts;
//   - after every listed account when it shares no leading segment.
//
// A contra account (book.Account.Contra) follows what it is deducted from,
// wherever the chart lists it: right after the account it names and that
// account's sub-accounts, or at the end of the group it names.
//
// Accounts placed at the same spot sort segment by segment, which keeps a
// parent directly above its own sub-accounts.
type ChartOrder struct {
	pos    map[string]int    // listed account → its position in the chart
	first  map[string]int    // proper ancestor of listed accounts → first position beneath it
	last   map[string]int    // leading path of a listed account (itself included) → last position sharing it
	contra map[string]string // contra account → the path it is deducted from
	n      int
}

// NewChartOrder indexes the chart's accounts in the order they are listed.
// A path listed twice keeps its first position. A nil chart orders every
// account segment by segment.
func NewChartOrder(chart []book.Account) ChartOrder {
	o := ChartOrder{
		pos:    make(map[string]int, len(chart)),
		first:  map[string]int{},
		last:   map[string]int{},
		contra: map[string]string{},
	}
	for _, a := range chart {
		if a.Path == "" {
			continue
		}
		if _, dup := o.pos[a.Path]; dup {
			continue
		}
		if a.Contra != "" {
			o.contra[a.Path] = a.Contra
		}
		p := o.n
		o.n++
		o.pos[a.Path] = p
		segs := strings.Split(a.Path, ":")
		for k := 1; k <= len(segs); k++ {
			lead := strings.Join(segs[:k], ":")
			if k < len(segs) {
				if _, ok := o.first[lead]; !ok {
					o.first[lead] = p
				}
			}
			o.last[lead] = p
		}
	}
	return o
}

// orderKey ranks one path: its anchor position, then before (-1), at (0)
// or after (+1) the listed account there, then its segments.
type orderKey struct {
	anchor int
	tier   int
	segs   []string
}

func (o ChartOrder) key(path string) orderKey {
	segs := strings.Split(path, ":")
	if target, ok := o.contra[path]; ok {
		if p, ok := o.last[target]; ok {
			return orderKey{anchor: p, tier: 1, segs: segs}
		}
	}
	if p, ok := o.pos[path]; ok {
		return orderKey{anchor: p, segs: segs}
	}
	if p, ok := o.first[path]; ok {
		return orderKey{anchor: p, tier: -1, segs: segs}
	}
	for k := len(segs) - 1; k >= 1; k-- {
		if p, ok := o.last[strings.Join(segs[:k], ":")]; ok {
			return orderKey{anchor: p, tier: 1, segs: segs}
		}
	}
	return orderKey{anchor: o.n, tier: 1, segs: segs}
}

func (k orderKey) less(m orderKey) bool {
	if k.anchor != m.anchor {
		return k.anchor < m.anchor
	}
	if k.tier != m.tier {
		return k.tier < m.tier
	}
	for i := 0; i < len(k.segs) && i < len(m.segs); i++ {
		if k.segs[i] != m.segs[i] {
			return k.segs[i] < m.segs[i]
		}
	}
	return len(k.segs) < len(m.segs)
}

// Less reports whether account a comes before account b.
func (o ChartOrder) Less(a, b string) bool { return o.key(a).less(o.key(b)) }

// Sort puts paths in chart order, in place.
func (o ChartOrder) Sort(paths []string) {
	keys := make(map[string]orderKey, len(paths))
	for _, p := range paths {
		keys[p] = o.key(p)
	}
	sort.SliceStable(paths, func(i, j int) bool { return keys[paths[i]].less(keys[paths[j]]) })
}

// OrderBalances puts report rows in chart order and fills each row's Code,
// Contra and Section from the chart, in place. The server calls it on rows SQL fetched; the
// builders here call it on rows they aggregated.
func OrderBalances(rows []Balance, chart []book.Account) {
	o := NewChartOrder(chart)
	listed := chartAccounts(chart)
	sections := sectionIndex(listed)
	keys := make([]orderKey, len(rows))
	for i := range rows {
		keys[i] = o.key(rows[i].Account)
		a := listed[rows[i].Account]
		rows[i].Code, rows[i].Contra, rows[i].Section = a.Code, a.Contra, sections.of(rows[i].Account)
	}
	idx := make([]int, len(rows))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(i, j int) bool { return keys[idx[i]].less(keys[idx[j]]) })
	sorted := make([]Balance, len(rows))
	for i, k := range idx {
		sorted[i] = rows[k]
	}
	copy(rows, sorted)
}

// chartAccounts indexes the chart by path; a path listed twice keeps its
// first entry.
func chartAccounts(chart []book.Account) map[string]book.Account {
	out := make(map[string]book.Account, len(chart))
	for _, a := range chart {
		if _, seen := out[a.Path]; !seen {
			out[a.Path] = a
		}
	}
	return out
}

// ChartTypes maps each listed account to its declared type, the form
// Classify reads. A path listed twice keeps its first type, like
// ChartOrder keeps its first position.
func ChartTypes(chart []book.Account) map[string]book.AccountType {
	if chart == nil {
		return nil
	}
	out := make(map[string]book.AccountType, len(chart))
	for _, a := range chart {
		if a.Path == "" {
			continue
		}
		if _, seen := out[a.Path]; !seen {
			out[a.Path] = a.Type
		}
	}
	return out
}
