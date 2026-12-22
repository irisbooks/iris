package asset

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/money"
)

// Every year of an asset's life rolls: opening + acquired − depreciation −
// disposed is the closing book value, which is the next year's opening one.
func TestRollForwardCarriesEachYearIntoTheNext(t *testing.T) {
	day := func(y int, m time.Month, d int) book.Date {
		return book.Date{Time: time.Date(y, m, d, 0, 0, 0, 0, time.UTC)}
	}
	base := book.Asset{Name: "Laptop", AcquisitionDate: day(2024, 6, 15), AcquisitionCost: 300001, Method: book.AssetMethodStraightLine, UsefulLifeMonths: 36}
	held, sold, soldSameYear, expensed := base, base, base, base
	sold.Disposal = &book.Disposal{Date: day(2025, 9, 10), Proceeds: 1000}
	soldSameYear.Disposal = &book.Disposal{Date: day(2024, 12, 31)}
	expensed.Method = book.AssetMethodExpensed

	for _, startMonth := range []int{1, 4} {
		var total Roll
		for name, a := range map[string]book.Asset{"held": held, "sold": sold, "sold in its first year": soldSameYear, "expensed": expensed} {
			var opening, depreciation, disposed int64
			for fy := 2022; fy < 2030; fy++ {
				start, end := book.FiscalYearRange(fy, startMonth)
				r, err := RollForward(a, start, end)
				if err != nil {
					t.Fatal(name, err)
				}
				if r.Opening != opening {
					t.Errorf("%s, FY%d from month %d: opens at %d; the year before closed at %d", name, fy, startMonth, r.Opening, opening)
				}
				if got := r.Opening + r.Acquired - r.Depreciation - r.Disposed; got != r.Closing {
					t.Errorf("%s, FY%d from month %d: rolls to %d, closes at %d", name, fy, startMonth, got, r.Closing)
				}
				depreciation += r.Depreciation
				disposed += r.Disposed
				if r.Accumulated != depreciation {
					t.Errorf("%s, FY%d from month %d: accumulated %d, charged so far %d", name, fy, startMonth, r.Accumulated, depreciation)
				}
				opening = r.Closing
				total = total.Add(r)
			}
			if depreciation+disposed != a.AcquisitionCost {
				t.Errorf("%s from month %d: %d charged and %d disposed of a cost of %d", name, startMonth, depreciation, disposed, a.AcquisitionCost)
			}
		}
		if got := total.Opening + total.Acquired - total.Depreciation - total.Disposed; got != total.Closing {
			t.Errorf("from month %d: the sum rolls to %d, closes at %d", startMonth, got, total.Closing)
		}
	}
}

func TestRollForwardReturnsTheScheduleError(t *testing.T) {
	start, end := book.FiscalYearRange(2026, 1)
	a := book.Asset{AcquisitionDate: book.Date{Time: start}, AcquisitionCost: 1000, Method: book.AssetMethodDecliningBalance, UsefulLifeMonths: 12}
	if r, err := RollForward(a, start, end); err == nil {
		t.Fatalf("a schedule with no rate table rolled to %+v", r)
	}
}

func TestCheckTotals(t *testing.T) {
	half := book.Asset{FilePath: "assets/a.md", AcquisitionCost: math.MaxInt64 / 2}
	last := book.Asset{FilePath: "assets/b.md", AcquisitionCost: 2}
	if err := CheckTotals([]book.Asset{half, half}); err != nil {
		t.Errorf("costs that fit: %v", err)
	}
	err := CheckTotals([]book.Asset{half, half, last})
	if !errors.Is(err, money.ErrOverflow) || !strings.HasPrefix(err.Error(), "assets/b.md:") {
		t.Errorf("CheckTotals = %v; want an overflow naming assets/b.md", err)
	}
}
