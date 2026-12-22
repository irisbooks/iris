package reconciliation

import (
	"fmt"
	"math/big"
	"sort"
	"strings"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
)

type BalanceAssertionResult struct {
	View            string               `json:"view,omitempty"`
	ID              string               `json:"id"`
	Date            string               `json:"date"`
	Account         string               `json:"account"`
	FiscalYear      int                  `json:"fiscalYear"`
	Measure         string               `json:"measure"`
	Unit            string               `json:"unit"`
	Scale           int                  `json:"scale"`
	Scope           string               `json:"scope"`
	NormalSide      string               `json:"normalSide"`
	Actual          string               `json:"actual"`
	Expected        string               `json:"expected"`
	Difference      string               `json:"difference"`
	ActualMinor     string               `json:"actualMinor" amount:"omit"`
	ExpectedMinor   string               `json:"expectedMinor" amount:"omit"`
	DifferenceMinor string               `json:"differenceMinor" amount:"omit"`
	Evidence        book.BalanceEvidence `json:"evidence"`
	EvidenceStatus  string               `json:"evidenceStatus"`
	OK              bool                 `json:"ok"`
}

type assertionBalanceKey struct{ account, measure, unit, scope string }

// CheckBalanceAssertions reads a fixed root ledger. Evidence hashes are facts
// supplied by the host; checking their identity is not OCR or bank verification.
// A single dated fold serves every observation, independent of input order.
func CheckBalanceAssertions(cfg book.Config, chart *accounting.Chart, journals []book.Journal, source book.BalanceAssertions, evidenceHashes map[string]string) ([]BalanceAssertionResult, error) {
	if err := book.ValidateBalanceAssertions(source); err != nil {
		return nil, err
	}
	if cfg.SchemaVersion != book.SchemaVersion || cfg.FiscalYear < 1 || cfg.FiscalYear > 9998 || cfg.FiscalStartMonth < 1 || cfg.FiscalStartMonth > 12 || cfg.Currency == "" || book.CheckCurrencyScale(cfg.Scale) != nil || chart == nil {
		return nil, fmt.Errorf("balance assertions require a fiscal year, start month, currency, precision and chart")
	}
	if _, named := cfg.Extra["views"]; named {
		return nil, fmt.Errorf("balance assertions require the recorded root ledger; named-view acceptance is not supported yet")
	}
	units := map[string]bool{}
	for _, unit := range cfg.Units {
		if units[unit.Symbol] || book.CheckUnitScale(unit.Scale) != nil {
			return nil, fmt.Errorf("balance assertions require unambiguous supported unit precision")
		}
		units[unit.Symbol] = true
	}
	// With strict_accounts: false a line, and so an assertion, may name an
	// account the chart doesn't list if it starts with a recognized prefix;
	// it is signed by the type reports give it (Classify).
	strict := cfg.StrictAccountsEnabled()
	listed := chart
	if !strict {
		listed = nil
	}
	types := accounting.ChartTypes(chart.Accounts)
	start, end := book.FiscalYearRange(cfg.FiscalYear, cfg.FiscalStartMonth)
	results := make([]BalanceAssertionResult, len(source.Assertions))
	keys := make([]assertionBalanceKey, len(results))
	values := map[assertionBalanceKey]*big.Int{}
	withDrafts := false
	for i, item := range source.Assertions {
		var accountType book.AccountType
		if account := chart.Lookup(item.Account); account != nil {
			accountType = account.Type
		} else if !strict && accounting.ClassifyByPrefix(item.Account) != "" {
			accountType = accounting.Classify(item.Account, types)
		}
		if accountType != book.AccountAsset && accountType != book.AccountLiability && accountType != book.AccountEquity && accountType != book.AccountIncome && accountType != book.AccountExpense {
			if strict {
				return nil, fmt.Errorf("assertion %q: account must name a declared chart path with a valid type", item.ID)
			}
			return nil, fmt.Errorf("assertion %q: account must name a chart path with a valid type, or start with a recognized prefix (%s)", item.ID, accounting.AcceptedPrefixes())
		}
		if item.Date.Before(start) || !item.Date.Before(end) {
			return nil, fmt.Errorf("assertion %q: date is outside FY%d", item.ID, cfg.FiscalYear)
		}
		scale := cfg.Scale
		if item.Measure == "amount" {
			if item.Unit != cfg.Currency {
				return nil, fmt.Errorf("assertion %q: amount unit must equal the Book currency %s; use quantity for a foreign denomination", item.ID, cfg.Currency)
			}
		} else {
			unit, ok := cfg.UnitTable().Lookup(item.Unit)
			if !ok || book.CheckUnitScale(unit.Scale) != nil {
				return nil, fmt.Errorf("assertion %q: quantity unit precision is unavailable", item.ID)
			}
			scale = unit.Scale
		}
		expected, err := parseAssertionExpected(item.Expected, scale)
		if err != nil {
			return nil, fmt.Errorf("assertion %q: expected: %w", item.ID, err)
		}
		scope := item.Scope
		if scope == "" {
			scope = "posted"
		}
		withDrafts = withDrafts || scope == "posted-and-drafts"
		key := assertionBalanceKey{item.Account, item.Measure, item.Unit, scope}
		keys[i] = key
		values[key] = new(big.Int)
		side := "debit"
		if accounting.NativeSign(accountType) < 0 {
			side = "credit"
		}
		status := "matched"
		if evidenceHashes[item.Evidence.Path] == "" {
			status = "missing"
		} else if evidenceHashes[item.Evidence.Path] != item.Evidence.Sha {
			status = "changed"
		}
		results[i] = BalanceAssertionResult{ID: item.ID, Date: item.Date.Format("2006-01-02"), Account: item.Account, FiscalYear: cfg.FiscalYear, Measure: item.Measure, Unit: item.Unit, Scale: scale, Scope: scope, NormalSide: side, Expected: exactAssertionDecimal(expected, scale), ExpectedMinor: expected.String(), Evidence: item.Evidence, EvidenceStatus: status}
	}
	ordered := append([]book.Journal(nil), journals...)
	if len(ordered) > 10000 {
		return nil, fmt.Errorf("balance assertion inputs exceed 10000 journals")
	}
	lineCount := 0
	for _, journal := range ordered {
		lineCount += len(journal.Lines)
		if lineCount > 1000000 {
			return nil, fmt.Errorf("balance assertion inputs exceed 1000000 lines")
		}
		if journal.Status == book.StatusDraft && !withDrafts {
			continue
		}
		if errs := accounting.ValidateJournal(journal, listed); len(errs) > 0 {
			return nil, fmt.Errorf("assertion input: %w", errs[0])
		}
		if listed == nil {
			if _, refusals := accounting.UnlistedAccounts(journal, chart); len(refusals) > 0 {
				return nil, fmt.Errorf("assertion input: %w", refusals[0])
			}
		}
		if journal.Date.Before(start) || !journal.Date.Before(end) {
			return nil, fmt.Errorf("assertion input %s is outside FY%d; carry an opening journal instead of mixing fiscal years", journal.FilePath, cfg.FiscalYear)
		}
		var debit, credit big.Int
		for _, line := range journal.Lines {
			debit.Add(&debit, big.NewInt(line.Debit))
			credit.Add(&credit, big.NewInt(line.Credit))
			if line.Quantity < 0 || line.Quantity != 0 && line.Unit == "" {
				return nil, fmt.Errorf("assertion input %s has invalid quantity/unit facts", journal.FilePath)
			}
			if line.Unit != "" {
				unit, ok := cfg.UnitTable().Lookup(line.Unit)
				if !ok || book.CheckUnitScale(unit.Scale) != nil {
					return nil, fmt.Errorf("assertion input %s has unknown quantity precision", journal.FilePath)
				}
			}
		}
		if !debit.IsInt64() || !credit.IsInt64() || debit.Cmp(&credit) != 0 {
			return nil, fmt.Errorf("assertion input %s has invalid or overflowing journal totals", journal.FilePath)
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Date.Before(ordered[j].Date.Time) })
	order := make([]int, len(results))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool { return results[order[i]].Date < results[order[j]].Date })
	position := 0
	for _, i := range order {
		for position < len(ordered) && ordered[position].Date.Format("2006-01-02") <= results[i].Date {
			journal := ordered[position]
			position++
			if journal.Status == book.StatusDraft && !withDrafts {
				continue
			}
			for _, line := range journal.Lines {
				sign := accounting.NativeSign(accounting.Classify(line.Account, types))
				money := new(big.Int).Sub(big.NewInt(line.Debit), big.NewInt(line.Credit))
				money.Mul(money, big.NewInt(sign))
				quantity := big.NewInt(line.Quantity * sign)
				if line.Credit > 0 {
					quantity.Neg(quantity)
				}
				for _, scope := range []string{"posted", "posted-and-drafts"} {
					if scope == "posted" && journal.Status != book.StatusPosted {
						continue
					}
					if value := values[assertionBalanceKey{line.Account, "amount", cfg.Currency, scope}]; value != nil {
						value.Add(value, money)
					}
					if value := values[assertionBalanceKey{line.Account, "quantity", line.Unit, scope}]; value != nil {
						value.Add(value, quantity)
					}
				}
			}
		}
		actual := values[keys[i]]
		expected, _ := new(big.Int).SetString(results[i].ExpectedMinor, 10)
		diff := new(big.Int).Sub(actual, expected)
		results[i].Actual, results[i].ActualMinor = exactAssertionDecimal(actual, results[i].Scale), actual.String()
		results[i].Difference, results[i].DifferenceMinor = exactAssertionDecimal(diff, results[i].Scale), diff.String()
		results[i].OK = diff.Sign() == 0 && results[i].EvidenceStatus == "matched"
	}
	return results, nil
}

// The expected account total can exceed a single posting's int64 range. Source
// syntax/length is bounded before this exact, precision-preserving conversion.
func parseAssertionExpected(text string, scale int) (*big.Int, error) {
	negative := strings.HasPrefix(text, "-")
	text = strings.TrimPrefix(strings.TrimPrefix(text, "-"), "+")
	whole, fraction, _ := strings.Cut(text, ".")
	if len(fraction) > scale {
		return nil, fmt.Errorf("expected has more than %d fractional digits", scale)
	}
	digits := whole + fraction + strings.Repeat("0", scale-len(fraction))
	value, ok := new(big.Int).SetString(digits, 10)
	if !ok {
		return nil, fmt.Errorf("expected is not a decimal number")
	}
	if negative {
		value.Neg(value)
	}
	return value, nil
}

func exactAssertionDecimal(value *big.Int, scale int) string {
	sign := ""
	if value.Sign() < 0 {
		sign = "-"
	}
	digits := new(big.Int).Abs(value).String()
	if scale == 0 {
		return sign + digits
	}
	if len(digits) <= scale {
		digits = strings.Repeat("0", scale+1-len(digits)) + digits
	}
	return sign + digits[:len(digits)-scale] + "." + digits[len(digits)-scale:]
}
