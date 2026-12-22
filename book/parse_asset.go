package book

import (
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book/booktext"
)

// MaxAssetScheduleRows bounds native depreciation work, including recorded
// tables and computed monthly useful lives. It is an implementation limit,
// independent of a jurisdiction's depreciation rules.
const MaxAssetScheduleRows = 4096

// ParseAssetBytes parses an asset file's content (expected canonical
// form) into an Asset. FilePath is set on the returned struct.
//
// scale is the book's minor-unit exponent (from book.yaml's `scale`
// field) and controls how acquisition_cost, salvage_value, and
// disposal.proceeds scalars are interpreted — same rule as
// ParseJournalBytes:
//
//   - Integer (`480000`) → 480000 * 10^scale minor units
//   - Decimal (`12.34`)  → literal value at up to `scale` fractional digits
//
// Jurisdiction concern fields (toku_rei, shoukyaku_shisanzei, …) are
// captured opaquely into Asset.Extra via yaml.v3's inline-map
// mechanism. The universal engine never reads them; the region overlay
// (selected via book.yaml `region`) decodes its own concern fields.
func ParseAssetBytes(filePath string, content []byte, scale int) (Asset, error) {
	// Same pre-parse bound as the config files: assets arrive over the same
	// sync write path and reach the same yaml.Unmarshal. Canonicalize copies
	// the whole buffer, so check before doing any work.
	if err := checkConfigSize(filePath, content); err != nil {
		return Asset{}, err
	}
	canonical := booktext.Canonicalize(content)
	fm, body, err := booktext.SplitFrontmatter(canonical)
	if err != nil {
		return Asset{}, &booktext.ParseError{Path: filePath, Err: err}
	}

	var source yaml.Node
	if err := yaml.Unmarshal(fm, &source); err != nil {
		return Asset{}, &booktext.ParseError{Path: filePath, Err: err}
	}
	if err := rejectAccountingViewNode(&source, "an asset"); err != nil {
		return Asset{}, &booktext.ParseError{Path: filePath, Err: err}
	}
	if err := booktext.RejectReferences(&source); err != nil {
		return Asset{}, &booktext.ParseError{Path: filePath, Err: err}
	}
	if err := rejectFractions(&source, reflect.TypeFor[rawAsset]()); err != nil {
		return Asset{}, &booktext.ParseError{Path: filePath, Err: err}
	}
	var raw rawAsset
	if err := yaml.Unmarshal(fm, &raw); err != nil {
		return Asset{}, &booktext.ParseError{Path: filePath, Err: fmt.Errorf("yaml: %w", err)}
	}
	if len(raw.Schedule) > MaxAssetScheduleRows {
		return Asset{}, &booktext.ParseError{Path: filePath, Err: fmt.Errorf("schedule exceeds %d rows", MaxAssetScheduleRows)}
	}

	cost, err := parseAmountNode(raw.AcquisitionCost, scale)
	if err != nil {
		return Asset{}, &booktext.ParseError{Path: filePath, Err: fmt.Errorf("acquisition_cost: %w", err)}
	}
	salvage, err := parseAmountNode(raw.SalvageValue, scale)
	if err != nil {
		return Asset{}, &booktext.ParseError{Path: filePath, Err: fmt.Errorf("salvage_value: %w", err)}
	}

	a := Asset{
		SchemaVersion:                  raw.SchemaVersion,
		Name:                           raw.Name,
		Category:                       raw.Category,
		AcquisitionDate:                raw.AcquisitionDate,
		AcquisitionCost:                cost,
		SalvageValue:                   salvage,
		UsefulLifeMonths:               raw.UsefulLifeMonths,
		Method:                         raw.Method,
		AssetAccount:                   raw.AssetAccount,
		DepreciationExpenseAccount:     raw.DepreciationExpenseAccount,
		AccumulatedDepreciationAccount: raw.AccumulatedDepreciationAccount,
		AcquisitionJournal:             raw.AcquisitionJournal,
		ScheduleSource:                 raw.ScheduleSource,
		Extra:                          raw.Extra,
		Body:                           string(body),
		FilePath:                       filePath,
	}

	if len(raw.Schedule) > 0 {
		a.Schedule = make([]ScheduleRow, 0, len(raw.Schedule))
		for i, r := range raw.Schedule {
			amount, err := parseAmountNode(r.Amount, scale)
			if err != nil {
				return Asset{}, &booktext.ParseError{Path: filePath, Err: fmt.Errorf("schedule[%d].amount: %w", i, err)}
			}
			a.Schedule = append(a.Schedule, ScheduleRow{Period: r.Period, Amount: amount})
		}
	}

	if raw.Disposal != nil {
		proceeds, err := parseAmountNode(raw.Disposal.Proceeds, scale)
		if err != nil {
			return Asset{}, &booktext.ParseError{Path: filePath, Err: fmt.Errorf("disposal.proceeds: %w", err)}
		}
		a.Disposal = &Disposal{
			Date:     raw.Disposal.Date,
			Proceeds: proceeds,
			Journal:  raw.Disposal.Journal,
		}
	}

	return a, nil
}

// ParseAssetFile reads a file and parses it as an asset record.
// scale has the same meaning as in ParseAssetBytes.
func ParseAssetFile(path string, scale int) (Asset, error) {
	b, err := ReadAssetFile(path)
	if err != nil {
		return Asset{}, err
	}
	return ParseAssetBytes(path, b, scale)
}

// ReadAssetFile returns a bounded regular source, also allowing collection
// callers to charge the actual bytes read before parsing the next asset.
func ReadAssetFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, &booktext.ParseError{Path: path, Err: errors.New("asset must be a regular file")}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, booktext.MaxConfigBytes+1))
	if err != nil {
		return nil, err
	}
	if err := checkConfigSize(path, b); err != nil {
		return nil, err
	}
	return b, nil
}

// rawAsset mirrors Asset but reads numeric scalars as yaml.Node so the
// scale-aware converter can decide between integer-as-whole-units and
// decimal-fractional. Only used inside ParseAssetBytes.
//
// The inline Extra map captures every top-level frontmatter key that
// doesn't match a named struct field — that's where jurisdiction
// concern fields (toku_rei, shoukyaku_shisanzei, …) land, decoded by
// the region overlay.
type rawAsset struct {
	SchemaVersion                  int              `yaml:"schema_version"`
	Name                           string           `yaml:"name"`
	Category                       string           `yaml:"category,omitempty"`
	AcquisitionDate                Date             `yaml:"acquisition_date"`
	AcquisitionCost                yaml.Node        `yaml:"acquisition_cost,omitempty"`
	SalvageValue                   yaml.Node        `yaml:"salvage_value,omitempty"`
	UsefulLifeMonths               int              `yaml:"useful_life_months,omitempty"`
	Method                         AssetMethod      `yaml:"method"`
	AssetAccount                   string           `yaml:"asset_account,omitempty"`
	DepreciationExpenseAccount     string           `yaml:"depreciation_expense_account,omitempty"`
	AccumulatedDepreciationAccount string           `yaml:"accumulated_depreciation_account,omitempty"`
	AcquisitionJournal             string           `yaml:"acquisition_journal,omitempty"`
	Schedule                       []rawScheduleRow `yaml:"schedule,omitempty"`
	ScheduleSource                 *RecipeSource    `yaml:"schedule_source,omitempty"`
	Disposal                       *rawDisposal     `yaml:"disposal,omitempty"`
	Extra                          map[string]any   `yaml:",inline"`
}

func (a *rawAsset) UnmarshalYAML(node *yaml.Node) error {
	type plain rawAsset
	var decoded plain
	if err := node.Decode(&decoded); err != nil {
		return err
	}
	if err := preserveExtraNumbers(decoded.Extra, node); err != nil {
		return err
	}
	*a = rawAsset(decoded)
	return nil
}

// rawScheduleRow reads the amount as a yaml.Node for the same reason
// acquisition_cost does — a scale-2 book writes 1234.56, a scale-0 book
// writes 1234, and both must land as minor units.
type rawScheduleRow struct {
	Period Month     `yaml:"period"`
	Amount yaml.Node `yaml:"amount,omitempty"`
}

type rawDisposal struct {
	Date     Date      `yaml:"date"`
	Proceeds yaml.Node `yaml:"proceeds,omitempty"`
	Journal  string    `yaml:"journal,omitempty"`
}
