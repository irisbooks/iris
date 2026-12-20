package asset

import (
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
)

// fixtureAsset builds a straight_line MacBook example for reuse.
func fixtureAsset(method book.AssetMethod, life int) book.Asset {
	return book.Asset{
		Name:                           "MacBook",
		AcquisitionDate:                book.NewDate(2026, 4, 15),
		AcquisitionCost:                480000,
		SalvageValue:                   1,
		UsefulLifeMonths:               life,
		Method:                         method,
		AssetAccount:                   "資産:工具器具備品",
		DepreciationExpenseAccount:     "費用:減価償却費",
		AccumulatedDepreciationAccount: "資産:減価償却累計額",
	}
}

func TestStraightLine_AccumulatedEqualsTotal(t *testing.T) {
	a := fixtureAsset(book.AssetMethodStraightLine, 48)
	s, err := ComputeSchedule(a)
	if err != nil {
		t.Fatalf("compute: %v", err)
	}
	if len(s.Entries) != 48 {
		t.Fatalf("len(Entries) = %d, want 48", len(s.Entries))
	}
	last := s.Entries[len(s.Entries)-1]
	if last.Accumulated != a.AcquisitionCost-a.SalvageValue {
		t.Errorf("final Accumulated = %d, want %d (cost-salvage)", last.Accumulated, a.AcquisitionCost-a.SalvageValue)
	}
	if last.BookValue != a.SalvageValue {
		t.Errorf("final BookValue = %d, want %d (salvage)", last.BookValue, a.SalvageValue)
	}
	// Total depreciable 479999 / 48 = 9999 base + residual 47 → last month is 10046.
	if s.Entries[0].Amount != 9999 {
		t.Errorf("first month amount = %d, want 9999", s.Entries[0].Amount)
	}
	if s.Entries[len(s.Entries)-1].Amount != 9999+47 {
		t.Errorf("last month amount = %d, want %d", s.Entries[len(s.Entries)-1].Amount, 9999+47)
	}
}

func TestStraightLine_FirstPeriodIsAcquisitionMonth(t *testing.T) {
	a := fixtureAsset(book.AssetMethodStraightLine, 12)
	s, _ := ComputeSchedule(a)
	if !s.Entries[0].Period.Equal(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("first entry period = %s, want 2026-04-01", s.Entries[0].Period)
	}
}

// TestDecliningBalance_RequiresSchedule pins that the engine has no
// declining-balance math: without a recorded table the method errors,
// with one the table is emitted verbatim.
func TestDecliningBalance_RequiresSchedule(t *testing.T) {
	a := fixtureAsset(book.AssetMethodDecliningBalance, 48)
	if _, err := ComputeSchedule(a); err == nil {
		t.Fatal("declining_balance without a schedule should error")
	}
	a.Schedule = []book.ScheduleRow{
		{Period: book.NewMonth(2027, 3), Amount: 300_000},
		{Period: book.NewMonth(2028, 3), Amount: 179_999},
	}
	s, err := ComputeSchedule(a)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Entries) != 2 || s.Entries[1].BookValue != 1 {
		t.Errorf("recorded schedule not used verbatim: %+v", s.Entries)
	}
}

// An expensed asset is one write-off row: the whole cost in the
// acquisition month, which is what `iris asset depreciate` books and
// what period_dep reports for the acquisition fiscal year.
func TestExpensed_SingleWriteOffRow(t *testing.T) {
	a := fixtureAsset(book.AssetMethodExpensed, 0)
	a.AcquisitionCost = 280000
	a.SalvageValue = 0
	s, err := ComputeSchedule(a)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Entries) != 1 {
		t.Fatalf("expensed schedule has %d entries, want 1", len(s.Entries))
	}
	e := s.Entries[0]
	if !e.Period.Equal(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)) || e.Amount != 280000 || e.BookValue != 0 {
		t.Errorf("write-off row = %+v, want 2026-04 / 280000 / book value 0", e)
	}
	if got, _ := MonthlyDepreciation(a, time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC)); got != 280000 {
		t.Errorf("MonthlyDepreciation(acquisition month) = %d, want 280000", got)
	}
	if got, _ := MonthlyDepreciation(a, time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC)); got != 0 {
		t.Errorf("MonthlyDepreciation(next month) = %d, want 0", got)
	}
}

func TestDisposal_TruncatesSchedule(t *testing.T) {
	a := fixtureAsset(book.AssetMethodStraightLine, 48)
	disposal := book.NewDate(2027, 3, 31) // 12 months after April 2026 acquisition
	a.Disposal = &book.Disposal{Date: disposal, Proceeds: 50000}
	s, _ := ComputeSchedule(a)
	if len(s.Entries) != 12 {
		t.Errorf("len(Entries) = %d, want 12 (truncated to disposal month)", len(s.Entries))
	}
}

// Disposal ends the schedule early; it must not re-spread the whole
// depreciable amount over the shortened life. ¥479,999 over 48 months
// is ¥9,999/month, so 12 months accumulate ¥119,988 — not the full
// amount (which a truncated divisor would book at 4× the charge).
func TestDisposal_KeepsFullLifeMonthlyCharge(t *testing.T) {
	a := fixtureAsset(book.AssetMethodStraightLine, 48)
	a.Disposal = &book.Disposal{Date: book.NewDate(2027, 3, 31), Proceeds: 50000}
	s, err := ComputeSchedule(a)
	if err != nil {
		t.Fatalf("compute: %v", err)
	}
	if len(s.Entries) != 12 {
		t.Fatalf("len(Entries) = %d, want 12", len(s.Entries))
	}
	for i, e := range s.Entries {
		if e.Amount != 9999 {
			t.Fatalf("entry %d amount = %d, want 9999 (full-life monthly charge)", i, e.Amount)
		}
	}
	last := s.Entries[len(s.Entries)-1]
	if last.Accumulated != 119988 {
		t.Errorf("accumulated at disposal = %d, want 119988", last.Accumulated)
	}
	if last.BookValue != 480000-119988 {
		t.Errorf("book value at disposal = %d, want %d", last.BookValue, 480000-119988)
	}
}

// A disposal in the final life month still books the residual, so the
// asset leaves the books at salvage.
func TestDisposal_InFinalLifeMonth_KeepsResidual(t *testing.T) {
	a := fixtureAsset(book.AssetMethodStraightLine, 48)
	a.Disposal = &book.Disposal{Date: book.NewDate(2030, 3, 31)} // month 48
	s, err := ComputeSchedule(a)
	if err != nil {
		t.Fatalf("compute: %v", err)
	}
	if len(s.Entries) != 48 {
		t.Fatalf("len(Entries) = %d, want 48", len(s.Entries))
	}
	if got := s.Entries[47].Amount; got != 9999+47 {
		t.Errorf("final amount = %d, want 10046 (9999 + residual 47)", got)
	}
	bv, ok, err := DisposalBookValue(a)
	if err != nil || !ok || bv != 1 {
		t.Errorf("DisposalBookValue = %d, %v, %v; want 1 (salvage), true, nil", bv, ok, err)
	}
}

// The reporting figures around a disposal: accumulated stops growing at
// disposal, book value is 0 from the disposal month on, and the carrying
// amount at disposal is what is left of cost.
func TestDisposal_ReportingFigures(t *testing.T) {
	a := fixtureAsset(book.AssetMethodStraightLine, 48)
	a.Disposal = &book.Disposal{Date: book.NewDate(2027, 3, 31), Proceeds: 50000}
	at := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

	if bv, _ := BookValue(a, at(2027, 2, 28)); bv != 480000-9999*11 {
		t.Errorf("BookValue month before disposal = %d, want %d", bv, 480000-9999*11)
	}
	if bv, _ := BookValue(a, at(2027, 3, 31)); bv != 0 {
		t.Errorf("BookValue at end of disposal month = %d, want 0", bv)
	}
	for _, asOf := range []time.Time{at(2027, 3, 31), at(2028, 1, 1)} {
		if acc, _ := Accumulated(a, asOf); acc != 119988 {
			t.Errorf("Accumulated(%s) = %d, want 119988", asOf.Format("2006-01-02"), acc)
		}
	}
	bv, ok, err := DisposalBookValue(a)
	if err != nil || !ok || bv != 360012 {
		t.Errorf("DisposalBookValue = %d, %v, %v; want 360012, true, nil", bv, ok, err)
	}

	a.Disposal = nil
	if _, ok, _ := DisposalBookValue(a); ok {
		t.Error("DisposalBookValue on an undisposed asset reported ok")
	}
}

// Expensed assets count their full cost as written off from the
// acquisition month, consistent with BookValue reporting 0.
func TestExpensed_Accumulated(t *testing.T) {
	a := fixtureAsset(book.AssetMethodExpensed, 0)
	a.AcquisitionCost = 280000
	a.SalvageValue = 0
	if acc, _ := Accumulated(a, time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)); acc != 0 {
		t.Errorf("pre-acquisition Accumulated = %d, want 0", acc)
	}
	if acc, _ := Accumulated(a, time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC)); acc != 280000 {
		t.Errorf("Accumulated = %d, want 280000", acc)
	}
}

func TestMonthlyDepreciation_BeforeAndAfterLife(t *testing.T) {
	a := fixtureAsset(book.AssetMethodStraightLine, 12)
	before, _ := MonthlyDepreciation(a, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC))
	if before != 0 {
		t.Errorf("pre-acquisition month should be 0, got %d", before)
	}
	during, _ := MonthlyDepreciation(a, time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC))
	if during == 0 {
		t.Errorf("during-life month should be > 0")
	}
	after, _ := MonthlyDepreciation(a, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	if after != 0 {
		t.Errorf("post-life month should be 0, got %d", after)
	}
}

func TestBookValue_PreAcquisition_IsZero(t *testing.T) {
	a := fixtureAsset(book.AssetMethodStraightLine, 12)
	bv, _ := BookValue(a, time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC))
	if bv != 0 {
		t.Errorf("pre-acquisition BookValue = %d, want 0", bv)
	}
}

func TestBookValue_PostDisposal_IsZero(t *testing.T) {
	a := fixtureAsset(book.AssetMethodStraightLine, 48)
	a.Disposal = &book.Disposal{Date: book.NewDate(2027, 3, 31), Proceeds: 50000}
	bv, _ := BookValue(a, time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC))
	if bv != 0 {
		t.Errorf("post-disposal BookValue = %d, want 0", bv)
	}
}

func TestBookValue_DuringLife_DecreasesMonotonically(t *testing.T) {
	a := fixtureAsset(book.AssetMethodStraightLine, 12)
	a.AcquisitionCost = 120000
	a.SalvageValue = 0
	prev := int64(-1)
	for i := 0; i < 12; i++ {
		asOf := time.Date(2026, time.Month(4+i), 28, 0, 0, 0, 0, time.UTC)
		bv, _ := BookValue(a, asOf)
		if prev >= 0 && bv > prev {
			t.Errorf("BookValue rose at i=%d: prev=%d cur=%d", i, prev, bv)
		}
		prev = bv
	}
	// After 12 months, should be 0 (salvage).
	final, _ := BookValue(a, time.Date(2027, 3, 31, 0, 0, 0, 0, time.UTC))
	if final != 0 {
		t.Errorf("BookValue at FY-end = %d, want 0", final)
	}
}

func TestExpensed_BookValue_IsZero(t *testing.T) {
	a := fixtureAsset(book.AssetMethodExpensed, 0)
	a.AcquisitionCost = 280000
	a.SalvageValue = 0
	bv, _ := BookValue(a, time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC))
	if bv != 0 {
		t.Errorf("expensed BookValue = %d, want 0 (fully expensed at acquisition)", bv)
	}
}

func TestResolveMethod_UnknownErrors(t *testing.T) {
	_, err := ResolveMethod("nonsense")
	if err == nil {
		t.Error("expected error for unknown method")
	}
}

func TestSchedule_NonPositiveTotal_Empty(t *testing.T) {
	a := fixtureAsset(book.AssetMethodStraightLine, 12)
	a.AcquisitionCost = 100
	a.SalvageValue = 100 // total depreciable = 0
	s, _ := ComputeSchedule(a)
	if len(s.Entries) != 0 {
		t.Errorf("zero-depreciable schedule should be empty, got %d entries", len(s.Entries))
	}
}
