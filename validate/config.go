package validate

import (
	"errors"
	"strconv"
	"strings"

	"github.com/irisbooks/iris/book"
)

// validateBookConfig parses config/book.yaml and enforces a few
// load-bearing fields. A bad book.yaml would poison every downstream
// projection.
func validateBookConfig(path string, body []byte) (*ParsedPayload, error) {
	if len(body) == 0 {
		return nil, &Error{Path: path, Issues: []Issue{MsgError("body", "", book.MsgBodyEmptyConfig, nil)}}
	}

	cfg, err := book.ParseConfigBytes(body)
	if err != nil {
		// Reading refuses a currency scale out of range (book.CheckCurrencyScale);
		// it is reported on the field, in the reader's language.
		var scale *book.ScaleError
		if errors.As(err, &scale) && !scale.Unit {
			return nil, &Error{Path: path, Issues: []Issue{MsgError("scale", "", book.MsgConfigScaleRange, map[string]any{"max": scale.Max})}}
		}
		return nil, &Error{Path: path, Issues: []Issue{{Field: "yaml", Message: stripPathPrefix(err.Error())}}}
	}

	var issues []Issue
	if cfg.SchemaVersion <= 0 {
		issues = append(issues, MsgError("schema_version", "", book.MsgConfigSchemaVersionRequired, nil))
	} else if cfg.SchemaVersion > book.SchemaVersion {
		issues = append(issues, MsgError("schema_version", "", book.MsgSchemaVersionFuture, map[string]any{"got": cfg.SchemaVersion, "max": book.SchemaVersion}))
	}
	if strings.TrimSpace(cfg.Name) == "" {
		issues = append(issues, MsgError("name", "", book.MsgFieldRequired, nil))
	}
	if cfg.Region == "" {
		issues = append(issues, MsgError("region", "", book.MsgConfigRegionRequired, nil))
	}
	if cfg.Currency == "" {
		issues = append(issues, MsgError("currency", "", book.MsgConfigCurrencyRequired, nil))
	}
	if cfg.FiscalStartMonth < 1 || cfg.FiscalStartMonth > 12 {
		issues = append(issues, MsgError("fiscal_start_month", "", book.MsgConfigFiscalStartRange, nil))
	}

	if len(issues) > 0 {
		return nil, &Error{Path: path, Issues: issues}
	}

	pp := &ParsedPayload{Kind: KindBookConfig, Path: path, Size: len(body), Book: &cfg}
	if want, known := book.DefaultScale(cfg.Currency); known && cfg.Scale != want {
		pp.Warnings = append(pp.Warnings, MsgWarning(
			"scale", "CURRENCY_SCALE_MISMATCH", book.MsgCurrencyScaleMismatch,
			map[string]any{"currency": cfg.Currency, "got": cfg.Scale, "want": want},
		))
	}
	return pp, nil
}

// validateChart parses config/chart-of-accounts.yaml. Empty charts are
// allowed (fresh books); malformed YAML or unknown account types are not.
func validateChart(path string, body []byte) (*ParsedPayload, error) {
	if len(body) == 0 {
		return nil, &Error{Path: path, Issues: []Issue{MsgError("body", "", book.MsgBodyEmptyConfig, nil)}}
	}

	chart, err := book.ParseChartBytes(body)
	if err != nil {
		return nil, &Error{Path: path, Issues: []Issue{{Field: "yaml", Message: stripPathPrefix(err.Error())}}}
	}

	var issues []Issue
	seenPaths := make(map[string]bool, len(chart.Accounts))
	seenCodes := make(map[string]bool)
	retained := ""
	for i, acc := range chart.Accounts {
		if strings.TrimSpace(acc.Path) == "" {
			issues = append(issues, MsgError(fieldForAccount(i, "path"), "", book.MsgFieldRequired, nil))
		} else if seenPaths[acc.Path] {
			issues = append(issues, MsgError(fieldForAccount(i, "path"), "", book.MsgChartBoundaryDuplicatePath, nil))
		} else {
			seenPaths[acc.Path] = true
		}
		if acc.Code != "" {
			if seenCodes[acc.Code] {
				issues = append(issues, MsgError(fieldForAccount(i, "code"), "", book.MsgChartBoundaryDuplicateCode, nil))
			} else {
				seenCodes[acc.Code] = true
			}
		}
		if !isValidAccountType(acc.Type) {
			issues = append(issues, MsgError(fieldForAccount(i, "type"), "", book.MsgChartBoundaryTypeInvalid, nil))
		}
		// `iris yearend` folds net income into this one account, so it
		// must be equity and unambiguous.
		if acc.RetainedEarnings {
			if acc.Type != book.AccountEquity {
				issues = append(issues, MsgError(fieldForAccount(i, "retained_earnings"), "", book.MsgChartBoundaryRetainedType, nil))
			}
			if retained != "" {
				issues = append(issues, MsgError(fieldForAccount(i, "retained_earnings"), "", book.MsgChartBoundaryRetainedTwice, map[string]any{"first": retained}))
			} else {
				retained = acc.Path
			}
		}
		// Statement sections (D4): a known section for the account's type,
		// cash only on an asset, a known cash flow category.
		if acc.Section != "" {
			if !acc.Section.Known() {
				issues = append(issues, MsgError(fieldForAccount(i, "section"), "", book.MsgChartBoundarySectionUnknown, map[string]any{"got": strconv.Quote(string(acc.Section))}))
			} else if isValidAccountType(acc.Type) && !book.SectionAllows(acc.Section, acc.Type) {
				issues = append(issues, MsgError(fieldForAccount(i, "section"), "", book.MsgChartBoundarySectionType, map[string]any{"section": string(acc.Section), "type": string(acc.Type)}))
			}
		}
		if acc.Cash && isValidAccountType(acc.Type) && acc.Type != book.AccountAsset {
			issues = append(issues, MsgError(fieldForAccount(i, "cash"), "", book.MsgChartBoundaryCashType, map[string]any{"type": string(acc.Type)}))
		}
		if acc.CashFlow != "" && !acc.CashFlow.Known() {
			issues = append(issues, MsgError(fieldForAccount(i, "cash_flow"), "", book.MsgChartBoundaryCashFlowUnknown, map[string]any{"got": strconv.Quote(string(acc.CashFlow))}))
		}
	}

	// A contra account (評価勘定) names an account or a parent path it is
	// deducted from: another one, of its own type, that is not itself a
	// contra account, so the statements can place the deduction.
	types := make(map[string]book.AccountType, len(chart.Accounts))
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
		field := fieldForAccount(i, "contra")
		if target == acc.Path || strings.HasPrefix(target, acc.Path+":") {
			issues = append(issues, MsgError(field, "", book.MsgChartBoundaryContraSelf, nil))
			continue
		}
		var under []book.AccountType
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
			issues = append(issues, MsgError(field, "", book.MsgChartBoundaryContraUnknown, map[string]any{"target": target}))
			continue
		}
		if contras[target] {
			issues = append(issues, MsgError(field, "", book.MsgChartBoundaryContraChain, map[string]any{"target": target}))
			continue
		}
		for _, t := range under {
			if t != acc.Type {
				issues = append(issues, MsgError(field, "", book.MsgChartBoundaryContraType, map[string]any{"target": target, "got": string(t), "want": string(acc.Type)}))
				break
			}
		}
	}

	if len(issues) > 0 {
		return nil, &Error{Path: path, Issues: issues}
	}

	return &ParsedPayload{Kind: KindChart, Path: path, Size: len(body), Chart: &chart}, nil
}

// validateRules parses config/rules.yaml. Rules drive categorization
// suggestions so malformed rules cannot break the book; they're advisory.
// But malformed YAML is still a hard error — otherwise the file wouldn't
// round-trip.
func validateRules(path string, body []byte) (*ParsedPayload, error) {
	if len(body) == 0 {
		// An empty rules.yaml is legal (no rules).
		empty := book.Rules{}
		return &ParsedPayload{Kind: KindRules, Path: path, Size: 0, Rules: &empty}, nil
	}

	rules, err := book.ParseRulesBytes(body)
	if err != nil {
		return nil, &Error{Path: path, Issues: []Issue{{Field: "yaml", Message: stripPathPrefix(err.Error())}}}
	}

	return &ParsedPayload{Kind: KindRules, Path: path, Size: len(body), Rules: &rules}, nil
}

func isValidAccountType(t book.AccountType) bool {
	switch t {
	case book.AccountAsset, book.AccountLiability, book.AccountEquity,
		book.AccountIncome, book.AccountExpense:
		return true
	}
	return false
}

func fieldForAccount(i int, field string) string {
	return "accounts[" + itoa(i) + "]." + field
}

// itoa is a tiny dependency-free stringifier (avoids importing strconv
// into every file in the package).
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// stripPathPrefix removes the parser's leading "path: " prefix so issue
// messages read naturally. book.ParseConfigBytes wraps errors as
// "book.yaml: ...", which is redundant with our Path field.
func stripPathPrefix(s string) string {
	for _, prefix := range []string{"book.yaml: ", "chart-of-accounts.yaml: ", "rules.yaml: "} {
		if strings.HasPrefix(s, prefix) {
			return s[len(prefix):]
		}
	}
	return s
}
