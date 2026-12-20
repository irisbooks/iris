package autocomplete

import (
	"fmt"

	"github.com/irisbooks/iris/accounting/holdings"
	"github.com/irisbooks/iris/accounting/inventory"
	"github.com/irisbooks/iris/book"
)

func completePolicyInventory(in Input, params map[string]any) (Result, error) {
	out := Result{Journal: in.Journal}
	out.Journal.Lines = append([]book.JournalLine(nil), in.Journal.Lines...)
	if in.InventoryPolicy == nil {
		return out, fmt.Errorf("an explicitly resolved inventory policy is required")
	}
	for key := range params {
		if key != "policy" && key != "gain_account" {
			return out, fmt.Errorf("unknown inventory-policy completion parameter %s", key)
		}
	}
	gainAccount, ok := params["gain_account"].(string)
	if !ok || gainAccount == "" {
		return out, fmt.Errorf("inventory-policy completion requires gain_account")
	}
	p := *in.InventoryPolicy
	start, _ := book.FiscalYearRange(in.Config.FiscalYear, in.Config.FiscalStartMonth)
	var history []book.Journal
	for _, j := range in.Journals {
		if j.Status != book.StatusPosted || j.FilePath == in.Journal.FilePath || j.Date.After(in.Journal.Date.Time) || j.Date.Equal(in.Journal.Date.Time) && j.FilePath > in.Journal.FilePath {
			continue
		}
		history = append(history, j)
	}
	prior, err := holdings.Calculate(in.Config, history, p, start, in.Journal.Date.Time)
	if err != nil {
		return out, err
	}
	positions := map[string]holdings.Position{}
	for _, h := range prior.Positions {
		positions[h.Account+"\x00"+h.Unit] = h
	}
	matched := false
	transferAmounts := map[string]int64{}
	for i, line := range out.Journal.Lines {
		if !p.Matches(line) || line.Side != book.SideCredit {
			continue
		}
		matched = true
		h := positions[line.Account+"\x00"+line.Unit]
		if line.Quantity <= 0 || line.Quantity > h.Quantity {
			return out, fmt.Errorf("lines[%d]: insufficient custody quantity", i)
		}
		cost, err := inventory.MulDiv(h.Carrying, line.Quantity, h.Quantity, false)
		if err != nil {
			return out, err
		}
		if line.Credit != 0 {
			cost = line.Credit
		}
		if cost <= 0 || cost > h.Carrying {
			return out, fmt.Errorf("invalid or zero carrying cost for disposal")
		}
		out.Journal.Lines[i].Credit = cost
		h.Quantity -= line.Quantity
		h.Carrying -= cost
		positions[line.Account+"\x00"+line.Unit] = h
		if raw, ok := line.Extra["inventory"].(map[string]any); ok {
			if id, ok := raw["transfer"].(string); ok {
				transferAmounts[id] = cost
			}
		}
		out.Allocations = append(out.Allocations, Allocation{Line: i, Account: line.Account, Unit: line.Unit, Method: inventory.Method(p.Method), Cost: cost, Quantity: line.Quantity})
	}
	if !matched {
		return out, fmt.Errorf("no disposal matches the selected inventory policy")
	}
	for i, line := range out.Journal.Lines {
		if !p.Matches(line) || line.Side != book.SideDebit {
			continue
		}
		if raw, ok := line.Extra["inventory"].(map[string]any); ok {
			if id, ok := raw["transfer"].(string); ok && transferAmounts[id] > 0 {
				if line.Debit != 0 && line.Debit != transferAmounts[id] {
					return out, fmt.Errorf("transfer carrying amounts differ")
				}
				out.Journal.Lines[i].Debit = transferAmounts[id]
			}
		}
		if out.Journal.Lines[i].Debit == 0 {
			return out, fmt.Errorf("acquisition/settlement amounts must be recorded")
		}
	}
	total, err := imbalance(out.Journal)
	if err != nil {
		return out, err
	}
	missing := -1
	for i, line := range out.Journal.Lines {
		if line.Debit == 0 && line.Credit == 0 {
			if line.Account != gainAccount || line.Unit != "" || missing != -1 {
				return out, fmt.Errorf("only the mapped gain/loss amount can remain missing")
			}
			missing = i
		}
	}
	if missing < 0 && total != 0 {
		out.Journal.Lines = append(out.Journal.Lines, book.JournalLine{Account: gainAccount})
	}
	if missing >= 0 && total == 0 {
		return out, fmt.Errorf("omit the empty gain line when the transaction has no gain or loss")
	}
	out.Journal, out.Balanced, err = balance(out.Journal)
	if err != nil {
		return out, err
	}
	checked := out.Journal
	checked.Status = book.StatusPosted
	if _, err = holdings.Calculate(in.Config, append(history, checked), p, start, in.Journal.Date.Time); err != nil {
		return out, err
	}
	return out, nil
}
