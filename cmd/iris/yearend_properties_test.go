package main

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/yearend"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/testgen"
)

// FuzzYearEndCarriesForward checks I8 (TESTING.md) on books internal/testgen
// builds, through the code `iris yearend` runs (closingEntry): the opening
// entry balances; the next book's opening balance sheet is this book's
// closing one, account by account, with the year's earnings and the owner's
// accounts folded into the carry target; income, expense and the owner's
// accounts start at zero; units keep their quantities; validate accepts the
// entry, and a close that can't carry a holding's units with their cost is
// refused, naming it; and the entry doesn't depend on the order the journals
// are read in. The next year, the entry plus a year of journals, is closed
// and checked the same way.
func FuzzYearEndCarriesForward(f *testing.F) {
	for _, seed := range testgen.Seeds(200) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		b := testgen.NewBook(data)
		accounts := b.Accounts()
		// The input's last byte also picks how the carry target is found:
		// by the chart's retained_earnings flag, or as the only equity
		// account, which a chart that also lists drawings doesn't have.
		if len(data) > 0 && data[len(data)-1]%3 == 0 {
			accounts = slices.Clone(accounts)
			for i := range accounts {
				accounts[i].RetainedEarnings = false
			}
		}
		cfg := book.Config{Currency: b.Currency, Scale: b.Scale, FiscalStartMonth: 1}
		entry, ok := checkYearEnd(t, cfg, b.Journals, accounts, testgen.FiscalYear)
		if !ok {
			return
		}
		next := []book.Journal{entry}
		for _, j := range b.Journals {
			j.Date = book.Date{Time: j.Date.AddDate(1, 0, 0)}
			next = append(next, j)
		}
		checkYearEnd(t, cfg, next, accounts, testgen.FiscalYear+1)
	})
}

// checkYearEnd closes FY fy and checks the carry. ok is false when the close
// is refused or has nothing to carry.
func checkYearEnd(t *testing.T, cfg book.Config, journals []book.Journal, accounts []book.Account, fy int) (book.Journal, bool) {
	t.Helper()
	types := accounting.ChartTypes(accounts)
	owner := accounting.OwnerAccount(accounts)
	flagged := ""
	var equity []string
	for _, a := range accounts {
		if a.RetainedEarnings {
			flagged = a.Path
		}
		if a.Type == book.AccountEquity {
			equity = append(equity, a.Path)
		}
	}
	target, ambiguous := yearend.ResolveRetainedAccount(flagged, equity)
	closing := book.FiscalYearLastDay(fy, 1)
	opening, _ := book.FiscalYearRange(fy+1, 1)

	entry, ok, err := closingEntry(cfg, journals, types, owner, flagged, fy)
	uncarried := uncarriedUnits(journals, types, closing, func(account string) bool { return account == target || !owner(account) })
	if err != nil {
		named := false
		for _, k := range uncarried {
			named = named || strings.Contains(err.Error(), k[0]) && strings.Contains(err.Error(), k[1])
		}
		if ambiguous == nil && !named {
			t.Fatalf("FY%d: the close was refused, though %q is the carry target and every unit has money on its side: %v", fy, target, err)
		}
		return book.Journal{}, false
	}
	if len(uncarried) > 0 {
		t.Fatalf("FY%d: the close went ahead, though %v hold units with no money on their side", fy, uncarried)
	}
	// Nothing to carry means the next book opens empty: the comparisons
	// below then run against an empty opening entry.
	opened := []book.Journal{}
	if ok {
		opened = append(opened, entry)
	}
	var debits, credits int64
	for _, l := range entry.Lines {
		debits += l.Debit
		credits += l.Credit
		switch {
		case accounting.Classify(l.Account, types) == book.AccountIncome, accounting.Classify(l.Account, types) == book.AccountExpense:
			t.Fatalf("FY%d: the opening entry carries income or expense: %s", fy, l.Account)
		case l.Account != target && owner(l.Account):
			t.Fatalf("FY%d: the opening entry carries an owner's account: %s", fy, l.Account)
		}
	}
	if debits != credits {
		t.Fatalf("FY%d: the opening entry doesn't balance: debits %d, credits %d", fy, debits, credits)
	}
	if ok {
		if errs := accounting.ValidateJournal(entry, nil); len(errs) > 0 {
			t.Fatalf("FY%d: validate refuses the opening entry: %v\n%+v", fy, errs, entry.Lines)
		}
	}
	if ok && (entry.Status != book.StatusPosted || !slices.Contains(entry.Tags, book.TagOpeningBalance) || !entry.Date.Equal(opening)) {
		t.Fatalf("FY%d: the opening entry is %s, tagged %v, dated %s", fy, entry.Status, entry.Tags, entry.Date.Format("2006-01-02"))
	}

	before := accounting.BalanceSheet(journals, accounts, closing)
	after := accounting.BalanceSheet(opened, accounts, opening)
	if after.TotalAssets != before.TotalAssets || after.TotalLiabilities != before.TotalLiabilities ||
		after.TotalEquity != before.TotalEquity+before.CurrentEarnings || after.CurrentEarnings != 0 {
		t.Fatalf("FY%d: closing assets %d, liabilities %d, equity %d + earnings %d opened as %d, %d, %d + %d",
			fy, before.TotalAssets, before.TotalLiabilities, before.TotalEquity, before.CurrentEarnings,
			after.TotalAssets, after.TotalLiabilities, after.TotalEquity, after.CurrentEarnings)
	}
	// Account by account, every balance carries except the target's, which
	// takes the earnings and the owner's accounts (the totals above check
	// it), and the owner's accounts, which start at zero.
	carried := func(account string) bool { return account != target && !owner(account) }
	if want, got := signedRows(before, carried), signedRows(after, carried); !reflect.DeepEqual(want, got) {
		t.Fatalf("FY%d: closing balances %v opened as %v", fy, want, got)
	}
	if want, got := unitQuantities(journals, types, closing, carried), unitQuantities(opened, types, opening, carried); !reflect.DeepEqual(want, got) {
		t.Fatalf("FY%d: closing quantities %v opened as %v", fy, want, got)
	}

	reversed := slices.Clone(journals)
	slices.Reverse(reversed)
	if again, okAgain, err := closingEntry(cfg, reversed, types, owner, flagged, fy); err != nil || okAgain != ok || !reflect.DeepEqual(again, entry) {
		t.Fatalf("FY%d: reading the journals in reverse made another entry (ok=%v, err=%v)", fy, okAgain, err)
	}
	return entry, ok
}

// uncarriedUnits is each account and unit whose units the opening entry
// can't carry with their cost: over the posted lines up to asOf of the
// accounts keep accepts, a debit-side quantity whose lines carry no debit
// money, or a credit-side quantity with no credit money.
func uncarriedUnits(journals []book.Journal, types map[string]book.AccountType, asOf time.Time, keep func(string) bool) [][2]string {
	quantity, money := map[[2]string]int64{}, map[[2]string]int64{}
	for _, j := range journals {
		if j.Status != book.StatusPosted || j.Date.After(asOf) {
			continue
		}
		for _, l := range j.Lines {
			switch t := accounting.Classify(l.Account, types); {
			case l.Unit == "", t == book.AccountIncome, t == book.AccountExpense, !keep(l.Account):
				continue
			}
			k := [2]string{l.Account, l.Unit}
			if l.Side == book.SideCredit {
				quantity[k] -= l.Quantity
			} else {
				quantity[k] += l.Quantity
			}
			money[k] += l.Debit - l.Credit
		}
	}
	var out [][2]string
	for k, q := range quantity {
		if q > 0 && money[k] <= 0 || q < 0 && money[k] >= 0 {
			out = append(out, k)
		}
	}
	return out
}

// signedRows is a balance sheet's non-zero balances, debit minus credit,
// for the accounts keep accepts (all when keep is nil).
func signedRows(bs accounting.BSStatement, keep func(string) bool) map[string]int64 {
	out := map[string]int64{}
	for _, rows := range [][]accounting.Balance{bs.Assets, bs.Liabilities, bs.Equity} {
		for _, row := range rows {
			if row.Signed() != 0 && (keep == nil || keep(row.Account)) {
				out[row.Account] += row.Signed()
			}
		}
	}
	return out
}

// unitQuantities is each balance-sheet account's non-zero quantity of each
// unit over the posted lines up to asOf, debit-side positive, for the
// accounts keep accepts.
func unitQuantities(journals []book.Journal, types map[string]book.AccountType, asOf time.Time, keep func(string) bool) map[[2]string]int64 {
	out := map[[2]string]int64{}
	for _, j := range journals {
		if j.Status != book.StatusPosted || j.Date.After(asOf) {
			continue
		}
		for _, l := range j.Lines {
			switch t := accounting.Classify(l.Account, types); {
			case l.Unit == "", t == book.AccountIncome, t == book.AccountExpense, !keep(l.Account):
				continue
			}
			k := [2]string{l.Account, l.Unit}
			if l.Side == book.SideCredit {
				out[k] -= l.Quantity
			} else {
				out[k] += l.Quantity
			}
			if out[k] == 0 {
				delete(out, k)
			}
		}
	}
	return out
}
