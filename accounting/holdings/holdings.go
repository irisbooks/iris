// Package holdings adapts ordinary Book facts to reusable inventory arithmetic.
// Regional eligibility and method choices belong to the selected Overlay.
package holdings

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/inventory"
	"github.com/irisbooks/iris/accounting/positions"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/bykey"
	"github.com/irisbooks/iris/jsonx"
	"github.com/irisbooks/iris/money"
)

const Version = 1

type Policy struct {
	ID           string   `json:"id" yaml:"-"`
	Source       string   `json:"source" yaml:"-"`
	Method       string   `json:"method" yaml:"method"`
	RoundUp      bool     `json:"round_up" yaml:"round_up"`
	PoolAccounts bool     `json:"pool_accounts" yaml:"pool_accounts"`
	Accounts     []string `json:"accounts" yaml:"accounts"`
	Commodities  []string `json:"commodities" yaml:"commodities"`
	// Facts are retained layer-owned interpretation inputs, never executed here.
	Facts map[string]any `json:"facts" yaml:"facts"`
	// Continues lists opening labels written by other releases of this same
	// package policy that the Overlay layer has checked against the Book's
	// retained package copies. A release keeps an earlier release's results
	// (the overlays repository's release rule, which iris relies on), so their
	// carried state continues; the label stays as provenance.
	Continues []string `json:"-" yaml:"-"`
}

// Label is the allocation_policy value openings carry: the exact package pin
// that calculated them and the qualified policy ID.
func (p Policy) Label() string { return p.Source + "#" + p.ID }

// SplitLabel separates an allocation_policy label into its package pin and
// qualified policy ID.
func SplitLabel(label string) (pin, policy string, ok bool) {
	pin, policy, ok = strings.Cut(label, "#")
	return pin, policy, ok && pin != "" && policy != ""
}

// SameCalculation reports whether two labels name the same package policy,
// whatever release wrote them. Comparing carried openings with it ignores
// the provenance version, which never changes the calculation.
func SameCalculation(a, b string) bool {
	if a == b {
		return true
	}
	ap, aid, aok := SplitLabel(a)
	bp, bid, bok := SplitLabel(b)
	if !aok || !bok || aid != bid {
		return false
	}
	apkg, _, _ := strings.Cut(ap, "@")
	bpkg, _, _ := strings.Cut(bp, "@")
	return apkg == bpkg
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func (p Policy) Matches(line book.JournalLine) bool {
	return line.Unit != "" && contains(p.Accounts, line.Account) && (len(p.Commodities) == 0 || contains(p.Commodities, line.Unit))
}

func (p Policy) Validate(cfg book.Config) error {
	if p.ID == "" || p.Source == "" || p.Method != "unit-average" && p.Method != "moving-average" || len(p.Accounts) == 0 || len(p.Accounts) > 64 || len(p.Commodities) == 0 || len(p.Commodities) > 64 {
		return fmt.Errorf("inventory policy requires identity, method, accounts and commodities")
	}
	seen := map[string]bool{}
	for _, account := range p.Accounts {
		if strings.TrimSpace(account) == "" || seen[account] {
			return fmt.Errorf("inventory policy account selections overlap or are empty: %s", account)
		}
		seen[account] = true
	}
	seen = map[string]bool{}
	for _, unit := range p.Commodities {
		if _, ok := cfg.UnitTable().Lookup(unit); !ok || seen[unit] {
			return fmt.Errorf("inventory commodity is undeclared or duplicated: %s", unit)
		}
		seen[unit] = true
	}
	return nil
}

type Position struct {
	inventory.Holding
	Unit string
}

type Disposal struct {
	Path, Date         string
	Cost, RecordedCost int64
}

type Statement struct {
	Policy       Policy
	InputsSHA256 string
	Positions    []Position
	Disposals    []Disposal
	Openings     []book.InventoryOpening
}

func power(scale int) (int64, error) {
	if scale < 0 || scale > 8 {
		return 0, fmt.Errorf("unsupported amount/unit precision %d", scale)
	}
	n := int64(1)
	for range scale {
		n *= 10
	}
	return n, nil
}

// Calculate replays quantities, carrying values and an explicitly selected
// allocation recurrence without changing postings or classifying taxable income.
// The full fiscal-year prefix is replayed before filtering disposal output.
func Calculate(cfg book.Config, journals []book.Journal, p Policy, from, to time.Time) (Statement, error) {
	out := Statement{Policy: p, Positions: []Position{}, Disposals: []Disposal{}, Openings: []book.InventoryOpening{}}
	if err := p.Validate(cfg); err != nil {
		return out, err
	}
	start, end := book.FiscalYearRange(cfg.FiscalYear, cfg.FiscalStartMonth)
	if cfg.FiscalYear == 0 || from.Before(start) || !to.Before(end) || to.Before(from) {
		return out, fmt.Errorf("inventory period must be within the Book fiscal year")
	}
	byUnit := map[string][]inventory.Movement{}
	openings := map[string][]inventory.Holding{}
	// A revalued holding carries another amount than it cost, so its unit's
	// remaining acquisition cost is followed separately.
	acquired, revalued := map[string][]inventory.Holding{}, map[string]bool{}
	seenOpen := map[string]bool{}
	for _, o := range cfg.OpeningInventory {
		if !p.Matches(book.JournalLine{Account: o.Account, Unit: o.Unit}) {
			continue
		}
		key := o.Account + "\x00" + o.Unit
		if seenOpen[key] || o.AcquisitionCostMinor == nil || o.CarryingValueMinor == nil {
			return out, fmt.Errorf("missing or duplicate documented inventory opening %s/%s", o.Account, o.Unit)
		}
		seenOpen[key] = true
		basis := o.AllocationCostMinor
		if basis == nil {
			if p.Method != "moving-average" || o.Method != "moving-average" {
				return out, fmt.Errorf("opening %s/%s requires explicit allocation_cost_minor and allocation_policy", o.Account, o.Unit)
			}
			basis = o.AcquisitionCostMinor
		} else if o.AllocationPolicy != p.Label() && !contains(p.Continues, o.AllocationPolicy) {
			return out, fmt.Errorf("opening allocation policy differs from %s: %s/%s was calculated by %s, which is not a release of this policy retained in this Book", p.ID, o.Account, o.Unit, o.AllocationPolicy)
		}
		openings[o.Unit] = append(openings[o.Unit], inventory.Holding{Account: o.Account, Quantity: o.Quantity, Basis: *basis, Carrying: *o.CarryingValueMinor})
		acquired[o.Unit] = append(acquired[o.Unit], inventory.Holding{Account: o.Account, Quantity: o.Quantity, Basis: *o.AcquisitionCostMinor, Carrying: *o.CarryingValueMinor})
		revalued[o.Unit] = revalued[o.Unit] || *o.AcquisitionCostMinor != *o.CarryingValueMinor
	}
	ordered := positions.Ordered(journals)
	byPath := map[string]book.Journal{}
	var inputs []book.Journal
	sequence := 0
	for _, j := range ordered {
		if j.Status != book.StatusPosted || j.Date.After(to) {
			continue
		}
		if j.Date.Before(start) {
			return out, fmt.Errorf("%s: source outside fiscal year", j.FilePath)
		}
		if j.FilePath == "" {
			return out, fmt.Errorf("inventory source path is required")
		}
		if _, exists := byPath[j.FilePath]; exists {
			return out, fmt.Errorf("duplicate inventory source %s", j.FilePath)
		}
		byPath[j.FilePath] = j
		if issues := accounting.ValidateJournal(j, nil); len(issues) != 0 {
			return out, issues[0]
		}
		relevant := false
		for i, l := range j.Lines {
			if !p.Matches(l) {
				continue
			}
			relevant = true
			if j.HasTag(book.TagOpeningBalance) {
				if !seenOpen[l.Account+"\x00"+l.Unit] {
					return out, fmt.Errorf("%s: opening holding has no documented basis", j.FilePath)
				}
				continue
			}
			_, ok := cfg.UnitTable().Lookup(l.Unit)
			if !ok {
				return out, fmt.Errorf("%s: unsupported inventory unit precision", j.FilePath)
			}
			sequence++
			m := inventory.Movement{Source: positions.Source(j.FilePath, i), Account: l.Account, Date: j.Date.Time, Sequence: sequence, Acquire: positions.Acquires(l), Quantity: l.Quantity, Amount: l.Credit}
			if m.Acquire {
				m.Amount = l.Debit
			}
			if raw, exists := l.Extra["inventory"]; exists {
				meta, ok := raw.(map[string]any)
				if !ok {
					return out, fmt.Errorf("%s: line.inventory must be a map", j.FilePath)
				}
				if transfer, exists := meta["transfer"]; exists {
					id, ok := transfer.(string)
					if !ok || id == "" {
						return out, fmt.Errorf("invalid inventory transfer")
					}
					m.Transfer = j.FilePath + "#" + id
				}
			}
			byUnit[l.Unit] = append(byUnit[l.Unit], m)
		}
		if relevant {
			inputs = append(inputs, j)
		}
	}
	carried, err := positions.CarriedIn(cfg, inputs, func(k positions.Key) bool {
		return p.Matches(book.JournalLine{Account: k.Account, Unit: k.Unit})
	})
	if err != nil {
		return out, err
	}
	for unit, rows := range bykey.All(openings) {
		for _, h := range rows {
			if line, found := carried[positions.Key{Account: h.Account, Unit: unit}]; found && (line.Quantity != h.Quantity || line.Amount != h.Carrying) {
				return out, fmt.Errorf("%s/%s: opening journal and documented basis disagree", h.Account, unit)
			}
		}
	}
	// Saved results record this hash, so its inputs keep the order they were
	// first hashed in: date, then file name, openings included.
	sort.SliceStable(inputs, func(i, j int) bool {
		if !inputs[i].Date.Equal(inputs[j].Date.Time) {
			return inputs[i].Date.Before(inputs[j].Date.Time)
		}
		return inputs[i].FilePath < inputs[j].FilePath
	})
	// Typed inputs include valuation facts and attachment references. Original
	// statements remain ordinary Book attachments.
	hashInput, err := jsonx.Marshal(struct {
		Policy  Policy
		Scope   any
		Opening []book.InventoryOpening
		Sources []book.Journal
	}{p, calculationScope(cfg), cfg.OpeningInventory, inputs})
	if err != nil {
		return out, err
	}
	hash := sha256.Sum256(hashInput)
	out.InputsSHA256 = hex.EncodeToString(hash[:])
	units := map[string]bool{}
	for unit := range byUnit {
		units[unit] = true
	}
	for unit := range openings {
		units[unit] = true
	}
	disposed := map[string]*Disposal{}
	for unit := range bykey.All(units) {
		u, _ := cfg.UnitTable().Lookup(unit)
		quantum, err := power(u.Scale)
		if err != nil {
			return out, err
		}
		r, err := inventory.ReplayBasis(byUnit[unit], openings[unit], inventory.BasisPolicy{Method: p.Method, RoundUp: p.RoundUp, PoolAccounts: p.PoolAccounts, UnitQuantity: quantum})
		if err != nil {
			return out, fmt.Errorf("%s/%s: %w", p.ID, unit, err)
		}
		costs := map[string]int64{}
		if revalued[unit] {
			a, err := inventory.ReplayBasis(byUnit[unit], acquired[unit], inventory.BasisPolicy{Method: string(inventory.MovingAverage), UnitQuantity: quantum})
			if err != nil {
				return out, fmt.Errorf("%s/%s: %w", p.ID, unit, err)
			}
			for _, h := range a.Holdings {
				costs[h.Account] = h.Basis
			}
		}
		for _, h := range r.Holdings {
			out.Positions = append(out.Positions, Position{Holding: h, Unit: unit})
			cost, carrying, basis := h.Carrying, h.Carrying, h.Basis
			if revalued[unit] {
				cost = costs[h.Account]
			}
			out.Openings = append(out.Openings, book.InventoryOpening{Account: h.Account, Unit: unit, Method: "moving-average", Quantity: h.Quantity, AcquisitionCostMinor: &cost, CarryingValueMinor: &carrying, AllocationCostMinor: &basis, AllocationPolicy: p.Label()})
		}
		for _, d := range r.Disposals {
			path := d.Source[:strings.LastIndex(d.Source, "#line/")]
			j := byPath[path]
			if j.Date.Before(from) {
				continue
			}
			row := disposed[path]
			if row == nil {
				row = &Disposal{Path: path, Date: j.Date.Format("2006-01-02")}
				disposed[path] = row
			}
			if row.Cost, err = money.Add(row.Cost, d.Cost); err != nil {
				return out, err
			}
			if row.RecordedCost, err = money.Add(row.RecordedCost, d.RecordedCost); err != nil {
				return out, err
			}
		}
	}
	for _, row := range disposed {
		out.Disposals = append(out.Disposals, *row)
	}
	sort.Slice(out.Positions, func(i, j int) bool {
		a, b := out.Positions[i], out.Positions[j]
		if a.Account != b.Account {
			return a.Account < b.Account
		}
		return a.Unit < b.Unit
	})
	sort.Slice(out.Openings, func(i, j int) bool {
		a, b := out.Openings[i], out.Openings[j]
		if a.Account != b.Account {
			return a.Account < b.Account
		}
		return a.Unit < b.Unit
	})
	sort.Slice(out.Disposals, func(i, j int) bool {
		if out.Disposals[i].Date != out.Disposals[j].Date {
			return out.Disposals[i].Date < out.Disposals[j].Date
		}
		return out.Disposals[i].Path < out.Disposals[j].Path
	})
	return out, nil
}

func calculationScope(cfg book.Config) any {
	return struct {
		Currency                            string
		Scale, FiscalYear, FiscalStartMonth int
		Units                               []book.UnitDef
	}{cfg.Currency, cfg.Scale, cfg.FiscalYear, cfg.FiscalStartMonth, cfg.Units}
}

func (s Statement) Figures() map[string]any {
	positions := []any{}
	disposals := []any{}
	for _, p := range s.Positions {
		positions = append(positions, map[string]any{"account": p.Account, "unit": p.Unit, "quantity": p.Quantity, "basis": p.Basis, "carrying": p.Carrying})
	}
	for _, d := range s.Disposals {
		disposals = append(disposals, map[string]any{"source": d.Path, "date": d.Date, "basis": d.Cost, "recorded_cost": d.RecordedCost})
	}
	return map[string]any{"primitive_version": int64(Version), "policy": s.Policy.ID, "policy_source": s.Policy.Source, "method": s.Policy.Method, "inputs_sha256": s.InputsSHA256, "positions": positions, "disposals": disposals, "policy_facts": s.Policy.Facts}
}
