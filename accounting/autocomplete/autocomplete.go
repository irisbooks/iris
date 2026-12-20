// Package autocomplete supplies pure journal-completion primitives. Overlays
// choose policy; callers own snapshots, previews and writes.
package autocomplete

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/holdings"
	"github.com/irisbooks/iris/accounting/inventory"
	"github.com/irisbooks/iris/analytics"
	"github.com/irisbooks/iris/book"
)

const Version = 1

// Reasons balancing can't fill an entry that a person fixes by editing it.
// Hosts match them with errors.Is to say so in the person's language.
var (
	ErrSeveralMissing    = errors.New("balancing requires exactly one missing money amount")
	ErrQuantityMissing   = errors.New("a line with a quantity needs its amount recorded; balancing fills only money amounts")
	ErrUnbalanced        = errors.New("recorded amounts do not balance; autocomplete does not overwrite them")
	ErrZeroMissing       = errors.New("the recorded amounts already balance, so the missing amount would be zero")
	ErrWrongSide         = errors.New("missing amount is on the wrong debit/credit side")
	ErrOutsideFiscalYear = errors.New("journal date is outside the book's fiscal year")
)

type Input struct {
	Config          book.Config
	Chart           book.ChartOfAccounts
	Journal         book.Journal
	Journals        []book.Journal
	InventoryPolicy *holdings.Policy
}

type Allocation struct {
	Line     int
	Account  string
	Unit     string
	Method   inventory.Method
	Cost     int64
	Quantity int64
	Lots     []inventory.Allocation
}

type Result struct {
	Journal     book.Journal
	Allocations []Allocation
	// Balanced holds the line whose amount is the remainder that balances the
	// entry, when a primitive filled one. Every primitive ends by balancing.
	Balanced []int
	// Reasons says, by line and language, why a proposal set a figure, when the
	// proposal says.
	Reasons map[int]map[string]string
}

// Call is the versioned native primitive boundary used by overlay completions.
func Call(name string, in Input, params map[string]any) (Result, error) {
	if in.Journal.Date.IsZero() || in.Config.FiscalYear == 0 {
		return Result{}, fmt.Errorf("journal date and book fiscal_year are required")
	}
	start, end := book.FiscalYearRange(in.Config.FiscalYear, in.Config.FiscalStartMonth)
	if in.Journal.Date.Before(start) || !in.Journal.Date.Before(end) {
		return Result{}, ErrOutsideFiscalYear
	}
	chart, err := accounting.NewChart(in.Chart)
	if err != nil {
		return Result{}, err
	}
	policy := make(map[string]any, len(params))
	for k, v := range params {
		policy[k] = v
	}
	var result Result
	switch name {
	case "balance":
		if len(params) != 0 {
			return result, fmt.Errorf("balance takes no parameters")
		}
		result.Journal, result.Balanced, err = balance(in.Journal)
	case "inventory":
		result, err = completeInventory(in, policy)
	case "postings":
		result, err = completePostings(in, policy)
	case "inventory-policy":
		result, err = completePolicyInventory(in, policy)
	default:
		return result, fmt.Errorf("unknown journal completion primitive %q", name)
	}
	if err != nil {
		return Result{}, err
	}
	if !in.Config.StrictAccountsEnabled() {
		chart = nil
	}
	if issues := accounting.ValidateJournal(result.Journal, chart); len(issues) > 0 {
		return Result{}, issues[0]
	}
	return result, nil
}

func add(a, b int64) (int64, error) {
	if b > 0 && a > math.MaxInt64-b || b < 0 && a < math.MinInt64-b {
		return 0, fmt.Errorf("journal amount overflow")
	}
	return a + b, nil
}

func imbalance(j book.Journal) (int64, error) {
	var debit, credit int64
	for _, l := range j.Lines {
		if l.Debit < 0 || l.Credit < 0 || l.Debit > 0 && l.Credit > 0 {
			return 0, fmt.Errorf("journal amounts must be nonnegative and use one side")
		}
		var err error
		debit, err = add(debit, l.Debit)
		if err != nil {
			return 0, err
		}
		credit, err = add(credit, l.Credit)
		if err != nil {
			return 0, err
		}
	}
	return debit - credit, nil
}

func fill(l *book.JournalLine, total int64) error {
	if total == 0 {
		return ErrZeroMissing
	}
	if total == math.MinInt64 {
		return fmt.Errorf("missing amount has no representable balancing value")
	}
	side, amount := book.SideCredit, total
	if total < 0 {
		side, amount = book.SideDebit, -total
	}
	if l.Side != "" && l.Side != side {
		return ErrWrongSide
	}
	l.Side = side
	if side == book.SideDebit {
		l.Debit = amount
	} else {
		l.Credit = amount
	}
	return nil
}

// balance fills the one missing amount with what balances the entry, and says
// which line that was.
func balance(j book.Journal) (book.Journal, []int, error) {
	j.Lines = append([]book.JournalLine(nil), j.Lines...)
	missing := -1
	for i, l := range j.Lines {
		if l.Debit == 0 && l.Credit == 0 {
			if l.Unit != "" {
				return j, nil, ErrQuantityMissing
			}
			if missing != -1 {
				return j, nil, ErrSeveralMissing
			}
			missing = i
		}
	}
	total, err := imbalance(j)
	if err != nil {
		return j, nil, err
	}
	if missing < 0 {
		if total != 0 {
			err = ErrUnbalanced
		}
		return j, nil, err
	}
	return j, []int{missing}, fill(&j.Lines[missing], total)
}

func completeInventory(in Input, params map[string]any) (Result, error) {
	out := Result{Journal: in.Journal}
	out.Journal.Lines = append([]book.JournalLine(nil), in.Journal.Lines...)
	for key := range params {
		if key != "method" && key != "gain_account" && key != "accounts" && key != "commodity" {
			return out, fmt.Errorf("unknown inventory parameter %q", key)
		}
	}
	for _, key := range []string{"method", "gain_account", "commodity"} {
		if v := params[key]; v != nil {
			if _, ok := v.(string); !ok {
				return out, fmt.Errorf("inventory %s must be a string", key)
			}
		}
	}
	gain, _ := params["gain_account"].(string)
	commodity, _ := params["commodity"].(string)
	types := map[string]book.AccountType{}
	for _, a := range in.Chart.Accounts {
		types[a.Path] = a.Type
	}
	accounts, _ := params["accounts"].(map[string]any)
	if params["accounts"] != nil && accounts == nil {
		return out, fmt.Errorf("inventory accounts must be a mapping")
	}
	exact, _ := accounts["exact"].([]any)
	for key, value := range accounts {
		if key != "exact" || value != nil && exact == nil {
			return out, fmt.Errorf("inventory accounts supports an exact list of account references")
		}
	}
	for _, account := range exact {
		if s, ok := account.(string); !ok || s == "" {
			return out, fmt.Errorf("inventory exact accounts must be nonempty strings")
		}
	}
	selected := func(l book.JournalLine) bool {
		if l.Unit == "" || commodity != "" && l.Unit != commodity {
			return false
		}
		if len(exact) == 0 {
			return accounting.Classify(l.Account, types) == book.AccountAsset
		}
		for _, a := range exact {
			if a == l.Account {
				return true
			}
		}
		return false
	}
	type key struct{ account, unit string }
	wanted := map[key]bool{}
	for _, l := range in.Journal.Lines {
		if selected(l) {
			if l.Account == gain {
				return out, fmt.Errorf("inventory and gain accounts must differ")
			}
			wanted[key{l.Account, l.Unit}] = true
		}
		if l.Debit == 0 && l.Credit == 0 && !selected(l) && (gain == "" || l.Account != gain || l.Unit != "") {
			return out, fmt.Errorf("settlement and fee amounts must be recorded; only inventory cost and the configured gain amount can be completed")
		}
	}
	if len(wanted) == 0 {
		return out, fmt.Errorf("no inventory holdings match the completion policy")
	}
	cfg := in.Config
	if cfg.BookID == "" {
		cfg.BookID = "autocomplete"
	}
	cfg.Extra = map[string]any{"inventory": map[string]any{"params": params}}
	cfg.OpeningInventory = nil
	for _, o := range in.Config.OpeningInventory {
		if wanted[key{o.Account, o.Unit}] {
			cfg.OpeningInventory = append(cfg.OpeningInventory, o)
		}
	}
	var history []book.Journal
	for _, j := range in.Journals {
		if j.Status != book.StatusPosted || j.FilePath == in.Journal.FilePath || j.Date.After(in.Journal.Date.Time) || j.Date.Equal(in.Journal.Date.Time) && j.FilePath > in.Journal.FilePath && !j.HasTag(book.TagOpeningBalance) {
			continue
		}
		lines := []book.JournalLine{}
		for i, l := range j.Lines {
			if !wanted[key{l.Account, l.Unit}] {
				continue
			}
			if l.Lot == "" && l.Debit > 0 {
				l.Lot = fmt.Sprintf("%d/%s/%d", cfg.FiscalYear, j.FilePath, i)
			}
			lines = append(lines, l)
		}
		if len(lines) > 0 {
			j.Lines = lines
			history = append(history, j)
		}
	}
	data, err := analytics.Compile(analytics.Input{Books: []analytics.Book{{Config: cfg, Chart: in.Chart, Journals: history}}, Currency: cfg.Currency, Scale: cfg.Scale, GeneratedAt: in.Journal.Date.Time})
	if err != nil {
		return out, err
	}
	states, methods := map[key]inventory.State{}, map[key]inventory.Method{}
	for _, o := range data.Openings[cfg.BookID] {
		k := key{o.Account, o.Unit}
		if o.AcquisitionCostMinor == nil {
			return out, fmt.Errorf("%s/%s: opening acquisition basis is unavailable", o.Account, o.Unit)
		}
		methods[k] = inventory.Method(o.Method)
		state := inventory.State{}
		if methods[k] == inventory.MovingAverage {
			state.Pool = &inventory.Pool{Quantity: o.Quantity, Cost: *o.AcquisitionCostMinor}
		} else {
			for i, l := range o.Lots {
				state.Lots = append(state.Lots, inventory.Lot{ID: l.ID, AcquiredAt: l.Date.Time, Sequence: i, Quantity: l.Quantity, Cost: l.CostMinor})
			}
		}
		states[k] = state
	}
	for i, l := range out.Journal.Lines {
		k := key{l.Account, l.Unit}
		if !wanted[k] {
			continue
		}
		method := methods[k]
		if method == "" {
			value, _ := params["method"].(string)
			if value == "" {
				for _, o := range cfg.OpeningInventory {
					if o.Account == k.account && o.Unit == k.unit {
						value = o.Method
					}
				}
			}
			method = inventory.EffectiveMethod(inventory.Method(value))
		}
		trade := inventory.Trade{Source: fmt.Sprintf("%d/%s/%d", cfg.FiscalYear, in.Journal.FilePath, i), Date: in.Journal.Date.Time, Sequence: i, Quantity: l.Quantity, Buy: l.Side == book.SideDebit, Amount: l.Debit, Lot: l.Lot}
		if trade.Buy && trade.Amount == 0 {
			return out, fmt.Errorf("lines[%d]: acquisition amount must be recorded", i)
		}
		if !trade.Buy {
			trade.Amount = 0
			if l.Side != book.SideCredit {
				return out, fmt.Errorf("lines[%d]: inventory direction must be explicit", i)
			}
			if method == inventory.Specific {
				trade.Specific = []inventory.Portion{{Lot: l.Lot, Quantity: l.Quantity}}
			}
		}
		r, err := inventory.Replay([]inventory.Trade{trade}, states[k], method)
		if err != nil {
			return out, err
		}
		states[k], methods[k] = r.State, r.Method
		if trade.Buy {
			continue
		}
		d := r.Disposals[0]
		if d.Cost == 0 {
			return out, fmt.Errorf("lines[%d]: zero-cost disposal postings are unsupported", i)
		}
		if l.Credit != 0 && l.Credit != d.Cost {
			return out, fmt.Errorf("lines[%d].credit: recorded %d conflicts with calculated cost %d; clear it to null to request completion", i, l.Credit, d.Cost)
		}
		out.Journal.Lines[i].Credit = d.Cost
		out.Allocations = append(out.Allocations, Allocation{Line: i, Account: l.Account, Unit: l.Unit, Method: r.Method, Cost: d.Cost, Quantity: l.Quantity, Lots: d.Allocations})
	}
	total, err := imbalance(out.Journal)
	if err != nil {
		return out, err
	}
	missing := false
	for _, l := range out.Journal.Lines {
		missing = missing || l.Debit == 0 && l.Credit == 0
	}
	if !missing && total != 0 {
		if strings.TrimSpace(gain) == "" {
			return out, fmt.Errorf("inventory.params.gain_account is required to propose the gain/loss posting")
		}
		for _, l := range out.Journal.Lines {
			if l.Account == gain {
				return out, fmt.Errorf("recorded gain/loss conflicts with calculated cost; clear its amount to request completion")
			}
		}
		out.Journal.Lines = append(out.Journal.Lines, book.JournalLine{Account: gain})
	}
	out.Journal, out.Balanced, err = balance(out.Journal)
	return out, err
}
