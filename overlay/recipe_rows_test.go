package overlay

import (
	"errors"
	"math"
	"testing"

	"github.com/irisbooks/iris/money"
)

// What reads a schedule adds its rows up, so rows that can't be are refused.
func TestScheduleRowsAddUp(t *testing.T) {
	rows := func(amounts ...int64) []any {
		var out []any
		for _, a := range amounts {
			out = append(out, map[string]any{"period": "2026-01", "amount": a})
		}
		return out
	}
	if got, err := rowsFromNative(rows(math.MaxInt64-1, 1)); err != nil || len(got) != 2 {
		t.Errorf("rows that fit: %v, %v", got, err)
	}
	if _, err := rowsFromNative(rows(math.MaxInt64, 1)); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("rows that don't: %v", err)
	}
}
