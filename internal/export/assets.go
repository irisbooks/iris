package export

import (
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/irisbooks/iris/accounting/asset"
	"github.com/irisbooks/iris/book"
)

// AssetsHeader is the universal column set for the per-asset CSV.
// WriteAssets appends one column per extra field the assets carry (see
// extraAssetColumns), so overlay-defined fields reach the CSV without
// this package knowing any region's field names.
var AssetsHeader = []string{
	"name",
	"acquired",
	"method",
	"useful_life_months",
	"cost",
	"salvage_value",
	"opening_nbv",
	"period_dep",
	"closing_nbv",
	"accumulated",
	"disposal_date",
	"disposal_proceeds",
	"disposal_nbv",
	"asset_account",
	"depreciation_expense_account",
	"accumulated_depreciation_account",
}

// WriteAssets writes one row per asset to w. Assets are sorted by
// (acquisition date, name) for deterministic output.
//
// fyStart / fyEnd is the half-open FY window:
//   - both zero  → snapshot at asOf (or today if asOf is zero). period_dep
//     is total depreciation taken to date; opening_nbv =
//     acquisition_cost; closing_nbv = current book value.
//   - both set   → FY-scoped. opening_nbv at fyStart-1d; closing_nbv at
//     fyEnd-1d; period_dep is total depreciation entries
//     in [fyStart, fyEnd).
//
// accumulated is the depreciation taken through the window's end, and
// stops at disposal. A disposed asset's closing_nbv is 0 from the
// disposal month on; disposal_nbv is its carrying amount when it left
// the books, so opening_nbv − period_dep − disposal_nbv = closing_nbv
// for an asset disposed of within the window.
//
// scale controls decimal precision in the numeric columns (book.yaml.scale).
func WriteAssets(w io.Writer, assets []book.Asset, fyStart, fyEnd, asOf time.Time, scale int) error {
	sorted := make([]book.Asset, len(assets))
	copy(sorted, assets)
	sort.Slice(sorted, func(i, j int) bool {
		if !sorted[i].AcquisitionDate.Equal(sorted[j].AcquisitionDate.Time) {
			return sorted[i].AcquisitionDate.Before(sorted[j].AcquisitionDate.Time)
		}
		return sorted[i].Name < sorted[j].Name
	})
	if asOf.IsZero() {
		asOf = time.Now().UTC()
	}
	// Work out every figure before writing even the header. Invalid or excessive
	// native work is an error, never a successful CSV with invented zero values.
	figures := make([]assetFigures, len(sorted))
	for i, a := range sorted {
		var err error
		if figures[i], err = figuresFor(a, fyStart, fyEnd, asOf); err != nil {
			return fmt.Errorf("%s: %w", a.FilePath, err)
		}
	}
	if _, err := w.Write(utf8BOM); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	if !fyStart.IsZero() {
		label := fmt.Sprintf("FY %s — %s", fyStart.Format("2006-01-02"), fyEnd.AddDate(0, 0, -1).Format("2006-01-02"))
		if err := cw.Write([]string{"# scope", label}); err != nil {
			return err
		}
	} else {
		if err := cw.Write([]string{"# scope", "snapshot at " + asOf.Format("2006-01-02")}); err != nil {
			return err
		}
	}
	extras := extraAssetColumns(assets)
	header := append([]string{}, AssetsHeader...)
	for _, name := range extras {
		// Extra column names are frontmatter keys anyone writing assets/
		// chooses, so they get the same formula neutralization as values.
		header = append(header, textCell(name))
	}
	if err := cw.Write(header); err != nil {
		return err
	}

	for i, a := range sorted {
		f := figures[i]
		var disposalDate, disposalProceeds, disposalNBV string
		if a.Disposal != nil {
			disposalDate = a.Disposal.Date.Format("2006-01-02")
			disposalProceeds = book.FormatDecimalAmount(a.Disposal.Proceeds, scale)
			if f.disposed {
				disposalNBV = book.FormatDecimalAmount(f.disposal, scale)
			}
		}

		row := []string{
			textCell(a.Name),
			a.AcquisitionDate.Format("2006-01-02"),
			textCell(string(a.Method)),
			fmt.Sprintf("%d", a.UsefulLifeMonths),
			// Every value column is written, zeros included: an empty cell
			// reads as "unknown" to an auditor, not "nothing". Only the
			// disposal columns stay empty, and only when there's no disposal.
			book.FormatDecimalAmount(a.AcquisitionCost, scale),
			book.FormatDecimalAmount(a.SalvageValue, scale),
			book.FormatDecimalAmount(f.opening, scale),
			book.FormatDecimalAmount(f.depreciation, scale),
			book.FormatDecimalAmount(f.closing, scale),
			book.FormatDecimalAmount(f.accumulated, scale),
			disposalDate,
			disposalProceeds,
			disposalNBV,
			textCell(a.AssetAccount),
			textCell(a.DepreciationExpenseAccount),
			textCell(a.AccumulatedDepreciationAccount),
		}
		cells := extraAssetCells(a)
		for _, col := range extras {
			row = append(row, cells[col])
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// assetFigures is one row's calculated amounts. disposal is the carrying
// amount at disposal, when disposed.
type assetFigures struct {
	opening, depreciation, closing, accumulated, disposal int64
	disposed                                              bool
}

// figuresFor works out a's amounts over [fyStart, fyEnd), or, without a
// window, from acquisition to asOf.
func figuresFor(a book.Asset, fyStart, fyEnd, asOf time.Time) (f assetFigures, err error) {
	if !fyStart.IsZero() {
		roll, err := asset.RollForward(a, fyStart, fyEnd)
		if err != nil {
			return f, err
		}
		f.opening, f.depreciation, f.closing, f.accumulated = roll.Opening, roll.Depreciation, roll.Closing, roll.Accumulated
	} else {
		// BookValue and Accumulated answer zero before the acquisition month
		// without looking at the schedule.
		if _, err := asset.ComputeSchedule(a); err != nil {
			return f, err
		}
		f.opening = a.AcquisitionCost
		if f.closing, err = asset.BookValue(a, asOf); err != nil {
			return f, err
		}
		if f.accumulated, err = asset.Accumulated(a, asOf); err != nil {
			return f, err
		}
		f.depreciation = f.accumulated
	}
	f.disposal, f.disposed, err = asset.DisposalBookValue(a)
	return f, err
}

// extraAssetColumns lists the extra (non-universal) fields any asset
// carries, flattened to dotted paths and sorted, so the CSV stays
// rectangular. A book whose assets carry no extra field gets the
// universal header only.
func extraAssetColumns(assets []book.Asset) []string {
	seen := map[string]bool{}
	for _, a := range assets {
		for col := range extraAssetCells(a) {
			seen[col] = true
		}
	}
	cols := make([]string, 0, len(seen))
	for col := range seen {
		cols = append(cols, col)
	}
	sort.Strings(cols)
	return cols
}

// extraAssetCells flattens one asset's extra fields into cells keyed by
// dotted path (shoukyaku_shisanzei.exempt). Scalars only: a list is
// written as YAML-style flow text so nothing an overlay records is lost.
func extraAssetCells(a book.Asset) map[string]string {
	out := map[string]string{}
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		if m, ok := v.(map[string]any); ok {
			for k, child := range m {
				walk(prefix+"."+k, child)
			}
			return
		}
		out[prefix] = extraCell(v)
	}
	for k, v := range a.Extra {
		walk(k, v)
	}
	return out
}

func extraCell(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return textCell(x)
	case bool:
		return strconv.FormatBool(x)
	case int, int64, uint64, float64:
		return fmt.Sprint(x) // a number is data, never a formula: no textCell quote on -5
	case time.Time:
		if x.Hour() == 0 && x.Minute() == 0 && x.Second() == 0 && x.Nanosecond() == 0 {
			return x.Format("2006-01-02")
		}
		return x.Format(time.RFC3339)
	case []any:
		parts := make([]string, len(x))
		for i, item := range x {
			parts[i] = fmt.Sprint(item)
		}
		return textCell("[" + strings.Join(parts, ", ") + "]")
	default:
		return textCell(fmt.Sprint(x))
	}
}
