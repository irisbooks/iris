package validate

import (
	"math"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

func TestAssetScheduleLimitsAndOverflowingTotals(t *testing.T) {
	a := scheduledAsset()
	a.UsefulLifeMonths = math.MaxInt
	if !hasCode(a, bookmsg.AssetScheduleLimit) {
		t.Fatal("unbounded useful life accepted")
	}
	a = scheduledAsset()
	a.Schedule = make([]book.ScheduleRow, book.MaxAssetScheduleRows+1)
	if !hasCode(a, bookmsg.AssetScheduleLimit) {
		t.Fatal("unbounded recorded rows accepted")
	}
	// These positive amounts wrap to 1 in int64, which used to equal the
	// declared depreciable basis and evade the total check.
	a = scheduledAsset()
	a.AcquisitionCost, a.SalvageValue = 1, 0
	a.Schedule = []book.ScheduleRow{
		{Period: book.NewMonth(2027, 3), Amount: math.MaxInt64},
		{Period: book.NewMonth(2028, 3), Amount: math.MaxInt64},
		{Period: book.NewMonth(2029, 3), Amount: 3},
	}
	if !hasCode(a, bookmsg.AssetScheduleTotalMismatch) {
		t.Fatal("wrapping total accepted")
	}
	for _, issue := range StructuralAssetIssues(a, 0) {
		if issue.MsgCode == bookmsg.AssetScheduleTotalMismatch && !strings.Contains(issue.Localize("en"), "18446744073709551617") {
			t.Fatal("exact total lost", issue)
		}
	}
}
