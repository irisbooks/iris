package validate

import (
	"errors"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/book/booktext"
)

// validateBookConfig parses config/book.yaml and enforces a few
// load-bearing fields. A bad book.yaml would poison every downstream
// projection.
func validateBookConfig(path string, body []byte) (*ParsedPayload, error) {
	if len(body) == 0 {
		return nil, &Error{Path: path, Issues: []Issue{MsgError("body", "", bookmsg.BodyEmptyConfig, nil)}}
	}

	cfg, err := book.ParseConfigBytes(body)
	if err != nil {
		// Reading refuses a currency scale out of range (book.CheckCurrencyScale);
		// it is reported on the field, in the reader's language.
		var scale *book.ScaleError
		if errors.As(err, &scale) && !scale.Unit {
			return nil, &Error{Path: path, Issues: []Issue{MsgError("scale", "", bookmsg.ConfigScaleRange, map[string]any{"max": scale.Max})}}
		}
		return nil, &Error{Path: path, Issues: []Issue{{Field: "yaml", Message: booktext.PathlessMessage(err)}}}
	}

	var issues []Issue
	if cfg.SchemaVersion <= 0 {
		issues = append(issues, MsgError("schema_version", "", bookmsg.ConfigSchemaVersionRequired, nil))
	} else if cfg.SchemaVersion > book.SchemaVersion {
		issues = append(issues, MsgError("schema_version", "", bookmsg.SchemaVersionFuture, map[string]any{"got": cfg.SchemaVersion, "max": book.SchemaVersion}))
	}
	if strings.TrimSpace(cfg.Name) == "" {
		issues = append(issues, MsgError("name", "", bookmsg.FieldRequired, nil))
	}
	if cfg.Region == "" {
		issues = append(issues, MsgError("region", "", bookmsg.ConfigRegionRequired, nil))
	}
	if cfg.Currency == "" {
		issues = append(issues, MsgError("currency", "", bookmsg.ConfigCurrencyRequired, nil))
	}
	if cfg.FiscalStartMonth < 1 || cfg.FiscalStartMonth > 12 {
		issues = append(issues, MsgError("fiscal_start_month", "", bookmsg.ConfigFiscalStartRange, nil))
	}

	if len(issues) > 0 {
		return nil, &Error{Path: path, Issues: issues}
	}

	pp := &ParsedPayload{Kind: KindBookConfig, Path: path, Size: len(body), Book: &cfg}
	if want, known := book.DefaultScale(cfg.Currency); known && cfg.Scale != want {
		pp.Warnings = append(pp.Warnings, MsgWarning(
			"scale", "CURRENCY_SCALE_MISMATCH", bookmsg.CurrencyScaleMismatch,
			map[string]any{"currency": cfg.Currency, "got": cfg.Scale, "want": want},
		))
	}
	return pp, nil
}

// validateChart parses config/chart-of-accounts.yaml. Empty charts are
// allowed (fresh books); malformed YAML or unknown account types are not.
func validateChart(path string, body []byte) (*ParsedPayload, error) {
	if len(body) == 0 {
		return nil, &Error{Path: path, Issues: []Issue{MsgError("body", "", bookmsg.BodyEmptyConfig, nil)}}
	}

	chart, err := book.ParseChartBytes(body)
	if err != nil {
		return nil, &Error{Path: path, Issues: []Issue{{Field: "yaml", Message: booktext.PathlessMessage(err)}}}
	}

	if issues := book.ChartIssues(chart); len(issues) > 0 {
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
		return nil, &Error{Path: path, Issues: []Issue{{Field: "yaml", Message: booktext.PathlessMessage(err)}}}
	}

	return &ParsedPayload{Kind: KindRules, Path: path, Size: len(body), Rules: &rules}, nil
}
