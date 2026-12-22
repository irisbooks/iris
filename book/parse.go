package book

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"

	"gopkg.in/yaml.v3"
)

// frontmatterDelim is the fenced delimiter for YAML frontmatter blocks.
const frontmatterDelim = "---"

// utf8BOM is the byte order mark Notepad and other Windows editors put at
// the start of a UTF-8 file.
var utf8BOM = []byte("\xef\xbb\xbf")

// SplitFrontmatter splits a markdown+frontmatter file into (frontmatter YAML, body).
// Expects a leading "---\n" delimiter, a closing "---\n" delimiter, and
// everything after as body. A byte order mark before the first delimiter is
// skipped, as the YAML reader skips one at the start of a config file; the
// file's hash still covers it.
//
// Operates on canonicalized content — use Canonicalize first.
func SplitFrontmatter(content []byte) (frontmatter []byte, body []byte, err error) {
	content = bytes.TrimPrefix(content, utf8BOM)
	if !bytes.HasPrefix(content, []byte(frontmatterDelim+"\n")) {
		return nil, nil, ErrMissingFrontmatter
	}
	rest := content[len(frontmatterDelim)+1:] // skip "---\n"

	// Find the closing "\n---\n" or "\n---" at end of file. The frontmatter
	// keeps the newline that ends its last line: YAML reads a block scalar
	// there (`memo: |`) with that newline, as it does on every other line.
	closeIdx := bytes.Index(rest, []byte("\n"+frontmatterDelim+"\n"))
	if closeIdx == -1 {
		// Check for "\n---" at end of file (no body, no trailing newline after delim)
		if bytes.HasSuffix(rest, []byte("\n"+frontmatterDelim)) {
			return rest[:len(rest)-len(frontmatterDelim)], nil, nil
		}
		return nil, nil, ErrUnterminatedFrontmatter
	}

	if closeIdx == 0 {
		return nil, nil, ErrEmptyFrontmatter
	}
	frontmatter = rest[:closeIdx+1]

	body = rest[closeIdx+len("\n"+frontmatterDelim+"\n"):]
	return frontmatter, body, nil
}

// MaxJournalBytes bounds the raw input ParseJournalBytes accepts before it
// parses. The write-boundary line cap (MaxJournalLines) counts
// j.Lines *after* the YAML parse, so it does not shield the parser itself
// from an adversarial document (deeply nested maps, anchor/alias fan-out)
// dropped under journals/.
//
// MEASURED: a journal at the full 999-line cap is 45 KB when lines carry
// only an account and an amount, and 216 KB at the most verbose shape the
// format allows (long account paths, memos, a per-line JP tax block). So
// the LINE cap binds first, by roughly 5x — reaching 1 MiB would take
// ~4,900 lines, which MaxJournalLines refuses long before. This
// limit is therefore not a bound on legitimate journals; it is purely the
// guard against an adversarial document, and it stays an order of
// magnitude below the ~6 MB sync transport limit. Enforced here so every
// caller — the sync Lambda and `iris validate` both parse through this
// function — rejects oversized input identically.
const MaxJournalBytes = 1 << 20 // 1 MiB

// ParseJournalBytes parses a journal file's content (expected canonical form)
// into a Journal. FilePath is set on the returned struct.
//
// scale is the book's minor-unit exponent (from book.yaml's `scale`
// field). It controls how amount scalars are interpreted:
//
//   - Integer (`1234`) is read as 1234 whole units of the book's currency
//     → 1234 * 10^scale minor units.
//   - Decimal (`12.34`) is read as the literal value at up to `scale`
//     fractional digits → 1234 minor units for scale=2.
//
// Callers without a book.yaml in hand (e.g. structural-only test
// harnesses) can pass scale=0 to disable the whole-unit promotion;
// the result is then "value as-written" treated as already-minor.
//
// units is the book's unit table (config/book.yaml#units), used to
// resolve the per-unit scale when a line carries a `unit:` field. An empty Units
// (zero value) is fine for books that don't use unit-tagged lines —
// but if any line names a unit not in the table, parsing fails. The
// book currency's own scale comes from the scale argument, NOT from
// this table; book-currency lines never set `unit:`.
//
// On each line, exactly one of `debit:` / `credit:` must be present in
// the source YAML — the present key sets Side. The numeric value MAY
// be omitted (null scalar) on reducing postings, in which case the
// corresponding Debit/Credit stays 0 and the booking engine is
// expected to fill it later. Both keys present on the same line is a
// parse error.
func ParseJournalBytes(filePath string, content []byte, scale int, units Units) (Journal, error) {
	return parseJournalBytes(filePath, content, scale, units, true)
}

// ParseJournalTemplateBytes decodes shared source facts before resolution.
// Missing lines are allowed here; this template cannot enter reports directly.
func ParseJournalTemplateBytes(filePath string, content []byte, scale int, units Units) (Journal, error) {
	return parseJournalBytes(filePath, content, scale, units, false)
}

func parseJournalBytes(filePath string, content []byte, scale int, units Units, complete bool) (Journal, error) {
	// Bound parser input before any work (Canonicalize copies the whole
	// buffer). Rejecting up front protects against resource-exhaustion via
	// a pathological YAML document delivered with a .md extension.
	if len(content) > MaxJournalBytes {
		return Journal{}, &ParseError{Path: filePath, Err: fmt.Errorf("%w (%d bytes, limit %d)", ErrJournalTooLarge, len(content), MaxJournalBytes)}
	}
	canonical := Canonicalize(content)
	fm, body, err := SplitFrontmatter(canonical)
	if err != nil {
		return Journal{}, &ParseError{Path: filePath, Err: err}
	}

	// Two-stage parse: walk into a generic yaml.Node first so we can
	// report shape mismatches (e.g. "attachments must be a list of
	// objects, got a string") with line numbers and a paste-ready
	// example, instead of yaml.v3's terse "cannot unmarshal !!str into
	// book.Attachment". The strict struct unmarshal below stays as a
	// safety net for shape rules the walker doesn't (yet) cover.
	var node yaml.Node
	if err := yaml.Unmarshal(fm, &node); err != nil {
		return Journal{}, &ParseError{Path: filePath, Err: err}
	}
	if err := rejectYAMLAliases(&node); err != nil {
		return Journal{}, &ParseError{Path: filePath, Err: err}
	}
	for _, key := range []string{"source", "source.ref"} {
		if value := mappingValue(unwrapDoc(&node), key); value != nil {
			issue := FrontmatterShapeIssue{
				Field: key, Line: value.Line, Column: value.Column,
				Expected: localText{en: "attachments with path, type and locator; source/source.ref is unsupported", ja: "path・type・locator を持つ attachments(source/source.ref は未対応)"},
				Got:      yamlKindLocal(value),
				Example:  "attachments:\n  - path: raw/bank/x.csv\n    type: bank_statement\n    locator: L2",
			}
			return Journal{}, fmt.Errorf("%w; replace %s with attachments[].path, type and locator", &FrontmatterError{Path: filePath, Issues: []FrontmatterShapeIssue{issue}}, key)
		}
	}
	if shapeIssues := validateJournalFrontmatterShape(&node); complete && len(shapeIssues) > 0 {
		return Journal{}, &FrontmatterError{Path: filePath, Issues: shapeIssues}
	}

	if err := rejectAccountingViewNode(&node, "a journal"); err != nil {
		return Journal{}, &ParseError{Path: filePath, Err: err}
	}
	if err := rejectFractions(&node, reflect.TypeFor[rawJournal]()); err != nil {
		return Journal{}, &ParseError{Path: filePath, Err: err}
	}

	var raw rawJournal
	if err := yaml.Unmarshal(fm, &raw); err != nil {
		// Defensive: shape walker missed something. Don't prepend
		// "yaml:" — gopkg.in/yaml.v3 already emits its errors starting
		// with "yaml:", so wrapping with another "yaml:" reads
		// "yaml: yaml: unmarshal errors: …" downstream.
		return Journal{}, &ParseError{Path: filePath, Err: err}
	}

	if err := preserveExtraNumbers(raw.Extra, unwrapDoc(&node)); err != nil {
		return Journal{}, &ParseError{Path: filePath, Err: err}
	}
	j := Journal{
		SchemaVersion: raw.SchemaVersion,
		Date:          raw.Date,
		Payee:         raw.Payee,
		Status:        NormalizeStatus(raw.Status),
		Tags:          raw.Tags,
		Attachments:   composedAttachments(raw.Attachments),
		Lines:         make([]JournalLine, len(raw.Lines)),
		Extra:         raw.Extra,
		Body:          string(body),
		FilePath:      filePath,
	}
	j.Lines, err = parseJournalLines(filePath, raw.Lines, scale, units)
	if err != nil {
		return Journal{}, err
	}

	return j, nil
}

// composedAttachments spells each attachment path composed (ComposedPath),
// the form the cloud keeps raw/ paths in, so a citation an AI copied from a
// Mac's decomposed file name names the same file for the cloud's checks, the
// web app and every computer. The file's bytes keep what was written.
func composedAttachments(in []Attachment) []Attachment {
	for i := range in {
		in[i].Path = ComposedPath(in[i].Path)
	}
	return in
}

func parseJournalLines(filePath string, rawLines []rawJournalLine, scale int, units Units) ([]JournalLine, error) {
	lines := make([]JournalLine, len(rawLines))
	for i, rl := range rawLines {
		line := JournalLine{
			Account: rl.Account,
			Memo:    rl.Memo,
			Lot:     rl.Lot,
			Unit:    rl.Unit,
		}

		// Side detection: yaml.Node.Kind != 0 means the key was present
		// in the source. A present key with a null value (Kind set,
		// Value empty) still counts as "this side is selected" — that's
		// the reducing-posting-awaiting-fill case. Both-keys-present is
		// passed through (Side defaults to debit) — the validator
		// surfaces it as a per-line issue, which is friendlier to the
		// user than refusing the whole journal at parse.
		debitPresent := rl.Debit.Kind != 0
		creditPresent := rl.Credit.Kind != 0
		switch {
		case debitPresent:
			line.Side = SideDebit
		case creditPresent:
			line.Side = SideCredit
		}

		debit, err := parseAmountNode(rl.Debit, scale)
		if err != nil {
			return nil, &ParseError{Path: filePath, Err: fmt.Errorf("lines[%d].debit: %w", i, err)}
		}
		credit, err := parseAmountNode(rl.Credit, scale)
		if err != nil {
			return nil, &ParseError{Path: filePath, Err: fmt.Errorf("lines[%d].credit: %w", i, err)}
		}
		line.Debit = debit
		line.Credit = credit

		qtyText, hasQuantity, err := amountNodeText(rl.Quantity)
		if err != nil {
			return nil, &ParseError{Path: filePath, Err: fmt.Errorf("lines[%d].quantity: %w", i, err)}
		}
		hasUnit := rl.Unit != ""
		switch {
		case hasQuantity && !hasUnit:
			return nil, &ParseError{Path: filePath, Err: fmt.Errorf("lines[%d]: quantity set without unit", i)}
		case hasUnit && !hasQuantity:
			return nil, &ParseError{Path: filePath, Err: fmt.Errorf("lines[%d]: unit %q set without quantity", i, rl.Unit)}
		case hasUnit:
			u, ok := units.Lookup(rl.Unit)
			if !ok {
				return nil, &ParseError{Path: filePath, Err: fmt.Errorf("lines[%d]: unknown unit %q (not a built-in currency or declared in config/book.yaml#units)", i, rl.Unit)}
			}
			amt, err := ParseDecimalAmount(qtyText, u.Scale)
			if err != nil {
				return nil, &ParseError{Path: filePath, Err: fmt.Errorf("lines[%d].quantity: %w", i, err)}
			}
			if amt <= 0 {
				return nil, &ParseError{Path: filePath, Err: fmt.Errorf("lines[%d].quantity: must be positive (direction comes from debit/credit, not from quantity sign); got %q", i, qtyText)}
			}
			line.Quantity = amt
		}

		// Jurisdiction-specific line fields (e.g. the JP `tax:` block)
		// ride opaquely in Extra; the region overlay decodes them.
		line.Extra = rl.Extra
		lines[i] = line
	}
	return lines, nil
}

// ParseJournalFile reads a file and parses it as a journal entry.
// scale and units have the same meaning as in ParseJournalBytes.
func ParseJournalFile(path string, scale int, units Units) (Journal, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Journal{}, err
	}
	return ParseJournalBytes(path, b, scale, units)
}

// rawJournal mirrors Journal but reads amounts as yaml.Node so the
// scale-aware converter can decide between integer-as-whole-units and
// decimal-fractional. Only used inside ParseJournalBytes.
type rawJournal struct {
	SchemaVersion int              `yaml:"schema_version"`
	Date          Date             `yaml:"date"`
	Payee         string           `yaml:"payee,omitempty"`
	Status        JournalStatus    `yaml:"status"`
	Tags          []string         `yaml:"tags,omitempty"`
	Attachments   []Attachment     `yaml:"attachments,omitempty"`
	Lines         []rawJournalLine `yaml:"lines"`
	Extra         map[string]any   `yaml:",inline"`
}

type rawJournalLine struct {
	Lot      string         `yaml:"lot,omitempty"`
	Account  string         `yaml:"account"`
	Debit    yaml.Node      `yaml:"debit,omitempty"`
	Credit   yaml.Node      `yaml:"credit,omitempty"`
	Quantity yaml.Node      `yaml:"quantity,omitempty"`
	Unit     string         `yaml:"unit,omitempty"`
	Memo     string         `yaml:"memo,omitempty"`
	Extra    map[string]any `yaml:",inline"`
}

func (line *rawJournalLine) UnmarshalYAML(node *yaml.Node) error {
	type plain rawJournalLine
	var decoded plain
	if err := node.Decode(&decoded); err != nil {
		return err
	}
	if err := preserveExtraNumbers(decoded.Extra, node); err != nil {
		return err
	}
	*line = rawJournalLine(decoded)
	return nil
}

// parseAmountNode is the bridge from yaml.Node (raw textual form) to
// int64 minor units. Absent / zero-kind nodes resolve to 0 so omitempty
// fields round-trip correctly.
func parseAmountNode(n yaml.Node, scale int) (int64, error) {
	text, ok, err := amountNodeText(n)
	if !ok || err != nil {
		return 0, err
	}
	return ParseDecimalAmount(text, scale)
}

// amountNodeText returns the text of an amount written in YAML. ok is false
// for an absent key or a null value. A list or a mapping is an error: its
// Value is empty, and an amount must never be read from text that was not
// written.
func amountNodeText(n yaml.Node) (text string, ok bool, err error) {
	if n.Kind == 0 || n.Tag == "!!null" {
		return "", false, nil
	}
	if n.Kind != yaml.ScalarNode {
		return "", false, fmt.Errorf("line %d: an amount must be one number, not %s", n.Line, yamlKindLocal(&n).en)
	}
	return n.Value, true, nil
}

// MaxConfigBytes bounds the raw input the config parsers accept, the
// symmetric guard to MaxJournalBytes.
//
// Journals had a pre-parse cap and the config files did not, even though both
// arrive over the same sync write path and both reach yaml.Unmarshal. The
// exposure is narrower than it looks — yaml.v3 already refuses billion-laughs
// alias fan-out and caps nesting depth, so this is resource exhaustion, not
// RCE — but "the parser is bounded" should not depend on which filename the
// bytes were delivered under.
//
// 256 KB is far above anything legitimate: the largest of these is
// chart-of-accounts.yaml, and a 1000-account chart is well under 100 KB.
const MaxConfigBytes = 256 << 10 // 256 KiB

// checkConfigSize bounds parser input before any parse work happens.
func checkConfigSize(name string, content []byte) error {
	if len(content) > MaxConfigBytes {
		return &ParseError{Path: name, Err: fmt.Errorf("%w (%d bytes, limit %d)", ErrConfigTooLarge, len(content), MaxConfigBytes)}
	}
	return nil
}

// UnmarshalYAML applies currency defaults only when scale is omitted. A
// pointer distinguishes an explicit scale: 0 from an absent value. Use a
// method-free alias so decoding the rest of Config does not recurse.
func (c *Config) UnmarshalYAML(node *yaml.Node) error {
	type plainConfig Config
	var decoded plainConfig
	// opening_inventory's amounts are decimals at scales the rest of the
	// file sets, so it is read once those are known.
	rest, opening := withoutKey(node, "opening_inventory")
	if err := rejectFractions(rest, reflect.TypeFor[plainConfig]()); err != nil {
		return err
	}
	if err := rest.Decode(&decoded); err != nil {
		return err
	}
	var precision struct {
		Scale *int `yaml:"scale"`
	}
	if err := node.Decode(&precision); err != nil {
		return err
	}
	if precision.Scale == nil {
		decoded.Scale, _ = DefaultScale(decoded.Currency)
	}
	if err := CheckCurrencyScale(decoded.Scale); err != nil {
		return err
	}
	if opening != nil && !null(*opening) {
		entries, err := parseOpeningInventory(opening, decoded.Scale, Config(decoded).UnitTable())
		if err != nil {
			return err
		}
		decoded.OpeningInventory = entries
	}
	if err := preserveExtraNumbers(decoded.Extra, node); err != nil {
		return err
	}
	*c = Config(decoded)
	return nil
}

// ParseConfigBytes parses config/book.yaml content.
func ParseConfigBytes(content []byte) (Config, error) {
	if err := checkConfigSize("book.yaml", content); err != nil {
		return Config{}, err
	}
	var source yaml.Node
	if err := yaml.Unmarshal(content, &source); err != nil {
		return Config{}, &ParseError{Path: "book.yaml", Err: err}
	}
	if err := rejectAccountingViewNode(&source, "configuration"); err != nil {
		return Config{}, &ParseError{Path: "book.yaml", Err: err}
	}
	if err := rejectYAMLReferences(&source); err != nil {
		return Config{}, &ParseError{Path: "book.yaml", Err: err}
	}
	var c Config
	if err := yaml.Unmarshal(content, &c); err != nil {
		return Config{}, &ParseError{Path: "book.yaml", Err: err}
	}
	if c.Overlay != "" && c.Overlays != nil {
		return Config{}, &ParseError{Path: "book.yaml", Err: errors.New("use overlay or overlays, not both")}
	}
	return c, nil
}

// ParseConfigFile reads and parses a book config file.
func ParseConfigFile(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	return ParseConfigBytes(b)
}

// ParseChartBytes parses config/chart-of-accounts.yaml content.
func ParseChartBytes(content []byte) (ChartOfAccounts, error) {
	if err := checkConfigSize("chart-of-accounts.yaml", content); err != nil {
		return ChartOfAccounts{}, err
	}
	if views, err := HasAccountingViews(FileChart, content); err != nil {
		return ChartOfAccounts{}, err
	} else if views {
		return ChartOfAccounts{}, &ParseError{Path: "chart-of-accounts.yaml", Err: errors.New("resolve accounting views before decoding a chart")}
	}
	var c ChartOfAccounts
	if err := decodeWhole(content, &c); err != nil {
		return ChartOfAccounts{}, &ParseError{Path: "chart-of-accounts.yaml", Err: err}
	}
	return c, nil
}

// ParseChartFile reads and parses a chart-of-accounts file.
func ParseChartFile(path string) (ChartOfAccounts, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return ChartOfAccounts{}, err
	}
	return ParseChartBytes(b)
}

// ParseRulesBytes parses config/rules.yaml content.
func ParseRulesBytes(content []byte) (Rules, error) {
	if err := checkConfigSize("rules.yaml", content); err != nil {
		return Rules{}, err
	}
	if views, err := HasAccountingViews(FileRules, content); err != nil {
		return Rules{}, err
	} else if views {
		return Rules{}, &ParseError{Path: "rules.yaml", Err: errors.New("resolve accounting views before decoding rules")}
	}
	var r Rules
	if err := decodeWhole(content, &r); err != nil {
		return Rules{}, &ParseError{Path: "rules.yaml", Err: err}
	}
	for i, rule := range r.Categorization {
		for _, amount := range [...]struct{ field, text string }{{"amount_min", rule.When.AmountMin}, {"amount_max", rule.When.AmountMax}} {
			if err := checkDecimalText(amount.text); amount.text != "" && err != nil {
				return Rules{}, &ParseError{Path: "rules.yaml", Err: fmt.Errorf("categorization[%d].when.%s: %w", i, amount.field, err)}
			}
		}
	}
	return r, nil
}

// ParseRulesFile reads and parses a rules file.
func ParseRulesFile(path string) (Rules, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Rules{}, err
	}
	return ParseRulesBytes(b)
}

// LoadUnits returns the unit table declared in a book root's
// config/book.yaml (the `units:` list), or an empty Units when book.yaml
// is absent. Parse errors still surface — only fs.ErrNotExist is
// silently absorbed. Helper for callers that have a book root in hand
// and just want a Units value to thread through ParseJournalBytes.
func LoadUnits(root string) (Units, error) {
	cfg, err := ParseConfigFile(filepath.Join(root, FileBook))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Units{}, nil
		}
		return Units{}, err
	}
	return cfg.UnitTable(), nil
}
