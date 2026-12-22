package accounting

import (
	"fmt"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/money"
)

// Totals adds up the size of every amount in a book's journals, debits and
// credits alike. Every figure in a statement (a balance, a subtotal, a net, a
// running balance) is a sum or difference of some of those amounts, so while
// Totals holds no statement can overflow, and they add without checking.
type Totals struct{ sum int64 }

// TotalsError says the journals' amounts add up to more than iris can hold.
// FilePath is the first entry past the limit, and "" when what was added up
// wasn't entries.
type TotalsError struct{ FilePath string }

func (e *TotalsError) Error() string {
	if e.FilePath == "" {
		return "the book's amounts add up to more than iris can calculate exactly; check its amounts"
	}
	return fmt.Sprintf("%s: with this entry, the book's amounts add up to more than iris can calculate exactly; check its amounts", e.FilePath)
}

func (e *TotalsError) Unwrap() error { return money.ErrOverflow }

// Add counts one journal's lines. After an error the total no longer covers
// the journals.
func (t *Totals) Add(j book.Journal) error {
	return t.countLines(j.FilePath, j.Lines)
}

func (t *Totals) countLines(filePath string, lines []book.JournalLine) error {
	for _, l := range lines {
		if t.count(l.Debit, l.Credit) != nil {
			return &TotalsError{FilePath: filePath}
		}
	}
	return nil
}

func (t *Totals) count(amounts ...int64) (err error) {
	for _, amount := range amounts {
		if amount < 0 {
			t.sum, err = money.Sub(t.sum, amount)
		} else {
			t.sum, err = money.Add(t.sum, amount)
		}
		if err != nil {
			return &TotalsError{}
		}
	}
	return nil
}

// CheckTotals reports whether statements over journals can be added up. What
// reads journals for a report asks it once, before building any.
func CheckTotals(journals []book.Journal) error {
	var t Totals
	for _, j := range journals {
		if err := t.Add(j); err != nil {
			return err
		}
	}
	return nil
}

// totalsDiagnostics is for a statement built from journals nobody checked: a
// statement whose figures may have wrapped says so, and is never balanced.
func totalsDiagnostics(journals []book.Journal) []Diagnostic {
	return overflowDiagnostics(CheckTotals(journals))
}

func overflowDiagnostics(err error) []Diagnostic {
	if err == nil {
		return nil
	}
	return []Diagnostic{{Code: DiagAmountOverflow, Message: "The figures are wrong: " + err.Error()}}
}
