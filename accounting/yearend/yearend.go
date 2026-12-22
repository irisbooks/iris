// Package yearend builds the opening-balances journal (期首残高 /
// 開始仕訳) that carries a fiscal year's closing balance-sheet position
// into the next year.
//
// The Beancount-shaped model: one summarizing entry dated the first day
// of the new year — balance-sheet accounts carry forward at their
// closing balance, income/expense reset to zero, and cumulative net
// income folds into one equity (retained-earnings) account. No
// reversing pair (hledger's model) — the entry IS the new year's floor.
//
// The entry is the first journal of the next year's book (a book covers
// one fiscal year), so that book's balances are this entry plus its own
// movements — no earlier year's lines are in it to double-count. It is
// tagged book.TagOpeningBalance so it stays distinguishable from ordinary
// entries: cash-flow views exclude it (a carried balance is not a
// movement).
//
// Close works out the closing position of a book's journals and Build turns
// it into the entry. Both are pure; internal/nextbook makes the next year's
// book around the entry.
package yearend

import (
	"fmt"
	"sort"
	"strings"

	"github.com/irisbooks/iris/book"
)

// ResolveRetainedAccount picks the equity account that the carry-forward
// folds cumulative net income into.
//
// The account the chart flags `retained_earnings: true` always wins.
// Otherwise the book's sole declared equity account is used — the common
// sole-proprietor case (資本:元入金). A book with zero or several equity
// accounts and no flag is ambiguous and must set it, so the close fails
// loudly rather than guessing where profit lands.
//
// equityAccounts need not be sorted; the error message sorts for a stable
// rendering.
func ResolveRetainedAccount(flagged string, equityAccounts []string) (string, error) {
	if flagged != "" {
		return flagged, nil
	}
	switch len(equityAccounts) {
	case 1:
		return equityAccounts[0], nil
	case 0:
		return "", fmt.Errorf("no equity account to carry net income into; add one to config/chart-of-accounts.yaml")
	default:
		sorted := append([]string(nil), equityAccounts...)
		sort.Strings(sorted)
		return "", fmt.Errorf("book has %d equity accounts (%s); set retained_earnings: true on the carry-forward target in config/chart-of-accounts.yaml", len(sorted), strings.Join(sorted, ", "))
	}
}

// AccountNet is one account's raw ledger net at the close: total debits
// minus total credits over the closed period. Assets are normally
// positive (debit-natural); liabilities and equity normally negative
// (credit-natural). A contra account carries the opposite sign and is
// handled by sign alone — no per-type branching.
type AccountNet struct {
	Account string
	Net     int64
}

// UnitPosition is a unit-tracked holding at the close — a foreign
// currency, a crypto asset, shares — in one account. Quantity is signed
// like a raw net (debit-side quantities positive); Net is the money on
// the unit's own lines (debits − credits). Both sum every posted line of
// the unit up to the close; the rest of the account's balance stays on a
// line without a unit.
type UnitPosition struct {
	Account  string
	Unit     string
	Quantity int64
	Net      int64
}

// Uncarried returns the first position the opening entry cannot carry:
// units with no money on their side, that is a debit-side quantity whose
// lines net to zero or a credit, or the reverse. A line that holds units
// must carry money on its own side (accounting.ValidateJournal), and a
// made-up cost would carry a wrong figure into the next year, so the close
// stops on such a position.
func Uncarried(positions []UnitPosition) (UnitPosition, bool) {
	for _, p := range positions {
		if p.Quantity > 0 && p.Net <= 0 || p.Quantity < 0 && p.Net >= 0 {
			return p, true
		}
	}
	return UnitPosition{}, false
}

// Input is the closing position to carry forward into the new year.
type Input struct {
	// Balances is every balance-sheet account (asset/liability/equity)
	// with its raw net (debits − credits) as of the close. Income and
	// expense accounts are NOT included — they reset to zero.
	Balances []AccountNet

	// Positions are the unit-tracked holdings to carry with their
	// quantities, so a book that starts from this entry still knows how
	// much of each unit it holds. Each position's Net is carved out of its
	// account's balance in Balances, never added to it.
	Positions []UnitPosition

	// RetainedEarnings is what folds into RetainedAccount: net income
	// (income − expense) over the closed window, plus the closing credit
	// − debit of the owner's accounts the caller leaves out of Balances
	// (draws reduce it, contributions add to it). Positive = credit. It is
	// credited into RetainedAccount (debited when negative), so the
	// carried entry balances.
	RetainedEarnings int64

	// RetainedAccount is the equity account net income folds into
	// (資本:元入金 for a sole proprietor, 繰越利益剰余金 for a corp). If it
	// already carries a posted balance in Balances, the fold is merged
	// into that one line rather than emitted twice.
	RetainedAccount string

	// Date is the opening date — the first day of the new fiscal year.
	Date book.Date

	// Payee and Body annotate the generated entry. The entry is always
	// tagged book.TagOpeningBalance.
	Payee string
	Body  string
}

// Build assembles the opening-balances journal from a closing position.
//
// Each balance-sheet account is posted at its closing net — a positive
// net debits, a negative net credits — and cumulative net income is
// credited into RetainedAccount. The result balances by construction:
// the balance-sheet identity (Assets = Liabilities + Equity +
// RetainedEarnings) means the posted nets sum to exactly
// RetainedEarnings, which the retained-earnings line cancels.
//
// Returns ok=false when there is nothing to carry (every net is zero and
// there are no retained earnings) so the caller can skip writing an empty
// entry — e.g. the first close of a brand-new book.
//
// Build expects positions Uncarried accepts: a position it refuses gets a
// unit line with no money, which accounting.ValidateJournal rejects.
func Build(in Input) (book.Journal, bool) {
	// Accumulate raw nets per account so the retained-earnings fold
	// merges into the account's own posted balance when they coincide.
	nets := make(map[string]int64, len(in.Balances)+1)
	order := make([]string, 0, len(in.Balances)+1)
	add := func(account string, net int64) {
		if _, seen := nets[account]; !seen {
			order = append(order, account)
		}
		nets[account] += net
	}
	for _, b := range in.Balances {
		add(b.Account, b.Net)
	}
	// Fold net income into the retained-earnings account: a profit is a
	// credit (raw net decreases), a loss a debit. This is the line that
	// rebalances the entry — the posted nets above sum to
	// +RetainedEarnings, and this contributes −RetainedEarnings.
	if in.RetainedEarnings != 0 {
		add(in.RetainedAccount, -in.RetainedEarnings)
	}

	lines := make([]book.JournalLine, 0, len(order)+len(in.Positions))
	for _, p := range in.Positions {
		if p.Quantity == 0 {
			continue
		}
		if _, seen := nets[p.Account]; !seen {
			order = append(order, p.Account)
		}
		line := book.JournalLine{Account: p.Account, Unit: p.Unit}
		// The quantity's sign sets the side. The unit's money rides on the
		// line only when it points the same way; otherwise it stays in the
		// account's residual line so the entry still balances.
		if p.Quantity > 0 {
			line.Side, line.Quantity = book.SideDebit, p.Quantity
			if p.Net > 0 {
				line.Debit = p.Net
				nets[p.Account] -= p.Net
			}
		} else {
			line.Side, line.Quantity = book.SideCredit, -p.Quantity
			if p.Net < 0 {
				line.Credit = -p.Net
				nets[p.Account] -= p.Net
			}
		}
		lines = append(lines, line)
	}
	for _, account := range order {
		net := nets[account]
		if net == 0 {
			// A posted balance exactly cancelled by the retained-earnings
			// fold (or a genuinely zero account) contributes no line.
			continue
		}
		line := book.JournalLine{Account: account}
		if net > 0 {
			line.Side = book.SideDebit
			line.Debit = net
		} else {
			line.Side = book.SideCredit
			line.Credit = -net
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return book.Journal{}, false
	}
	// Stable, account-sorted order so re-running a close produces byte-
	// identical output (the sync write path then short-circuits as a
	// no-op instead of churning a new S3 version).
	sort.SliceStable(lines, func(i, j int) bool {
		if lines[i].Account != lines[j].Account {
			return lines[i].Account < lines[j].Account
		}
		return lines[i].Unit < lines[j].Unit
	})

	return book.Journal{
		SchemaVersion: book.SchemaVersion,
		Date:          in.Date,
		Payee:         in.Payee,
		Status:        book.StatusPosted,
		Tags:          []string{book.TagOpeningBalance},
		Lines:         lines,
		Body:          in.Body,
	}, true
}
