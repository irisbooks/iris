package book

import (
	"fmt"
	"strconv"
	"strings"
)

// ChartIssues is the one set of rules a chart of accounts passes wherever it
// is read. All of them are errors. An empty chart is allowed (a fresh book).
//
// accounting.ValidateChart adds the shape of the account paths.
func ChartIssues(chart ChartOfAccounts) []Issue {
	var issues []Issue
	push := func(field string, code MsgCode, args map[string]any) {
		issues = append(issues, FieldIssue(field, code, args))
	}
	field := func(i int, name string) string { return fmt.Sprintf("accounts[%d].%s", i, name) }

	seenPaths := make(map[string]bool, len(chart.Accounts))
	seenCodes := make(map[string]bool)
	retained := ""
	for i, acc := range chart.Accounts {
		if strings.TrimSpace(acc.Path) == "" {
			push(field(i, "path"), MsgAccountMissing, nil)
		} else if seenPaths[acc.Path] {
			push(field(i, "path"), MsgChartDuplicatePath, map[string]any{"path": strconv.Quote(acc.Path)})
		} else {
			seenPaths[acc.Path] = true
		}
		if acc.Code != "" {
			if seenCodes[acc.Code] {
				push(field(i, "code"), MsgChartDuplicateCode, map[string]any{"code": strconv.Quote(acc.Code)})
			} else {
				seenCodes[acc.Code] = true
			}
		}
		if !acc.Type.IsValid() {
			push(field(i, "type"), MsgChartInvalidType, map[string]any{"got": strconv.Quote(string(acc.Type))})
		}
		// `iris yearend` folds net income into this one account, so it
		// must be equity and unambiguous.
		if acc.RetainedEarnings {
			if acc.Type != AccountEquity {
				push(field(i, "retained_earnings"), MsgChartRetainedType, nil)
			}
			if retained != "" {
				push(field(i, "retained_earnings"), MsgChartRetainedTwice, map[string]any{"first": retained})
			} else {
				retained = acc.Path
			}
		}
		// Statement sections (D4): a known section for the account's type,
		// cash only on an asset, a known cash flow category.
		if acc.Section != "" {
			if !acc.Section.Known() {
				push(field(i, "section"), MsgChartSectionUnknown, map[string]any{"got": strconv.Quote(string(acc.Section))})
			} else if acc.Type.IsValid() && !SectionAllows(acc.Section, acc.Type) {
				push(field(i, "section"), MsgChartSectionType, map[string]any{"section": string(acc.Section), "type": string(acc.Type)})
			}
		}
		if acc.Cash && acc.Type.IsValid() && acc.Type != AccountAsset {
			push(field(i, "cash"), MsgChartCashType, map[string]any{"type": string(acc.Type)})
		}
		if acc.CashFlow != "" && !acc.CashFlow.Known() {
			push(field(i, "cash_flow"), MsgChartCashFlowUnknown, map[string]any{"got": strconv.Quote(string(acc.CashFlow))})
		}
	}

	// A contra account (評価勘定) names an account or a parent path it is
	// deducted from: another one, of its own type, that is not itself a
	// contra account, so the statements can place the deduction.
	types := make(map[string]AccountType, len(chart.Accounts))
	contras := map[string]bool{}
	for _, acc := range chart.Accounts {
		if _, seen := types[acc.Path]; !seen {
			types[acc.Path] = acc.Type
		}
		if acc.Contra != "" {
			contras[acc.Path] = true
		}
	}
	for i, acc := range chart.Accounts {
		target := strings.TrimSpace(acc.Contra)
		if target == "" {
			continue
		}
		at := field(i, "contra")
		if target == acc.Path || strings.HasPrefix(target, acc.Path+":") {
			push(at, MsgChartContraSelf, nil)
			continue
		}
		var under []AccountType
		if t, ok := types[target]; ok {
			under = append(under, t)
		} else {
			for _, other := range chart.Accounts {
				if strings.HasPrefix(other.Path, target+":") && other.Path != acc.Path {
					under = append(under, other.Type)
				}
			}
		}
		if len(under) == 0 {
			push(at, MsgChartContraUnknown, map[string]any{"target": target})
			continue
		}
		if contras[target] {
			push(at, MsgChartContraChain, map[string]any{"target": target})
			continue
		}
		for _, t := range under {
			if t != acc.Type {
				push(at, MsgChartContraType, map[string]any{"target": target, "got": string(t), "want": string(acc.Type)})
				break
			}
		}
	}

	return issues
}
