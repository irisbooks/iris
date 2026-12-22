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
	"github.com/irisbooks/iris/accounting/positions"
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
	settings, err := positions.ParseParams(params)
	if err != nil {
		return out, err
	}
	gain := settings.GainAccount
	types := map[string]book.AccountType{}
	for _, a := range in.Chart.Accounts {
		types[a.Path] = a.Type
	}
	selected := func(l book.JournalLine) bool {
		return settings.Covers(positions.Key{Account: l.Account, Unit: l.Unit}) && (len(settings.Accounts) > 0 || accounting.Classify(l.Account, types) == book.AccountAsset)
	}
	wanted := map[positions.Key]bool{}
	for _, l := range in.Journal.Lines {
		if selected(l) {
			if l.Account == gain {
				return out, fmt.Errorf("inventory and gain accounts must differ")
			}
			wanted[positions.Key{Account: l.Account, Unit: l.Unit}] = true
		}
		if l.Debit == 0 && l.Credit == 0 && !selected(l) && (gain == "" || l.Account != gain || l.Unit != "") {
			return out, fmt.Errorf("settlement and fee amounts must be recorded; only inventory cost and the configured gain amount can be completed")
		}
	}
	if len(wanted) == 0 {
		return out, fmt.Errorf("no inventory holdings match the completion policy")
	}
	covers := func(k positions.Key) bool { return wanted[k] }
	held, next, err := positions.Replay(in.Config, settings, positions.Preceding(in.Journals, in.Journal), covers)
	if err != nil {
		return out, err
	}
	states := map[positions.Key]inventory.State{}
	for _, k := range positions.SortedKeys(held) {
		if !held[k].Known {
			return out, fmt.Errorf("%s/%s: opening acquisition basis is unavailable", k.Account, k.Unit)
		}
		states[k] = held[k].Result.State
	}
	for i, l := range out.Journal.Lines {
		k := positions.Key{Account: l.Account, Unit: l.Unit}
		if !wanted[k] {
			continue
		}
		method := settings.MethodFor(in.Config, k)
		trade := positions.Trade(in.Config.FiscalYear, in.Journal, i, l, method, next+i)
		if trade.Buy && trade.Amount == 0 {
			return out, fmt.Errorf("lines[%d]: acquisition amount must be recorded", i)
		}
		if !trade.Buy {
			trade.Amount = 0
			if l.Side != book.SideCredit {
				return out, fmt.Errorf("lines[%d]: inventory direction must be explicit", i)
			}
		}
		r, err := inventory.Replay([]inventory.Trade{trade}, states[k], method)
		if err != nil {
			return out, err
		}
		states[k] = r.State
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
