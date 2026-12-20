package asset

import (
	"math"
	"math/big"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
)

func TestNativeScheduleAndTableBoundsBeforeAllocation(t *testing.T) {
	start := book.NewMonth(2026, 1)
	for name, calculate := range map[string]func() error{
		"computed huge life": func() error {
			_, err := ComputeSchedule(fixtureAsset(book.AssetMethodStraightLine, math.MaxInt))
			return err
		},
		"recorded rows": func() error {
			a := fixtureAsset(book.AssetMethodStraightLine, 48)
			a.Schedule = make([]book.ScheduleRow, book.MaxAssetScheduleRows+1)
			_, err := ComputeSchedule(a)
			return err
		},
		"declining huge rows": func() error { _, err := DecliningTable(100, 5000, math.MaxInt, 0, start, 1, RoundFloor); return err },
		"straight huge rows":  func() error { _, err := StraightLineTable(100, math.MaxInt, 0, start, 1, RoundFloor); return err },
		"flat derived rows":   func() error { _, err := FlatTable(math.MaxInt64, 1, 0, start, 1); return err },
		"stride overflow":     func() error { _, err := StraightLineTable(100, 3, 0, start, math.MaxInt, RoundFloor); return err },
		"calendar end": func() error {
			_, err := DecliningTable(100, 5000, 2, 0, book.NewMonth(9999, 12), 1, RoundFloor)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := calculate(); err == nil {
				t.Fatal("unbounded native work accepted")
			}
		})
	}
	rows, err := StraightLineTable(10000, book.MaxAssetScheduleRows, 0, start, 1, RoundFloor)
	if err != nil || len(rows) != book.MaxAssetScheduleRows {
		t.Fatal("valid boundary rejected", len(rows), err)
	}
	schedule, err := ComputeSchedule(fixtureAsset(book.AssetMethodStraightLine, book.MaxAssetScheduleRows))
	if err != nil || len(schedule.Entries) != book.MaxAssetScheduleRows {
		t.Fatal("computed boundary rejected", err)
	}
}

func TestNativeTablesPreserveExactAmountsAtPostingLimit(t *testing.T) {
	start := book.NewMonth(2026, 1)
	for _, rounding := range []Rounding{RoundFloor, RoundHalfUp, RoundCeil} {
		rows, err := DecliningTable(math.MaxInt64, 9999, 2, 1, start, 1, rounding)
		if err != nil {
			t.Fatal(err)
		}
		product := new(big.Int).Mul(big.NewInt(math.MaxInt64), big.NewInt(9999))
		want, rem := new(big.Int), new(big.Int)
		want.QuoRem(product, big.NewInt(10000), rem)
		if rounding == RoundCeil && rem.Sign() > 0 || rounding == RoundHalfUp && rem.Int64() >= 5000 {
			want.Add(want, big.NewInt(1))
		}
		if rows[0].Amount != want.Int64() {
			t.Fatal("overflowed declining product", rounding, rows[0].Amount, want)
		}
	}
	for name, calculate := range map[string]func() ([]book.ScheduleRow, error){
		"flat carry":    func() ([]book.ScheduleRow, error) { return FlatTable(math.MaxInt64, math.MaxInt64-1, 0, start, 1) },
		"straight ceil": func() ([]book.ScheduleRow, error) { return StraightLineTable(math.MaxInt64, 3, 0, start, 1, RoundCeil) },
		"declining above 100 percent": func() ([]book.ScheduleRow, error) {
			return DecliningTable(math.MaxInt64, math.MaxInt, 2, 0, start, 1, RoundCeil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			rows, err := calculate()
			if err != nil {
				t.Fatal(err)
			}
			var total big.Int
			for _, row := range rows {
				if row.Amount < 0 {
					t.Fatal("negative charge", row)
				}
				total.Add(&total, big.NewInt(row.Amount))
			}
			if total.Cmp(big.NewInt(math.MaxInt64)) != 0 {
				t.Fatal("lost basis", &total)
			}
		})
	}
	a := fixtureAsset(book.AssetMethodStraightLine, 48)
	a.AcquisitionCost, a.SalvageValue = 1, 0
	a.Schedule = []book.ScheduleRow{{Amount: math.MaxInt64}, {Amount: math.MaxInt64}, {Amount: 3}}
	if _, err := ComputeSchedule(a); err == nil {
		t.Fatal("wrapping recorded amounts accepted")
	}
}

func TestPrimitiveIntegerArgumentsRejectAmbiguousAndInexactValues(t *testing.T) {
	for _, input := range []any{"12tail", "1.5", "1e3", math.Inf(1), math.NaN(), float64(1 << 63), float64(1 << 53)} {
		if value, ok := ArgInt(input); ok {
			t.Fatal("ambiguous or inexact argument accepted", input, value)
		}
	}
	for _, input := range []any{int64(math.MaxInt64), jsonx.Number("9223372036854775807"), "9223372036854775807"} {
		if value, ok := ArgInt(input); !ok || value != math.MaxInt64 {
			t.Fatal("exact argument refused", input, value)
		}
	}
}

func TestPrimitiveVersionsFreezeHistoricalArithmeticAndDecoding(t *testing.T) {
	args := map[string]any{"basis": int64(math.MaxInt64), "rate_bp": 5000, "periods": 1, "start": "2026-01"}
	old, err := CallPrimitiveVersion("declining_table", 1, args)
	if err != nil || len(old) != 1 || old[0].Amount != 0 {
		t.Fatal("v1 overflow arithmetic changed", old, err)
	}
	current, err := CallPrimitive("declining_table", args)
	if err != nil || current[0].Amount != math.MaxInt64/2 {
		t.Fatal("v2 arithmetic not selected", current, err)
	}
	legacyText := map[string]any{"basis": "100tail", "periods": 1, "start": "2026-01"}
	if rows, err := CallPrimitiveVersion("straight_line_table", 1, legacyText); err != nil || rows[0].Amount != 100 {
		t.Fatal("v1 decoder changed", rows, err)
	}
	if _, err := CallPrimitive("straight_line_table", legacyText); err == nil {
		t.Fatal("v2 accepted ambiguous integer text")
	}
	if _, err := CallPrimitiveVersion("declining_table", 99, args); err == nil {
		t.Fatal("unknown primitive version guessed")
	}
	if _, err := CallPrimitiveVersion("flat_table", 1, map[string]any{"basis": int64(math.MaxInt64), "amount_per_row": int64(math.MaxInt64 - 1), "start": "2026-01"}); err == nil {
		t.Fatal("nonterminating v1 arithmetic silently replaced with corrected rows")
	}
}
