package export

import (
	"bytes"
	"math"
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
)

func TestAssetExportRefusesInvalidScheduleBeforeWritingResults(t *testing.T) {
	valid, invalid := macbookAsset(), macbookAsset()
	invalid.UsefulLifeMonths = math.MaxInt
	var out bytes.Buffer
	if err := WriteAssets(&out, []book.Asset{valid, invalid}, time.Time{}, time.Time{}, time.Time{}, 0); err == nil || out.Len() != 0 {
		t.Fatal("partial or successful zero-valued export", out.String(), err)
	}
}
