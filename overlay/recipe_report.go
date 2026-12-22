package overlay

import (
	"fmt"
	"slices"
	"strings"

	"github.com/irisbooks/iris/internal/bykey"
)

// Reports.
//
// A figures recipe over a period of the book is a report: a page can show it
// beside the book's own statements. The convention is the params: a figures
// recipe that takes `from` and `to` (YYYY-MM-DD strings) sums the book over
// that period. A recipe without them (a calculator over figures the caller
// types in) is not a report.
//
// How the page lays the figures out is the package's: the figure names a
// recipe returns mean something only in its region, so the core can't label
// them. An optional `report:` block says it; without one, the page lists the
// figures by name.
//
//	report:
//	  title: {en: …, ja: …}
//	  sections:
//	    - title: {en: Sales, ja: 売上}
//	      figures:
//	        - {key: sales_10, label: {en: …, ja: …}, kind: amount}
//	        - key: non_invoice_by_period
//	          label: {en: …}
//	          kind: rows
//	          columns: [{key: from, label: {en: From}, kind: date}, …]
//	        - {key: basis.positions, label: {en: …}, kind: rows, columns: […]}
//	  inputs:
//	    income_account: {setting: book.jp_rsu.income_account}
//
// A key is a figure's name, or a dotted path into a figure that is a map
// (`basis.positions`). A `journal` figure or column is a book-relative journal
// path, which a page links to the entry. A `text` figure or column may name
// its values (`values: {tax_included: {en: Tax included, ja: 税込経理}}`), so a
// code reads as words. A figure the recipe returns and no
// section names is still shown, under the others. `inputs` fills a param from
// the book's settings, so a person isn't asked for what the book already says.
// The block only presents the figures: it never changes what the recipe
// calculates or records. Golden tests hold it to the result: every key it names
// must be there (CheckFigures).

// ReportKind is how one figure is shown.
type ReportKind string

const (
	ReportAmount      ReportKind = "amount"       // minor units of the book currency
	ReportBasisPoints ReportKind = "basis_points" // 1/100 of a percent
	ReportNumber      ReportKind = "number"
	ReportDate        ReportKind = "date"
	ReportText        ReportKind = "text"
	ReportJournal     ReportKind = "journal" // a book-relative journal path
	ReportRows        ReportKind = "rows"    // a list of maps, one row each, shown with columns
)

// RecipeReport is how a page shows a report recipe's figures.
type RecipeReport struct {
	Title    map[string]string      `json:"title,omitempty"`
	Sections []ReportSection        `json:"sections"`
	Inputs   map[string]ReportInput `json:"inputs,omitempty"`
}

// ReportSection is one titled group of figures.
type ReportSection struct {
	Title   map[string]string `json:"title,omitempty"`
	Figures []ReportFigure    `json:"figures"`
}

// ReportFigure is one figure (or, inside rows, one column).
type ReportFigure struct {
	Key     string            `json:"key"`
	Label   map[string]string `json:"label"`
	Kind    ReportKind        `json:"kind"`
	Columns []ReportFigure    `json:"columns,omitempty"`
	// Values names a text figure's values, keyed by the value as text.
	Values map[string]map[string]string `json:"values,omitempty"`
}

// ReportInput fills a param from a book setting.
type ReportInput struct {
	Setting string `json:"setting"`
}

type reportSpec struct {
	Title    map[string]string          `yaml:"title"`
	Sections []reportSectionSpec        `yaml:"sections"`
	Inputs   map[string]reportInputSpec `yaml:"inputs"`
}

type reportSectionSpec struct {
	Title   map[string]string  `yaml:"title"`
	Figures []reportFigureSpec `yaml:"figures"`
}

type reportFigureSpec struct {
	Key     string                       `yaml:"key"`
	Label   map[string]string            `yaml:"label"`
	Kind    ReportKind                   `yaml:"kind"`
	Columns []reportFigureSpec           `yaml:"columns"`
	Values  map[string]map[string]string `yaml:"values"`
}

type reportInputSpec struct {
	Setting string `yaml:"setting"`
}

// PeriodParams are the params a report recipe sums the book between.
var PeriodParams = [2]string{"from", "to"}

// IsReport reports whether the recipe sums the book over a period: figures
// output and string `from` / `to` params.
func (r *Recipe) IsReport() bool {
	if r.Output != OutputFigures {
		return false
	}
	found := 0
	for _, p := range r.Params {
		if (p.Name == PeriodParams[0] || p.Name == PeriodParams[1]) && p.Type == "string" {
			found++
		}
	}
	return found == 2
}

func onlyValue(p RecipeParam) bool { _, ok := OnlyValue(p); return ok }

// FillOnlyValues returns params with every param of r that accepts one value
// set to it where the caller left it out. Hosts (the CLI, MCP, iris view) run
// recipes through it: a package flag that can only be true is no question to
// ask anyone. Golden tests call RunRecipe directly and keep the strict form.
func (r *Recipe) FillOnlyValues(params map[string]any) map[string]any {
	out := make(map[string]any, len(params)+1)
	for k, v := range params {
		out[k] = v
	}
	for _, p := range r.Params {
		if _, given := out[p.Name]; given {
			continue
		}
		if v, ok := OnlyValue(p); ok {
			out[p.Name] = v
		}
	}
	return out
}

// OnlyValue returns the one value p accepts, when its enum allows just one:
// such a param is no choice, so a caller fills it rather than asking.
func OnlyValue(p RecipeParam) (any, bool) {
	if len(p.Enum) != 1 {
		return nil, false
	}
	return p.Enum[0], true
}

func compileReport(spec *reportSpec, r *Recipe) (*RecipeReport, error) {
	if spec == nil {
		return nil, nil
	}
	if !r.IsReport() {
		return nil, fmt.Errorf("report: needs output figures and string params from and to")
	}
	if len(spec.Title) > 0 && spec.Title["en"] == "" {
		return nil, fmt.Errorf("report: title.en is required")
	}
	out := &RecipeReport{Title: spec.Title, Sections: []ReportSection{}}
	seen := map[string]bool{}
	var keys []string
	for i, s := range spec.Sections {
		if len(s.Title) > 0 && s.Title["en"] == "" {
			return nil, fmt.Errorf("report: section %d: title.en is required", i+1)
		}
		if len(s.Figures) == 0 {
			return nil, fmt.Errorf("report: section %d has no figures", i+1)
		}
		section := ReportSection{Title: s.Title}
		for _, f := range s.Figures {
			if seen[f.Key] {
				return nil, fmt.Errorf("report: figure %q is shown twice", f.Key)
			}
			seen[f.Key] = true
			keys = append(keys, f.Key)
			figure, err := compileReportFigure(f, true)
			if err != nil {
				return nil, fmt.Errorf("report: %w", err)
			}
			section.Figures = append(section.Figures, figure)
		}
		out.Sections = append(out.Sections, section)
	}
	for _, a := range keys {
		for _, b := range keys {
			if strings.HasPrefix(b, a+".") {
				return nil, fmt.Errorf("report: figure %q is shown inside %q", b, a)
			}
		}
	}
	params := map[string]RecipeParam{}
	for _, p := range r.Params {
		params[p.Name] = p
	}
	for name, in := range bykey.All(spec.Inputs) {
		p, ok := params[name]
		switch {
		case !ok:
			return nil, fmt.Errorf("report: inputs: no param %q", name)
		case name == PeriodParams[0] || name == PeriodParams[1]:
			return nil, fmt.Errorf("report: inputs: %s is asked for by the page", name)
		case onlyValue(p):
			return nil, fmt.Errorf("report: inputs: %s accepts one value; the page fills it", name)
		case !strings.HasPrefix(in.Setting, "book.") || len(in.Setting) == len("book."):
			return nil, fmt.Errorf("report: inputs: %s: setting must be a book.… path", name)
		}
		if out.Inputs == nil {
			out.Inputs = map[string]ReportInput{}
		}
		out.Inputs[name] = ReportInput{Setting: in.Setting}
	}
	return out, nil
}

func compileReportFigure(f reportFigureSpec, top bool) (ReportFigure, error) {
	if strings.TrimSpace(f.Key) == "" || slices.Contains(strings.Split(f.Key, "."), "") || (!top && strings.Contains(f.Key, ".")) {
		return ReportFigure{}, fmt.Errorf("figure %q: a key is a name, or for a figure a dotted path", f.Key)
	}
	if f.Label["en"] == "" {
		return ReportFigure{}, fmt.Errorf("figure %s: label.en is required", f.Key)
	}
	out := ReportFigure{Key: f.Key, Label: f.Label, Kind: f.Kind}
	if len(f.Values) > 0 {
		if f.Kind != ReportText {
			return ReportFigure{}, fmt.Errorf("figure %s: only text figures name their values", f.Key)
		}
		for value, label := range bykey.All(f.Values) {
			if label["en"] == "" {
				return ReportFigure{}, fmt.Errorf("figure %s: value %q: label.en is required", f.Key, value)
			}
		}
		out.Values = f.Values
	}
	switch f.Kind {
	case ReportAmount, ReportBasisPoints, ReportNumber, ReportDate, ReportText, ReportJournal:
		if len(f.Columns) > 0 {
			return ReportFigure{}, fmt.Errorf("figure %s: only rows have columns", f.Key)
		}
	case ReportRows:
		if !top {
			return ReportFigure{}, fmt.Errorf("column %s: a column can't hold rows", f.Key)
		}
		if len(f.Columns) == 0 {
			return ReportFigure{}, fmt.Errorf("figure %s: rows need columns", f.Key)
		}
		seen := map[string]bool{}
		for _, c := range f.Columns {
			if seen[c.Key] {
				return ReportFigure{}, fmt.Errorf("figure %s: column %q is shown twice", f.Key, c.Key)
			}
			seen[c.Key] = true
			column, err := compileReportFigure(c, false)
			if err != nil {
				return ReportFigure{}, fmt.Errorf("figure %s: %w", f.Key, err)
			}
			out.Columns = append(out.Columns, column)
		}
	default:
		return ReportFigure{}, fmt.Errorf("figure %s: kind must be amount, basis_points, number, date, text, journal or rows, got %q", f.Key, f.Kind)
	}
	return out, nil
}

// FigureAt follows a dotted key into figures.
func FigureAt(figures map[string]any, key string) (any, bool) {
	var v any = figures
	for _, part := range strings.Split(key, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		if v, ok = m[part]; !ok {
			return nil, false
		}
	}
	return v, true
}

// CheckFigures reports what the layout names that figures doesn't have: a
// missing key, rows that aren't a list of maps, a row without a column.
func (r *RecipeReport) CheckFigures(figures map[string]any) []string {
	if r == nil {
		return nil
	}
	var out []string
	for _, section := range r.Sections {
		for _, f := range section.Figures {
			v, ok := FigureAt(figures, f.Key)
			if !ok {
				out = append(out, fmt.Sprintf("report: figure %s is not in the result", f.Key))
				continue
			}
			if f.Kind != ReportRows {
				continue
			}
			rows, ok := v.([]any)
			if !ok {
				out = append(out, fmt.Sprintf("report: figure %s is not a list of rows", f.Key))
				continue
			}
			for i, raw := range rows {
				row, ok := raw.(map[string]any)
				if !ok {
					out = append(out, fmt.Sprintf("report: figure %s row %d is not a map", f.Key, i+1))
					continue
				}
				for _, c := range f.Columns {
					if _, ok := row[c.Key]; !ok {
						out = append(out, fmt.Sprintf("report: figure %s row %d has no column %s", f.Key, i+1, c.Key))
					}
				}
			}
		}
	}
	return out
}
