package asset

import (
	"fmt"
	"github.com/irisbooks/iris/book"
)

// Keep the v1 integer-overflow semantics for integrity replay only. New
// calculations use v2. Validate scalar arguments and host work limits through
// the current implementation before running this bounded historical loop.
func decliningTableV1(basis int64, rateBP, periods int, salvage int64, start book.Month, stepMonths int, rounding Rounding) ([]book.ScheduleRow, error) {
	if _, err := DecliningTable(basis, rateBP, periods, salvage, start, stepMonths, rounding); err != nil {
		return nil, err
	}
	target := basis - salvage
	rows := make([]book.ScheduleRow, 0, periods)
	var accumulated int64
	for i := 0; i < periods; i++ {
		amount := divRound((basis-accumulated)*int64(rateBP), DecliningRateScale, rounding)
		if accumulated+amount > target {
			amount = target - accumulated
		}
		if amount < 0 {
			amount = 0
		}
		accumulated += amount
		rows = append(rows, book.ScheduleRow{Period: addMonths(start, i*stepMonths), Amount: amount})
	}
	return rows, nil
}

func flatTableV1(basis, amountPerRow, salvage int64, start book.Month, stepMonths int) ([]book.ScheduleRow, error) {
	if _, err := FlatTable(basis, amountPerRow, salvage, start, stepMonths); err != nil {
		return nil, err
	}
	target := basis - salvage
	var rows []book.ScheduleRow
	var accumulated int64
	for i := 0; accumulated < target; i++ {
		if err := checkTableBounds(i+1, start, stepMonths); err != nil {
			return nil, fmt.Errorf("asset: historical flat_table@1 cannot finish within host bounds: %w", err)
		}
		amount := amountPerRow
		if accumulated+amount > target {
			amount = target - accumulated
		}
		accumulated += amount
		rows = append(rows, book.ScheduleRow{Period: addMonths(start, i*stepMonths), Amount: amount})
	}
	return rows, nil
}
