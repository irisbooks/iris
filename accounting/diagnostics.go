package accounting

import (
	"fmt"
	"strings"

	"github.com/irisbooks/iris/book"
)

// Diagnostic says why a report is empty, zero or likely off, so a reader (a
// person or an assistant) can tell "no data" from "not set up". Every report
// surface returns the same codes: the CLI (JSON and a note line in text), the
// local and remote MCP servers, iris view and the web app, which translates
// by Code. Message is the English explanation; Accounts names the accounts
// it is about, when it is about some.
type Diagnostic struct {
	Code     string   `json:"code"`
	Message  string   `json:"message"`
	Accounts []string `json:"accounts,omitempty"`
}

const (
	// DiagPriorYearMissing: a comparison with last year was asked for and the
	// book has no config/prior-year.yaml, so the report carries none.
	DiagPriorYearMissing = "PRIOR_YEAR_MISSING"
	// DiagNoCashAccounts: the chart marks no asset `cash: true`, so a cash
	// flow statement has nothing to follow and reads zero throughout.
	DiagNoCashAccounts = "NO_CASH_ACCOUNTS"
	// DiagUnusualSign: an asset with a credit balance or a liability with a
	// debit balance (contra accounts excepted). Legitimate at times (an
	// overpaid card), more often a missing opening balance, a wrong side, or
	// a contra account the chart doesn't mark contra.
	DiagUnusualSign = "UNUSUAL_SIGN"
	// DiagNoOpeningEntry accompanies DiagUnusualSign and names the flagged
	// accounts the opening-balances entry has no line for (all of them when
	// the book has no such entry): a balance from before the book began is
	// the likely cause.
	DiagNoOpeningEntry = "NO_OPENING_ENTRY"
	// DiagAcquisitionCostUnknown: Net Worth holds units whose acquisition
	// cost it can't trace (no opening basis, or a purchase it couldn't
	// convert), so the acquisition cost and the unrealized gain are blank.
	DiagAcquisitionCostUnknown = "ACQUISITION_COST_UNKNOWN"
	// DiagAmountOverflow: amounts too large to add up exactly, so a figure is
	// wrong (a statement) or left out (a Net Worth position).
	DiagAmountOverflow = "AMOUNT_OVERFLOW"
	// DiagEntriesAfterYear: the book holds entries dated after its fiscal
	// year, which its reports leave out: they are the next year's.
	DiagEntriesAfterYear = "ENTRIES_AFTER_YEAR"
	// DiagChartNotReprojected: the server's copy of the chart predates
	// fields it now reads (order, sections, cash marks), so rows fall back
	// to path order and cash flows may be empty until the chart is
	// projected again.
	DiagChartNotReprojected = "CHART_NOT_REPROJECTED"
)

// PriorYearMissing is DiagPriorYearMissing with its explanation.
func PriorYearMissing() Diagnostic {
	return Diagnostic{Code: DiagPriorYearMissing, Message: "No comparison with last year: this book has no " + book.FilePriorYear +
		". `iris yearend`, run in last year's book, writes it when it creates or refreshes this book."}
}

// AcquisitionCostUnknown is DiagAcquisitionCostUnknown for accounts.
func AcquisitionCostUnknown(accounts []string) Diagnostic {
	return Diagnostic{Code: DiagAcquisitionCostUnknown, Accounts: accounts,
		Message: "The acquisition cost of the holdings in " + strings.Join(accounts, ", ") + " is unknown, so the acquisition cost and the unrealized gain are left blank. " +
			"For units held before the book began, record their cost under opening_inventory (acquisition_cost) in " + book.FileBook +
			"; for units bought in another currency, record that currency's rate on the purchase date."}
}

// EntriesAfterYear is DiagEntriesAfterYear for the entries at paths.
func EntriesAfterYear(fiscalYear int, paths []string) Diagnostic {
	return Diagnostic{Code: DiagEntriesAfterYear, Message: fmt.Sprintf("Entries dated after FY %d are not in these figures: %s. "+
		"They belong in the next year's book, where `iris yearend` moves them.", fiscalYear, strings.Join(paths, ", "))}
}

// ChartNotReprojected is DiagChartNotReprojected with its explanation.
func ChartNotReprojected() Diagnostic {
	return Diagnostic{Code: DiagChartNotReprojected, Message: "The cloud copy of this book's chart was stored before the server kept account order, sections and cash marks, " +
		"so accounts are listed by path and cash flows may be missing. Syncing a change to config/chart-of-accounts.yaml refreshes it."}
}

// cashFlowDiagnostics explains an empty cash flow statement.
func cashFlowDiagnostics(st CashFlowStatement) []Diagnostic {
	if len(st.CashAccounts) > 0 {
		return nil
	}
	return []Diagnostic{{Code: DiagNoCashAccounts, Message: "No account in " + book.FileChart +
		" is marked cash: true, so there is no cash to follow and every figure is zero. Mark the cash and bank accounts cash: true."}}
}

// BalanceDiagnostics flags balance-sheet rows standing on the unusual side:
// assets with a credit balance and liabilities with a debit balance, contra
// accounts excepted (they stand on the other side by design). rows are
// classified and native-signed (Type, Net, Contra), as the trial balance and
// balance sheet builders leave them. opened holds the accounts the book's
// opening-balances entry has a line for (OpeningAccounts); a flagged
// account outside it gets NO_OPENING_ENTRY, since a balance held before the
// book began is then the likely cause.
func BalanceDiagnostics(rows []Balance, opened map[string]bool) []Diagnostic {
	var assets, liabilities, unopened []string
	for _, r := range rows {
		if r.Contra != "" || r.Net >= 0 {
			continue
		}
		switch r.Type {
		case book.AccountAsset:
			assets = append(assets, r.Account)
		case book.AccountLiability:
			liabilities = append(liabilities, r.Account)
		default:
			continue
		}
		if !opened[r.Account] {
			unopened = append(unopened, r.Account)
		}
	}
	if len(assets) == 0 && len(liabilities) == 0 {
		return nil
	}
	var parts []string
	if len(assets) > 0 {
		parts = append(parts, "assets with a credit balance: "+strings.Join(assets, ", "))
	}
	if len(liabilities) > 0 {
		parts = append(parts, "liabilities with a debit balance: "+strings.Join(liabilities, ", "))
	}
	out := []Diagnostic{{Code: DiagUnusualSign, Accounts: append(assets, liabilities...),
		Message: "Balances on the unusual side (" + strings.Join(parts, "; ") + "). This can be right (an overpaid card), but it usually means a missing opening balance or an entry on the wrong side. " +
			"An account deducted from another (accumulated depreciation, an allowance) stands there by design: name what it is deducted from in its contra: field in " + book.FileChart + "."}}
	if len(unopened) > 0 {
		out = append(out, Diagnostic{Code: DiagNoOpeningEntry, Accounts: unopened,
			Message: "No opening-balances entry (tagged " + book.TagOpeningBalance + ") has a line for " + strings.Join(unopened, ", ") +
				", so a balance held before the book began is not in these figures."})
	}
	return out
}

// OpeningAccounts is the set of accounts the book's opening-balances entry
// (journals tagged book.TagOpeningBalance) has a line for; empty when the
// book has no such entry.
func OpeningAccounts(journals []book.Journal) map[string]bool {
	out := map[string]bool{}
	for _, j := range journals {
		if !j.HasTag(book.TagOpeningBalance) {
			continue
		}
		for _, l := range j.Lines {
			out[l.Account] = true
		}
	}
	return out
}
