package book

import (
	"bytes"
	"fmt"

	"github.com/irisbooks/iris/book/booktext"
)

// Filings — recorded return artifacts.
//
// A filing is what a figures recipe produces: the engine's sums over the
// ledger, combined the way a return needs them, recorded with the
// provenance to replay. It lives under filings/<recipe>.md — a
// syncable, sealed, git-tracked subtree, unlike compiled/ — so the
// figures a return was filed from are part of the preserved book, and
// `iris validate` re-runs the recipe over the journals and refuses a
// filing whose figures no longer follow from them (the reconciliation
// check). The LLM fills the government form from Figures; it never
// re-adds lines by hand.
//
//	---
//	schema_version: 1
//	filing: jp-tax-filing.shouhizei-general
//	period: {from: 2026-01-01, to: 2026-12-31}
//	source: {overlay: jp-tax-filing@2026.10.1, recipe: jp-tax-filing.shouhizei-general, bindings: 5, params: {…}}
//	figures: {sales_tax: 123400, …}
//	---
//	(free body: the human-readable table, notes)

// DirFilings is the subtree filings live in.
const DirFilings = "filings"

// Filing is one recorded return artifact.
type Filing struct {
	SchemaVersion int            `yaml:"schema_version" json:"schemaVersion"`
	Filing        string         `yaml:"filing" json:"filing"` // recipe id
	Period        FilingPeriod   `yaml:"period" json:"period"`
	Source        RecipeSource   `yaml:"source" json:"source"`
	Figures       map[string]any `yaml:"figures" json:"figures"`

	Body     string `yaml:"-" json:"body"`
	FilePath string `yaml:"-" json:"filePath"`
}

// FilingPeriod is the span the figures cover.
type FilingPeriod struct {
	From Date `yaml:"from" json:"from"`
	To   Date `yaml:"to" json:"to"`
}

// ParseFilingBytes parses a filing file.
func ParseFilingBytes(filePath string, content []byte) (Filing, error) {
	if err := checkConfigSize(filePath, content); err != nil {
		return Filing{}, err
	}
	fm, body, err := booktext.SplitFrontmatter(booktext.Canonicalize(content))
	if err != nil {
		return Filing{}, &booktext.ParseError{Path: filePath, Err: err}
	}
	var f Filing
	if err := decodeWhole(fm, &f); err != nil {
		return Filing{}, &booktext.ParseError{Path: filePath, Err: fmt.Errorf("yaml: %w", err)}
	}
	f.Body = string(body)
	f.FilePath = filePath
	return f, nil
}

// ParseFilingFile reads and parses a filing file.
func ParseFilingFile(path string) (Filing, error) {
	b, err := readFileUpTo(path, path, booktext.MaxConfigBytes, ErrConfigTooLarge)
	if err != nil {
		return Filing{}, err
	}
	return ParseFilingBytes(path, b)
}

// SerializeFiling renders a filing as canonical markdown + YAML
// frontmatter bytes.
func SerializeFiling(f Filing) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("---\n")
	if err := booktext.EncodeYAML(&buf, f); err != nil {
		return nil, fmt.Errorf("encode frontmatter: %w", err)
	}
	buf.WriteString("---\n")
	booktext.WriteBody(&buf, f.Body)
	return booktext.Canonicalize(buf.Bytes()), nil
}

// WriteFiling writes a filing to rel in the book at root (WriteRecord).
func WriteFiling(root, rel string, f Filing) error {
	content, err := SerializeFiling(f)
	if err != nil {
		return err
	}
	return WriteRecord(root, rel, content)
}
