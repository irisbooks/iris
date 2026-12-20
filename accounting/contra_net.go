package accounting

import (
	"strings"

	"github.com/irisbooks/iris/book"
)

// ContraNet is what contra accounts are deducted from on a statement
// (AC10, D6): the account or parent path their `contra` names, its gross
// figure, the deduction and the net, all in the target's own direction.
// 工具器具備品 480,000 less 減価償却累計額 168,000 is 312,000. A paper
// statement prints the net beside the deduction (個別控除) or as the
// group's total (一括控除); the rows alone would leave the sum to the
// reader.
type ContraNet struct {
	Account   string `json:"account"`
	Gross     int64  `json:"gross" amount:"currency"`
	Deduction int64  `json:"deduction" amount:"currency"`
	Net       int64  `json:"net" amount:"currency"`
	// Prior is last year's net, when the statement compares with it (its
	// rows carry Prior).
	Prior *int64 `json:"prior,omitempty" amount:"currency"`
}

// ContraNets nets each contra target among a statement's rows. Gross
// sums the rows of the contra's type at or beneath the target, other than
// the target's own contra accounts; Deduction is those contra accounts'
// balance, positive when they offset (their balance runs against their
// type); Net is Gross − Deduction. Rows must carry Contra and a
// native-signed Net (OrderBalances and the statement builders fill
// them), so call it after the rows are final: again after ComparePL or
// CompareBS adds last year's rows. Targets follow the chart's order; a
// statement without a contra row gets nil.
func ContraNets(chart []book.Account, sides ...[]Balance) []ContraNet {
	typeOf := map[string]book.AccountType{}
	var targets []string
	for _, rows := range sides {
		for _, r := range rows {
			if r.Contra == "" {
				continue
			}
			if _, seen := typeOf[r.Contra]; !seen {
				typeOf[r.Contra] = r.Type
				targets = append(targets, r.Contra)
			}
		}
	}
	if len(targets) == 0 {
		return nil
	}
	NewChartOrder(chart).Sort(targets)
	out := make([]ContraNet, 0, len(targets))
	for _, target := range targets {
		n := ContraNet{Account: target}
		var prior int64
		compared := false
		for _, rows := range sides {
			for _, r := range rows {
				switch {
				case r.Contra == target:
					n.Deduction -= r.Net
				case r.Type == typeOf[target] && (r.Account == target || strings.HasPrefix(r.Account, target+":")):
					n.Gross += r.Net
				default:
					continue
				}
				if r.Prior != nil {
					compared = true
					prior += *r.Prior
				}
			}
		}
		n.Net = n.Gross - n.Deduction
		if compared {
			n.Prior = &prior
		}
		out = append(out, n)
	}
	return out
}
