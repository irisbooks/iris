package book

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"reflect"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book/booktext"
)

const FileBalanceAssertions = "config/balance-assertions.yaml"
const MaxBalanceAssertions = 256

type BalanceEvidence = EvidenceReference

// Expected is natural decimal text, interpreted with the named measure/unit.
// Assertions describe observations; they never propose a balancing journal.
type BalanceAssertion struct {
	ID       string          `yaml:"id" json:"id"`
	Date     Date            `yaml:"date" json:"date"`
	Account  string          `yaml:"account" json:"account"`
	Measure  string          `yaml:"measure" json:"measure"`
	Unit     string          `yaml:"unit" json:"unit"`
	Scope    string          `yaml:"scope,omitempty" json:"scope"`
	Expected string          `yaml:"expected" json:"expected"`
	Evidence BalanceEvidence `yaml:"evidence" json:"evidence"`
}

type BalanceAssertions struct {
	SchemaVersion int                `yaml:"schema_version"`
	Assertions    []BalanceAssertion `yaml:"assertions"`
}

var assertionID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)
var assertionDecimal = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)$`)

func ParseBalanceAssertionsFile(path string) (BalanceAssertions, error) {
	info, err := os.Stat(path)
	if err != nil {
		return BalanceAssertions{}, err
	}
	if !info.Mode().IsRegular() {
		return BalanceAssertions{}, fmt.Errorf("balance assertions must be a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return BalanceAssertions{}, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, booktext.MaxConfigBytes+1))
	if err != nil {
		return BalanceAssertions{}, err
	}
	return ParseBalanceAssertionsBytes(raw)
}

func ParseBalanceAssertionsBytes(raw []byte) (BalanceAssertions, error) {
	if err := checkConfigSize(FileBalanceAssertions, raw); err != nil {
		return BalanceAssertions{}, err
	}
	doc, err := booktext.ParseDocument(FileBalanceAssertions, raw)
	if err != nil {
		return BalanceAssertions{}, err
	}
	if doc.HasViews() {
		return BalanceAssertions{}, fmt.Errorf("balance assertions do not support accounting views yet")
	}
	var source struct {
		SchemaVersion int `yaml:"schema_version"`
		Assertions    []struct {
			ID       string          `yaml:"id"`
			Date     Date            `yaml:"date"`
			Account  string          `yaml:"account"`
			Measure  string          `yaml:"measure"`
			Unit     string          `yaml:"unit"`
			Scope    string          `yaml:"scope"`
			Expected yaml.Node       `yaml:"expected"`
			Evidence BalanceEvidence `yaml:"evidence"`
		} `yaml:"assertions"`
	}
	var node yaml.Node
	if err := yaml.Unmarshal(raw, &node); err != nil {
		return BalanceAssertions{}, err
	}
	if err := rejectFractions(&node, reflect.TypeOf(source)); err != nil {
		return BalanceAssertions{}, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if err := decoder.Decode(&source); err != nil {
		return BalanceAssertions{}, err
	}
	if source.Assertions == nil {
		return BalanceAssertions{}, fmt.Errorf("balance assertions require an explicit assertions list")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return BalanceAssertions{}, fmt.Errorf("balance assertions require one YAML document")
	}
	out := BalanceAssertions{SchemaVersion: source.SchemaVersion, Assertions: []BalanceAssertion{}}
	for _, item := range source.Assertions {
		if item.Expected.Kind != yaml.ScalarNode || (item.Expected.Tag != "!!str" && item.Expected.Tag != "!!int" && item.Expected.Tag != "!!float") {
			return out, fmt.Errorf("assertion %q: expected must be decimal text or a decimal number", item.ID)
		}
		out.Assertions = append(out.Assertions, BalanceAssertion{ID: item.ID, Date: item.Date, Account: item.Account, Measure: item.Measure, Unit: item.Unit, Scope: item.Scope, Expected: item.Expected.Value, Evidence: item.Evidence})
	}
	return out, ValidateBalanceAssertions(out)
}

// ValidateBalanceAssertions also checks in-memory callers of the shared core.
// Fiscal bounds, chart membership and unit precision need the Book's context.
func ValidateBalanceAssertions(source BalanceAssertions) error {
	if source.SchemaVersion != 1 || len(source.Assertions) > MaxBalanceAssertions {
		return fmt.Errorf("balance assertions require schema_version: 1 and at most %d observations", MaxBalanceAssertions)
	}
	seen := map[string]bool{}
	for _, item := range source.Assertions {
		if !assertionID.MatchString(item.ID) || seen[item.ID] {
			return fmt.Errorf("invalid or duplicate assertion id %q", item.ID)
		}
		seen[item.ID] = true
		if item.Date.IsZero() || len(item.Account) > 1024 || strings.TrimSpace(item.Account) == "" || len(item.Unit) > 64 || strings.TrimSpace(item.Unit) == "" {
			return fmt.Errorf("assertion %q requires date, account and unit", item.ID)
		}
		if item.Measure != "amount" && item.Measure != "quantity" {
			return fmt.Errorf("assertion %q: measure must be amount or quantity", item.ID)
		}
		if item.Scope != "" && item.Scope != "posted" && item.Scope != "posted-and-drafts" {
			return fmt.Errorf("assertion %q: scope must be posted or posted-and-drafts", item.ID)
		}
		if len(item.Expected) > 64 || !assertionDecimal.MatchString(item.Expected) {
			return fmt.Errorf("assertion %q: expected must be natural decimal text without exponent notation", item.ID)
		}
		if err := ValidateEvidenceReference(item.Evidence); err != nil {
			return fmt.Errorf("assertion %q: %w", item.ID, err)
		}
	}
	return nil
}
