package book

import (
	"bytes"
	"fmt"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book/booktext"
)

// WriteAsset writes an asset record to the given path as markdown +
// YAML frontmatter in canonical form. Creates parent directories as
// needed.
//
// scale is the book's minor-unit exponent — emitted amounts use
// exactly `scale` fractional digits (JPY/scale=0 emits `480000`,
// USD/scale=2 emits `4800.00`).
//
// The written content is guaranteed to be canonical
// (Canonicalize(content) == content), so subsequent reads hash to the
// same value.
func WriteAsset(path string, a Asset, scale int) error {
	content, err := SerializeAsset(a, scale)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, content)
}

// SerializeAsset renders an Asset as canonical markdown + YAML
// frontmatter bytes. The body is appended after the closing
// frontmatter delimiter.
func SerializeAsset(a Asset, scale int) ([]byte, error) {
	out := assetForWrite(a, scale)
	var buf bytes.Buffer
	buf.WriteString("---\n")
	if err := booktext.EncodeYAML(&buf, out); err != nil {
		return nil, fmt.Errorf("encode frontmatter: %w", err)
	}
	buf.WriteString("---\n")
	booktext.WriteBody(&buf, a.Body)
	return booktext.Canonicalize(buf.Bytes()), nil
}

// assetForWrite builds the yaml-friendly shadow of Asset with amounts
// pre-rendered as scale-precision decimal scalars. Extra flows through
// the inline map so jurisdiction concern fields (toku_rei,
// shoukyaku_shisanzei, …) emit as top-level keys alongside the
// universal fields.
func assetForWrite(a Asset, scale int) outAsset {
	out := outAsset{
		SchemaVersion:                  a.SchemaVersion,
		Name:                           a.Name,
		Category:                       a.Category,
		AcquisitionDate:                a.AcquisitionDate,
		AcquisitionCost:                amountScalar(a.AcquisitionCost, scale),
		SalvageValue:                   amountScalar(a.SalvageValue, scale),
		UsefulLifeMonths:               a.UsefulLifeMonths,
		Method:                         a.Method,
		AssetAccount:                   a.AssetAccount,
		DepreciationExpenseAccount:     a.DepreciationExpenseAccount,
		AccumulatedDepreciationAccount: a.AccumulatedDepreciationAccount,
		AcquisitionJournal:             a.AcquisitionJournal,
		ScheduleSource:                 a.ScheduleSource,
		Extra:                          a.Extra,
	}
	if len(a.Schedule) > 0 {
		out.Schedule = make([]outScheduleRow, 0, len(a.Schedule))
		for _, r := range a.Schedule {
			out.Schedule = append(out.Schedule, outScheduleRow{
				Period: r.Period,
				Amount: amountScalar(r.Amount, scale),
			})
		}
	}
	if a.Disposal != nil {
		out.Disposal = &outDisposal{
			Date:     a.Disposal.Date,
			Proceeds: amountScalar(a.Disposal.Proceeds, scale),
			Journal:  a.Disposal.Journal,
		}
	}
	return out
}

type outAsset struct {
	SchemaVersion                  int              `yaml:"schema_version"`
	Name                           string           `yaml:"name"`
	Category                       string           `yaml:"category,omitempty"`
	AcquisitionDate                Date             `yaml:"acquisition_date"`
	AcquisitionCost                *yaml.Node       `yaml:"acquisition_cost,omitempty"`
	SalvageValue                   *yaml.Node       `yaml:"salvage_value,omitempty"`
	UsefulLifeMonths               int              `yaml:"useful_life_months,omitempty"`
	Method                         AssetMethod      `yaml:"method"`
	AssetAccount                   string           `yaml:"asset_account,omitempty"`
	DepreciationExpenseAccount     string           `yaml:"depreciation_expense_account,omitempty"`
	AccumulatedDepreciationAccount string           `yaml:"accumulated_depreciation_account,omitempty"`
	AcquisitionJournal             string           `yaml:"acquisition_journal,omitempty"`
	Schedule                       []outScheduleRow `yaml:"schedule,omitempty"`
	ScheduleSource                 *RecipeSource    `yaml:"schedule_source,omitempty"`
	Disposal                       *outDisposal     `yaml:"disposal,omitempty"`
	Extra                          map[string]any   `yaml:",inline"`
}

// outScheduleRow mirrors ScheduleRow with the amount pre-rendered at
// the book's scale, matching how every other amount on the record is
// written.
type outScheduleRow struct {
	Period Month      `yaml:"period"`
	Amount *yaml.Node `yaml:"amount,omitempty"`
}

type outDisposal struct {
	Date     Date       `yaml:"date"`
	Proceeds *yaml.Node `yaml:"proceeds,omitempty"`
	Journal  string     `yaml:"journal,omitempty"`
}
