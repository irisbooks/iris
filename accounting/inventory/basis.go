package inventory

import (
	"fmt"
	"math/big"
	"sort"
	"time"
)

// BasisPolicy describes arithmetic, not legal eligibility. Regional packages
// select the method, rounding and participating accounts explicitly.
type BasisPolicy struct {
	Method       string
	RoundUp      bool
	UnitQuantity int64
	PoolAccounts bool
}

type Holding struct {
	Account  string `json:"account"`
	Quantity int64  `json:"quantity"`
	Basis    int64  `json:"basis"`
	Carrying int64  `json:"carrying"`
}

type Movement struct {
	Source, Account, Transfer string
	Date                      time.Time
	Sequence                  int
	Acquire                   bool
	Quantity, Amount          int64
}

type BasisDisposal struct {
	Source       string `json:"source"`
	Account      string `json:"account"`
	Quantity     int64  `json:"quantity"`
	Cost         int64  `json:"cost"`
	RecordedCost int64  `json:"recorded_cost"`
}

type BasisResult struct {
	Holdings  []Holding       `json:"holdings"`
	Disposals []BasisDisposal `json:"disposals"`
}

// MulDiv calculates positive scaled amounts without a float or overflowing an
// intermediate product. Rounding is applied only at the requested boundary.
func MulDiv(a, b, denominator int64, up bool) (int64, error) {
	if a < 0 || b < 0 || denominator <= 0 {
		return 0, fmt.Errorf("invalid nonnegative ratio")
	}
	var product, divisor, quotient, remainder big.Int
	product.Mul(big.NewInt(a), big.NewInt(b))
	divisor.SetInt64(denominator)
	quotient.QuoRem(&product, &divisor, &remainder)
	if up && remainder.Sign() != 0 {
		quotient.Add(&quotient, big.NewInt(1))
	}
	if !quotient.IsInt64() {
		return 0, fmt.Errorf("inventory basis overflow")
	}
	return quotient.Int64(), nil
}

// ReplayBasis keeps custody quantity and carrying value separate from an
// allocation pool. A rounded unit average carries its rounded unit cost after
// each disposal; an exact moving average consumes only the allocated cost.
func ReplayBasis(movements []Movement, opening []Holding, policy BasisPolicy) (BasisResult, error) {
	if policy.Method != "unit-average" && policy.Method != string(MovingAverage) || policy.UnitQuantity <= 0 {
		return BasisResult{}, fmt.Errorf("unsupported basis policy")
	}
	holdings := map[string]Holding{}
	for _, h := range opening {
		if h.Account == "" || h.Quantity < 0 || h.Basis < 0 || h.Carrying < 0 || h.Quantity == 0 && (h.Basis != 0 || h.Carrying != 0) {
			return BasisResult{}, fmt.Errorf("invalid basis opening")
		}
		if _, exists := holdings[h.Account]; exists {
			return BasisResult{}, fmt.Errorf("duplicate basis opening %s", h.Account)
		}
		holdings[h.Account] = h
	}
	ordered := append([]Movement(nil), movements...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if !ordered[i].Date.Equal(ordered[j].Date) {
			return ordered[i].Date.Before(ordered[j].Date)
		}
		if ordered[i].Sequence != ordered[j].Sequence {
			return ordered[i].Sequence < ordered[j].Sequence
		}
		return ordered[i].Source < ordered[j].Source
	})
	transfers := map[string][]Movement{}
	seen := map[string]bool{}
	for _, m := range ordered {
		if m.Source == "" || seen[m.Source] || m.Account == "" || m.Date.IsZero() || m.Quantity <= 0 || m.Amount < 0 {
			return BasisResult{}, fmt.Errorf("invalid or duplicate inventory movement %s", m.Source)
		}
		seen[m.Source] = true
		if m.Transfer != "" {
			transfers[m.Transfer] = append(transfers[m.Transfer], m)
		}
	}
	for id, pair := range transfers {
		if len(pair) != 2 || pair[0].Acquire == pair[1].Acquire || pair[0].Account == pair[1].Account || !pair[0].Date.Equal(pair[1].Date) || pair[0].Quantity != pair[1].Quantity || pair[0].Amount != pair[1].Amount {
			return BasisResult{}, fmt.Errorf("transfer %s requires matching own-account movements", id)
		}
	}
	out := BasisResult{Holdings: []Holding{}, Disposals: []BasisDisposal{}}
	doneTransfer := map[string]bool{}
	for _, m := range ordered {
		if m.Transfer != "" {
			if doneTransfer[m.Transfer] {
				continue
			}
			doneTransfer[m.Transfer] = true
			pair := transfers[m.Transfer]
			from, to := pair[0], pair[1]
			if from.Acquire {
				from, to = to, from
			}
			h := holdings[from.Account]
			if h.Quantity < from.Quantity || h.Carrying < from.Amount {
				return BasisResult{}, fmt.Errorf("transfer %s exceeds source holdings", m.Transfer)
			}
			basis, err := MulDiv(h.Basis, from.Quantity, h.Quantity, false)
			if err != nil {
				return BasisResult{}, err
			}
			h.Quantity -= from.Quantity
			h.Basis -= basis
			h.Carrying -= from.Amount
			holdings[from.Account] = h
			dest := holdings[to.Account]
			dest.Account = to.Account
			if dest.Quantity, err = add(dest.Quantity, to.Quantity); err != nil {
				return BasisResult{}, err
			}
			if dest.Basis, err = add(dest.Basis, basis); err != nil {
				return BasisResult{}, err
			}
			if dest.Carrying, err = add(dest.Carrying, to.Amount); err != nil {
				return BasisResult{}, err
			}
			holdings[to.Account] = dest
			continue
		}
		h := holdings[m.Account]
		h.Account = m.Account
		if m.Acquire {
			var err error
			if h.Quantity, err = add(h.Quantity, m.Quantity); err != nil {
				return BasisResult{}, err
			}
			if h.Basis, err = add(h.Basis, m.Amount); err != nil {
				return BasisResult{}, err
			}
			if h.Carrying, err = add(h.Carrying, m.Amount); err != nil {
				return BasisResult{}, err
			}
			holdings[m.Account] = h
			continue
		}
		if h.Quantity < m.Quantity {
			return BasisResult{}, fmt.Errorf("%s: insufficient custody quantity", m.Source)
		}
		var quantity, basis int64
		for account, state := range holdings {
			if !policy.PoolAccounts && account != m.Account {
				continue
			}
			var err error
			if quantity, err = add(quantity, state.Quantity); err != nil {
				return BasisResult{}, err
			}
			if basis, err = add(basis, state.Basis); err != nil {
				return BasisResult{}, err
			}
		}
		var cost, remaining int64
		if policy.Method == "unit-average" {
			unitCost, err := MulDiv(basis, policy.UnitQuantity, quantity, policy.RoundUp)
			if err != nil {
				return BasisResult{}, err
			}
			cost, err = MulDiv(unitCost, m.Quantity, policy.UnitQuantity, false)
			if err != nil {
				return BasisResult{}, err
			}
			remaining, err = MulDiv(unitCost, quantity-m.Quantity, policy.UnitQuantity, false)
			if err != nil {
				return BasisResult{}, err
			}
		} else {
			var err error
			cost, err = MulDiv(basis, m.Quantity, quantity, false)
			if err != nil {
				return BasisResult{}, err
			}
			remaining = basis - cost
		}
		h.Quantity -= m.Quantity
		// Recorded carrying amounts need not equal the calculated tax basis.
		if m.Amount > h.Carrying {
			return BasisResult{}, fmt.Errorf("%s: disposal exceeds recorded carrying amount", m.Source)
		}
		h.Carrying -= m.Amount
		holdings[m.Account] = h
		var accounts []string
		for account, state := range holdings {
			if (policy.PoolAccounts || account == m.Account) && state.Quantity > 0 {
				accounts = append(accounts, account)
			}
		}
		sort.Strings(accounts)
		left, units := remaining, quantity-m.Quantity
		for _, account := range accounts {
			state := holdings[account]
			share, err := MulDiv(left, state.Quantity, units, false)
			if err != nil {
				return BasisResult{}, err
			}
			state.Basis = share
			holdings[account] = state
			left -= share
			units -= state.Quantity
		}
		for account, state := range holdings {
			if state.Quantity == 0 {
				state.Basis = 0
				holdings[account] = state
			}
		}
		out.Disposals = append(out.Disposals, BasisDisposal{Source: m.Source, Account: m.Account, Quantity: m.Quantity, Cost: cost, RecordedCost: m.Amount})
	}
	for _, h := range holdings {
		if h.Quantity == 0 && h.Carrying != 0 {
			return BasisResult{}, fmt.Errorf("%s: zero quantity retains a recorded carrying amount", h.Account)
		}
		if h.Quantity != 0 {
			out.Holdings = append(out.Holdings, h)
		}
	}
	sort.Slice(out.Holdings, func(i, j int) bool { return out.Holdings[i].Account < out.Holdings[j].Account })
	return out, nil
}
