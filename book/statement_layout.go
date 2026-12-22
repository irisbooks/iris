package book

import (
	"embed"
	"fmt"
	"sync"

	"github.com/irisbooks/iris/internal/bykey"

	"gopkg.in/yaml.v3"
)

// Statement sections and layouts. A chart account says what it is
// economically (Section, Cash, CashFlow); a layout says how statements
// group, order, label and subtotal the sections. The vocabulary is fixed
// and region-neutral so one chart serves every layout; layouts are data.

// Section is a chart account's place on the statements.
type Section string

const (
	SectionSales         Section = "sales"         // income from the main activity
	SectionCostOfSales   Section = "cost_of_sales" // the direct cost of what was sold
	SectionOperating     Section = "operating"     // other operating income; selling, general and administrative expenses
	SectionNonOperating  Section = "non_operating" // financing and investment income and costs
	SectionExtraordinary Section = "extraordinary" // unusual, non-recurring gains and losses
	SectionIncomeTax     Section = "income_tax"    // tax on profit
	SectionCurrent       Section = "current"       // realised or settled within a year
	SectionNonCurrent    Section = "non_current"   // everything else on the balance sheet
)

// sectionTypes is the account types each section may be used with.
var sectionTypes = map[Section][]AccountType{
	SectionSales:         {AccountIncome},
	SectionCostOfSales:   {AccountExpense},
	SectionOperating:     {AccountIncome, AccountExpense},
	SectionNonOperating:  {AccountIncome, AccountExpense},
	SectionExtraordinary: {AccountIncome, AccountExpense},
	SectionIncomeTax:     {AccountExpense},
	SectionCurrent:       {AccountAsset, AccountLiability},
	SectionNonCurrent:    {AccountAsset, AccountLiability},
}

// SectionAllows reports whether s is a known section usable with type t.
func SectionAllows(s Section, t AccountType) bool {
	for _, allowed := range sectionTypes[s] {
		if allowed == t {
			return true
		}
	}
	return false
}

// Known reports whether s is in the vocabulary.
func (s Section) Known() bool { _, ok := sectionTypes[s]; return ok }

// CashFlow is a cash flow statement category.
type CashFlow string

const (
	CashFlowOperating CashFlow = "operating"
	CashFlowInvesting CashFlow = "investing"
	CashFlowFinancing CashFlow = "financing"
)

// Known reports whether f is one of the three categories.
func (f CashFlow) Known() bool {
	return f == CashFlowOperating || f == CashFlowInvesting || f == CashFlowFinancing
}

// Labels is display text by language code; English is the fallback.
type Labels map[string]string

// In returns the text for lang, else English, else the first language's by code.
func (l Labels) In(lang string) string {
	if s, ok := l[lang]; ok {
		return s
	}
	if s, ok := l["en"]; ok {
		return s
	}
	for _, s := range bykey.All(l) {
		return s
	}
	return ""
}

// Sections is one section or several; YAML accepts a scalar or a list.
type Sections []Section

// UnmarshalYAML reads `section: sales` and `section: [a, b]` alike.
func (s *Sections) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		*s = Sections{Section(node.Value)}
		return nil
	}
	var list []Section
	if err := node.Decode(&list); err != nil {
		return err
	}
	*s = list
	return nil
}

// Has reports whether section is one of s.
func (s Sections) Has(section Section) bool {
	for _, x := range s {
		if x == section {
			return true
		}
	}
	return false
}

// LayoutLine is one line of a laid-out statement: the accounts of the
// listed sections (of Type, when set), or a Subtotal of everything above.
type LayoutLine struct {
	Sections Sections    `yaml:"section,omitempty"`
	Type     AccountType `yaml:"type,omitempty"`
	Subtotal string      `yaml:"subtotal,omitempty"`
	Label    Labels      `yaml:"label"`
}

// CashFlowRule classifies a cash movement by its 相手勘定: the first rule
// whose Section and Type (each optional) match gives the Flow.
type CashFlowRule struct {
	Section Section     `yaml:"section,omitempty"`
	Type    AccountType `yaml:"type,omitempty"`
	Flow    CashFlow    `yaml:"flow"`
}

// StatementLayout lays out the profit and loss statement, the balance
// sheet's asset and liability sides, and the cash flow categories.
type StatementLayout struct {
	ID            string       `yaml:"id"`
	Label         Labels       `yaml:"label"`
	ProfitAndLoss []LayoutLine `yaml:"profit_and_loss"`
	BalanceSheet  struct {
		Assets      []LayoutLine `yaml:"assets"`
		Liabilities []LayoutLine `yaml:"liabilities"`
	} `yaml:"balance_sheet"`
	CashFlow []CashFlowRule `yaml:"cash_flow"`
}

//go:embed statement_layouts/*.yaml
var layoutFiles embed.FS

var universal = sync.OnceValue(func() StatementLayout {
	data, err := layoutFiles.ReadFile("statement_layouts/universal.yaml")
	if err != nil {
		panic(err)
	}
	l, err := ParseStatementLayout(data)
	if err != nil {
		panic(fmt.Sprintf("book: embedded universal layout: %v", err))
	}
	return l
})

// UniversalLayout is the core layout: generic multi-step lines for books
// whose region supplies none.
func UniversalLayout() StatementLayout { return universal() }

// ParseStatementLayout reads a layout and checks that every line names
// known sections, usable with its type, or is a subtotal.
func ParseStatementLayout(data []byte) (StatementLayout, error) {
	var l StatementLayout
	if err := yaml.Unmarshal(data, &l); err != nil {
		return l, err
	}
	check := func(where string, lines []LayoutLine) error {
		for i, line := range lines {
			if line.Subtotal != "" {
				if len(line.Sections) > 0 {
					return fmt.Errorf("%s[%d]: a subtotal names no sections", where, i)
				}
				continue
			}
			if len(line.Sections) == 0 {
				return fmt.Errorf("%s[%d]: a line needs a section or a subtotal", where, i)
			}
			for _, s := range line.Sections {
				if !s.Known() {
					return fmt.Errorf("%s[%d]: unknown section %q", where, i, s)
				}
				if line.Type != "" && !SectionAllows(s, line.Type) {
					return fmt.Errorf("%s[%d]: section %q is not used with %s accounts", where, i, s, line.Type)
				}
			}
		}
		return nil
	}
	if err := check("profit_and_loss", l.ProfitAndLoss); err != nil {
		return l, err
	}
	if err := check("balance_sheet.assets", l.BalanceSheet.Assets); err != nil {
		return l, err
	}
	if err := check("balance_sheet.liabilities", l.BalanceSheet.Liabilities); err != nil {
		return l, err
	}
	for i, r := range l.CashFlow {
		if !r.Flow.Known() || (r.Section != "" && !r.Section.Known()) {
			return l, fmt.Errorf("cash_flow[%d]: unknown section or flow", i)
		}
	}
	return l, nil
}
