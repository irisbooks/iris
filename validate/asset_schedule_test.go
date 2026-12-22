package validate

import (
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

// scheduledAsset is a known-good recorded-schedule asset: two annual
// rows summing to cost - salvage, inside a 96-month life.
func scheduledAsset() book.Asset {
	return book.Asset{
		Name:                           "Lathe",
		AcquisitionDate:                book.NewDate(2026, 4, 1),
		AcquisitionCost:                1_000_000,
		SalvageValue:                   1,
		UsefulLifeMonths:               96,
		Method:                         book.AssetMethodDecliningBalance,
		AssetAccount:                   "資産:工具器具備品",
		DepreciationExpenseAccount:     "費用:減価償却費",
		AccumulatedDepreciationAccount: "資産:減価償却累計額",
		Schedule: []book.ScheduleRow{
			{Period: book.NewMonth(2027, 3), Amount: 600_000},
			{Period: book.NewMonth(2028, 3), Amount: 399_999},
		},
	}
}

func codesFor(a book.Asset) []string {
	var out []string
	for _, i := range StructuralAssetIssues(a, 0) {
		out = append(out, string(i.MsgCode))
	}
	return out
}

func hasCode(a book.Asset, code bookmsg.Code) bool {
	for _, i := range StructuralAssetIssues(a, 0) {
		if i.MsgCode == code {
			return true
		}
	}
	return false
}

func TestSchedule_ValidTablePasses(t *testing.T) {
	if issues := StructuralAssetIssues(scheduledAsset(), 0); len(issues) > 0 {
		t.Fatalf("expected clean, got %v", codesFor(scheduledAsset()))
	}
}

func TestSchedule_TotalMustTieToCostMinusSalvage(t *testing.T) {
	a := scheduledAsset()
	a.Schedule[1].Amount = 399_998 // one yen short
	if !hasCode(a, bookmsg.AssetScheduleTotalMismatch) {
		t.Errorf("expected total mismatch, got %v", codesFor(a))
	}
}

// A disposed asset's table stops at disposal, so it falls short of
// cost − salvage by the disposal book value. That is the correct table,
// not a mismatch; only overshooting the depreciable amount is refused.
func TestSchedule_DisposedTableMayFallShort(t *testing.T) {
	a := scheduledAsset()
	a.Disposal = &book.Disposal{Date: book.NewDate(2027, 10, 31), Proceeds: 100_000}
	a.Schedule = []book.ScheduleRow{
		{Period: book.NewMonth(2027, 3), Amount: 600_000},
		{Period: book.NewMonth(2027, 10), Amount: 140_000}, // 月割 7/12 of the second year
	}
	if issues := StructuralAssetIssues(a, 0); len(issues) > 0 {
		t.Fatalf("expected clean, got %v", codesFor(a))
	}

	a.Schedule[1].Amount = 400_000 // 1,000,000 against a 999,999 depreciable amount
	if !hasCode(a, bookmsg.AssetScheduleExceedsTotal) {
		t.Errorf("expected exceeds-total, got %v", codesFor(a))
	}
	if hasCode(a, bookmsg.AssetScheduleTotalMismatch) {
		t.Errorf("disposed asset must not report the exact-total mismatch, got %v", codesFor(a))
	}
}

func TestSchedule_RejectsMalformedRows(t *testing.T) {
	cases := []struct {
		name  string
		mutue func(*book.Asset)
		want  bookmsg.Code
	}{
		{"descending", func(a *book.Asset) {
			a.Schedule[0].Period = book.NewMonth(2029, 3)
		}, bookmsg.AssetScheduleNotAscending},
		{"duplicate period", func(a *book.Asset) {
			a.Schedule[1].Period = book.NewMonth(2027, 3)
		}, bookmsg.AssetScheduleNotAscending},
		{"negative amount", func(a *book.Asset) {
			a.Schedule[0].Amount = -1
			a.Schedule[1].Amount = 1_000_000
		}, bookmsg.AssetScheduleAmountNegative},
		{"before acquisition", func(a *book.Asset) {
			a.Schedule[0].Period = book.NewMonth(2026, 1)
		}, bookmsg.AssetScheduleBeforeAcquisition},
		{"past useful life", func(a *book.Asset) {
			a.Schedule[1].Period = book.NewMonth(2040, 3)
		}, bookmsg.AssetScheduleBeyondLife},
		{"after disposal", func(a *book.Asset) {
			a.Disposal = &book.Disposal{Date: book.NewDate(2027, 6, 30), Proceeds: 0}
		}, bookmsg.AssetScheduleAfterDisposal},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := scheduledAsset()
			c.mutue(&a)
			if !hasCode(a, c.want) {
				t.Errorf("expected %s, got %v", c.want, codesFor(a))
			}
		})
	}
}

func TestSchedule_RejectedOnExpensed(t *testing.T) {
	a := scheduledAsset()
	a.Method = book.AssetMethodExpensed
	a.UsefulLifeMonths = 0
	if !hasCode(a, bookmsg.AssetScheduleForExpensed) {
		t.Errorf("expected schedule-for-expensed, got %v", codesFor(a))
	}
}

// TestSchedule_BlindToMistimedSwitch is the documented limit of this
// validator, pinned so nobody later mistakes the totals check for a
// correctness check. Both tables below are well-formed and both sum to
// cost - salvage; only one has the switch in the right period. The
// validator cannot tell them apart — which is why the engine exposes
// DecliningTable / StraightLineTable rather than leaving the agent to
// do carry-forward arithmetic by hand.
func TestSchedule_BlindToMistimedSwitch(t *testing.T) {
	base := scheduledAsset()
	base.UsefulLifeMonths = 60

	// Switch after one declining period, tail flat over four.
	onTime := base
	onTime.Schedule = []book.ScheduleRow{
		{Period: book.NewMonth(2027, 3), Amount: 250_000},
		{Period: book.NewMonth(2028, 3), Amount: 187_500},
		{Period: book.NewMonth(2029, 3), Amount: 187_500},
		{Period: book.NewMonth(2030, 3), Amount: 187_500},
		{Period: book.NewMonth(2031, 3), Amount: 187_499},
	}

	// Same asset, switch a period late. Different per-year amounts —
	// which is what reaches the 申告書 — same total.
	late := base
	late.Schedule = []book.ScheduleRow{
		{Period: book.NewMonth(2027, 3), Amount: 250_000},
		{Period: book.NewMonth(2028, 3), Amount: 187_500},
		{Period: book.NewMonth(2029, 3), Amount: 140_625},
		{Period: book.NewMonth(2030, 3), Amount: 210_937},
		{Period: book.NewMonth(2031, 3), Amount: 210_937},
	}

	for name, a := range map[string]book.Asset{"on-time": onTime, "mistimed": late} {
		if issues := StructuralAssetIssues(a, 0); len(issues) > 0 {
			t.Errorf("%s: expected the validator to accept it, got %v", name, codesFor(a))
		}
	}
}

// TestSchedule_ParsesFromFrontmatter proves the block survives the real
// write boundary, not just an in-memory struct.
func TestSchedule_ParsesFromFrontmatter(t *testing.T) {
	body := []byte(`---
schema_version: 1
name: "Lathe"
acquisition_date: 2026-04-01
acquisition_cost: 1000000
salvage_value: 1
useful_life_months: 96
method: declining_balance
declining_rate: 208
schedule:
  - period: 2027-03
    amount: 600000
  - period: 2028-03
    amount: 399999
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
---
`)
	pp, err := validateAsset("assets/2026/lathe.md", body, 0)
	if err != nil {
		t.Fatalf("expected pass, got %v", err)
	}
	if got := len(pp.Asset.Schedule); got != 2 {
		t.Fatalf("parsed %d schedule rows, want 2", got)
	}
	if got := pp.Asset.Schedule[0].Period.Format("2006-01"); got != "2027-03" {
		t.Errorf("row 0 period = %s, want 2027-03", got)
	}
	if got := pp.Asset.Schedule[1].Amount; got != 399_999 {
		t.Errorf("row 1 amount = %d, want 399999", got)
	}
}

// TestSchedule_RejectsFullDateInPeriod keeps YYYY-MM-DD from being
// silently truncated to a month — a row names a period, and a dropped
// day would hide a shape mistake.
func TestSchedule_RejectsFullDateInPeriod(t *testing.T) {
	body := []byte(`---
schema_version: 1
name: "Lathe"
acquisition_date: 2026-04-01
acquisition_cost: 1000000
salvage_value: 1
useful_life_months: 96
method: straight_line
schedule:
  - period: 2027-03-31
    amount: 999999
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
---
`)
	if _, err := validateAsset("assets/2026/lathe.md", body, 0); err == nil {
		t.Fatal("expected a parse error for a full date in period")
	} else if !strings.Contains(err.Error(), "2027-03-31") {
		t.Logf("error text (informational): %v", err)
	}
}

// TestSchedule_RequiredForDecliningBalance: the engine has no
// declining-balance math, so the label demands a recorded table.
func TestSchedule_RequiredForDecliningBalance(t *testing.T) {
	a := scheduledAsset()
	if hasCode(a, bookmsg.AssetScheduleRequired) {
		t.Errorf("a recorded schedule satisfies declining_balance, got %v", codesFor(a))
	}
	a.Schedule = nil
	if !hasCode(a, bookmsg.AssetScheduleRequired) {
		t.Errorf("declining_balance without a schedule must be refused, got %v", codesFor(a))
	}
}
