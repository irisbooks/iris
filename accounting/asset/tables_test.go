package asset

import (
	"testing"

	"github.com/irisbooks/iris/book"
)

func sumRows(rows []book.ScheduleRow) int64 {
	var t int64
	for _, r := range rows {
		t += r.Amount
	}
	return t
}

func TestStraightLineTable_SumsExactlyAndCarriesRemainder(t *testing.T) {
	// 100,000 over 3 months leaves a remainder of 1 that must land on
	// the final row, not vanish.
	rows, err := StraightLineTable(100_000, 3, 1, book.NewMonth(2027, 3), 1, RoundFloor)
	if err != nil {
		t.Fatalf("StraightLineTable: %v", err)
	}
	if got, want := sumRows(rows), int64(99_999); got != want {
		t.Errorf("total = %d, want %d", got, want)
	}
	if got := rows[2].Amount; got != 33_333 {
		t.Errorf("final row = %d, want 33333 (33333 + remainder 0)", got)
	}
	for i, want := range []string{"2027-03", "2027-04", "2027-05"} {
		if got := rows[i].Period.Format("2006-01"); got != want {
			t.Errorf("row %d period = %s, want %s", i, got, want)
		}
	}
}

// TestDecliningTable_IsPureSeries pins that the last row is NOT forced
// onto salvage. A head that swallowed the whole basis would leave a
// two-phase tail with nothing to depreciate, and a standalone table
// that self-balanced would misstate an incomplete schedule as complete.
func TestDecliningTable_IsPureSeries(t *testing.T) {
	rows, err := DecliningTable(1_000_000, 5000, 4, 1, book.NewMonth(2027, 3), 1, RoundFloor)
	if err != nil {
		t.Fatalf("DecliningTable: %v", err)
	}
	for i, want := range []int64{500_000, 250_000, 125_000, 62_500} {
		if rows[i].Amount != want {
			t.Errorf("row %d = %d, want %d", i, rows[i].Amount, want)
		}
	}
	// Deliberately short of (cost - salvage): the remainder is the
	// tail's job, and the validator flags a table that stops here.
	if got, want := sumRows(rows), int64(937_500); got != want {
		t.Errorf("total = %d, want %d", got, want)
	}
}

// TestComposeTwoPhase is the JP 定率法 shape the primitives exist for:
// a declining head with salvage 0, then a straight-line tail on the
// residual that terminates on the 備忘価額. The engine never learns
// 保証率 — the caller decides the head is 2 periods long.
func TestComposeTwoPhase(t *testing.T) {
	const cost = 1_000_000
	head, err := DecliningTable(cost, 2500, 2, 0, book.NewMonth(2027, 3), 12, RoundFloor)
	if err != nil {
		t.Fatalf("head: %v", err)
	}
	residual := cost - sumRows(head)
	tail, err := StraightLineTable(residual, 3, 1, book.NewMonth(2029, 3), 12, RoundFloor)
	if err != nil {
		t.Fatalf("tail: %v", err)
	}
	rows := append(head, tail...)

	if got, want := sumRows(rows), int64(cost-1); got != want {
		t.Errorf("composed total = %d, want %d", got, want)
	}
	if len(rows) != 5 {
		t.Fatalf("composed rows = %d, want 5", len(rows))
	}
	// The tail is flat apart from the remainder — the signature of a
	// post-switch schedule.
	if tail[0].Amount != tail[1].Amount {
		t.Errorf("tail not flat: %d vs %d", tail[0].Amount, tail[1].Amount)
	}
}

func TestTablesRejectBadInput(t *testing.T) {
	start := book.NewMonth(2027, 3)
	cases := []struct {
		name string
		fn   func() error
	}{
		{"declining zero basis", func() error { _, e := DecliningTable(0, 5000, 4, 0, start, 1, RoundFloor); return e }},
		{"declining zero rate", func() error { _, e := DecliningTable(1000, 0, 4, 0, start, 1, RoundFloor); return e }},
		{"declining zero periods", func() error { _, e := DecliningTable(1000, 5000, 0, 0, start, 1, RoundFloor); return e }},
		{"declining salvage over basis", func() error { _, e := DecliningTable(1000, 5000, 4, 2000, start, 1, RoundFloor); return e }},
		{"straight zero basis", func() error { _, e := StraightLineTable(0, 4, 0, start, 1, RoundFloor); return e }},
		{"straight zero periods", func() error { _, e := StraightLineTable(1000, 0, 0, start, 1, RoundFloor); return e }},
		{"straight salvage over basis", func() error { _, e := StraightLineTable(1000, 4, 2000, start, 1, RoundFloor); return e }},
		{"declining zero stride", func() error { _, e := DecliningTable(1000, 5000, 4, 0, start, 0, RoundFloor); return e }},
		{"straight zero stride", func() error { _, e := StraightLineTable(1000, 4, 0, start, 0, RoundFloor); return e }},
	}
	for _, c := range cases {
		if err := c.fn(); err == nil {
			t.Errorf("%s: expected error, got nil", c.name)
		}
	}
}

// TestRecordedScheduleIsAuthoritative pins that a recorded table wins
// over the method's own math and is emitted verbatim — no recompute,
// no disposal truncation.
func TestRecordedScheduleIsAuthoritative(t *testing.T) {
	a := book.Asset{
		Name:             "Lathe",
		AcquisitionDate:  book.NewDate(2026, 4, 1),
		AcquisitionCost:  1_000_000,
		SalvageValue:     1,
		UsefulLifeMonths: 96,
		Method:           book.AssetMethodStraightLine,
		Schedule: []book.ScheduleRow{
			{Period: book.NewMonth(2027, 3), Amount: 600_000},
			{Period: book.NewMonth(2028, 3), Amount: 399_999},
		},
	}
	s, err := ComputeSchedule(a)
	if err != nil {
		t.Fatalf("ComputeSchedule: %v", err)
	}
	if len(s.Entries) != 2 {
		t.Fatalf("entries = %d, want 2 (recorded rows, not 96 computed months)", len(s.Entries))
	}
	if s.Entries[0].Amount != 600_000 {
		t.Errorf("entry 0 amount = %d, want 600000", s.Entries[0].Amount)
	}
	if got, want := s.Entries[1].Accumulated, int64(999_999); got != want {
		t.Errorf("accumulated = %d, want %d", got, want)
	}
	if got, want := s.Entries[1].BookValue, int64(1); got != want {
		t.Errorf("closing book value = %d, want %d", got, want)
	}

	// BookValue walks the recorded entries the same way it walks
	// computed ones.
	bv, err := BookValue(a, book.NewDate(2027, 3, 31).Time)
	if err != nil {
		t.Fatalf("BookValue: %v", err)
	}
	if bv != 400_000 {
		t.Errorf("BookValue after first recorded row = %d, want 400000", bv)
	}
}

// TestFlatTable_FixedChargeThenRemainder pins the post-switch tail shape:
// every row carries the prescribed charge verbatim (what 別表16(2)
// shows) and only the last row is short.
func TestFlatTable_FixedChargeThenRemainder(t *testing.T) {
	// JP 8-year 定率法 tail: 改定取得価額 237,306 × 改定償却率 0.334
	// = 79,260/yr, terminating on the 備忘価額 1 円.
	rows, err := FlatTable(237_306, 79_260, 1, book.NewMonth(2032, 3), 12)
	if err != nil {
		t.Fatalf("FlatTable: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	for i, want := range []int64{79_260, 79_260, 78_785} {
		if rows[i].Amount != want {
			t.Errorf("row %d = %d, want %d", i, rows[i].Amount, want)
		}
	}
	if got, want := sumRows(rows), int64(237_305); got != want {
		t.Errorf("total = %d, want %d (basis - salvage)", got, want)
	}
	for i, want := range []string{"2032-03", "2033-03", "2034-03"} {
		if got := rows[i].Period.Format("2006-01"); got != want {
			t.Errorf("row %d period = %s, want %s", i, got, want)
		}
	}
}

func TestFlatTable_RejectsBadInput(t *testing.T) {
	start := book.NewMonth(2032, 3)
	cases := []struct {
		name string
		fn   func() error
	}{
		{"zero basis", func() error { _, e := FlatTable(0, 100, 0, start, 12); return e }},
		{"zero charge", func() error { _, e := FlatTable(1000, 0, 0, start, 12); return e }},
		{"salvage over basis", func() error { _, e := FlatTable(1000, 100, 2000, start, 12); return e }},
		{"zero stride", func() error { _, e := FlatTable(1000, 100, 0, start, 0); return e }},
	}
	for _, c := range cases {
		if err := c.fn(); err == nil {
			t.Errorf("%s: expected error, got nil", c.name)
		}
	}
}

// TestRounding pins the three conventions on the same inputs: 100,000
// over 3 rows is 33,333.33 per row — floor carries the remainder to the
// last row, half_up and ceil settle up and trim the last row.
func TestRounding(t *testing.T) {
	start := book.NewMonth(2027, 3)
	cases := []struct {
		r    Rounding
		want []int64
	}{
		{RoundFloor, []int64{33_333, 33_333, 33_334}},
		{RoundHalfUp, []int64{33_333, 33_333, 33_334}},
		{RoundCeil, []int64{33_334, 33_334, 33_332}},
	}
	for _, c := range cases {
		rows, err := StraightLineTable(100_000, 3, 0, start, 12, c.r)
		if err != nil {
			t.Fatalf("%s: %v", c.r, err)
		}
		for i, want := range c.want {
			if rows[i].Amount != want {
				t.Errorf("%s row %d = %d, want %d", c.r, i, rows[i].Amount, want)
			}
		}
		if sumRows(rows) != 100_000 {
			t.Errorf("%s: rows sum to %d, want 100000", c.r, sumRows(rows))
		}
	}
	// 1,000 × 0.0417 = 41.7: floor 41, half_up 42, ceil 42.
	for _, c := range []struct {
		r    Rounding
		want int64
	}{{RoundFloor, 41}, {RoundHalfUp, 42}, {RoundCeil, 42}} {
		rows, err := DecliningTable(1_000, 417, 1, 0, start, 12, c.r)
		if err != nil {
			t.Fatal(err)
		}
		if rows[0].Amount != c.want {
			t.Errorf("declining %s = %d, want %d", c.r, rows[0].Amount, c.want)
		}
	}
	if _, err := ParseRounding("bankers"); err == nil {
		t.Error("ParseRounding accepted an unknown mode")
	}
}
