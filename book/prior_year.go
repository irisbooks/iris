package book

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"reflect"
	"regexp"
	"strconv"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book/booktext"
	"github.com/irisbooks/iris/money"
)

// FilePriorYear holds last year's per-account figures. A book covers one
// fiscal year and the next one is a copy, never a link, so `iris yearend`
// writes them into the new book; its statements compare with last year
// from this file alone.
const FilePriorYear = "config/prior-year.yaml"

// MaxPriorYearBytes caps the file: a large chart's months outgrow
// MaxConfigBytes.
const MaxPriorYearBytes = 1 << 20

// PriorYearSchemaVersion is the version `iris yearend` writes: amounts in
// the book currency as journal files write them ("1234.56"). Version 1
// wrote minor units (123456) and still parses, read by its own version,
// so an older file is never read at the wrong scale.
const PriorYearSchemaVersion = 2

// PriorYear is last year's figures, held in minor units of the book
// currency like every engine amount; the file writes them as decimals.
// For each account: the balance carried into the year (its opening-balances
// entry) and each month's posted debits and credits.
type PriorYear struct {
	SchemaVersion int                `yaml:"schema_version" json:"schemaVersion"`
	FiscalYear    int                `yaml:"fiscal_year" json:"fiscalYear"`
	From          Date               `yaml:"from" json:"from"`
	To            Date               `yaml:"to" json:"to"`
	Accounts      []PriorYearAccount `yaml:"accounts" json:"accounts"`
}

// PriorYearAccount is one account's figures last year.
type PriorYearAccount struct {
	Account string           `yaml:"account" json:"account"`
	Type    AccountType      `yaml:"type,omitempty" json:"type,omitempty"`
	Opening PriorYearAmounts `yaml:"opening,omitempty,flow" json:"opening,omitzero"`
	Months  []PriorYearMonth `yaml:"months,omitempty" json:"months,omitempty"`
}

// PriorYearAmounts is a pair of debit and credit totals.
type PriorYearAmounts struct {
	Debit  int64 `yaml:"debit,omitempty" json:"debit,omitzero"`
	Credit int64 `yaml:"credit,omitempty" json:"credit,omitzero"`
}

// PriorYearMonth is one calendar month's posted totals.
type PriorYearMonth struct {
	Month  string `yaml:"month" json:"month"` // YYYY-MM
	Debit  int64  `yaml:"debit,omitempty" json:"debit,omitzero"`
	Credit int64  `yaml:"credit,omitempty" json:"credit,omitzero"`
}

var priorYearMonth = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)

// ParsePriorYearFile reads FilePriorYear; a missing file is os.ErrNotExist.
// scale is the book's currency scale, which version 2 amounts are written at.
func ParsePriorYearFile(path string, scale int) (PriorYear, error) {
	file, err := os.Open(path)
	if err != nil {
		return PriorYear{}, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, MaxPriorYearBytes+1))
	if err != nil {
		return PriorYear{}, err
	}
	return ParsePriorYearBytes(raw, scale)
}

// priorYearFile is the file's shape: the amounts stay YAML scalars until
// the schema version says how to read them.
type priorYearFile struct {
	SchemaVersion int                    `yaml:"schema_version"`
	FiscalYear    int                    `yaml:"fiscal_year"`
	From          Date                   `yaml:"from"`
	To            Date                   `yaml:"to"`
	Accounts      []priorYearFileAccount `yaml:"accounts"`
}

type priorYearFileAccount struct {
	Account string               `yaml:"account"`
	Type    AccountType          `yaml:"type,omitempty"`
	Opening priorYearFileAmounts `yaml:"opening,omitempty,flow"`
	Months  []priorYearFileMonth `yaml:"months,omitempty"`
}

type priorYearFileAmounts struct {
	Debit  yaml.Node `yaml:"debit,omitempty"`
	Credit yaml.Node `yaml:"credit,omitempty"`
}

type priorYearFileMonth struct {
	Month  string    `yaml:"month"`
	Debit  yaml.Node `yaml:"debit,omitempty"`
	Credit yaml.Node `yaml:"credit,omitempty"`
}

// The written shape: absent amounts are left out.
type priorYearOut struct {
	SchemaVersion int                   `yaml:"schema_version"`
	FiscalYear    int                   `yaml:"fiscal_year"`
	From          Date                  `yaml:"from"`
	To            Date                  `yaml:"to"`
	Accounts      []priorYearOutAccount `yaml:"accounts"`
}

type priorYearOutAccount struct {
	Account string              `yaml:"account"`
	Type    AccountType         `yaml:"type,omitempty"`
	Opening *priorYearOutAmount `yaml:"opening,omitempty,flow"`
	Months  []priorYearOutMonth `yaml:"months,omitempty"`
}

type priorYearOutAmount struct {
	Debit  *yaml.Node `yaml:"debit,omitempty"`
	Credit *yaml.Node `yaml:"credit,omitempty"`
}

type priorYearOutMonth struct {
	Month  string     `yaml:"month"`
	Debit  *yaml.Node `yaml:"debit,omitempty"`
	Credit *yaml.Node `yaml:"credit,omitempty"`
}

// ParsePriorYearBytes parses and checks the file: known fields only, one
// entry per account, months in YYYY-MM within from and to. Version 1
// amounts are minor-unit integers; version 2 amounts are decimals at scale.
func ParsePriorYearBytes(raw []byte, scale int) (PriorYear, error) {
	if len(raw) > MaxPriorYearBytes {
		return PriorYear{}, fmt.Errorf("%s exceeds %d bytes", FilePriorYear, MaxPriorYearBytes)
	}
	var f priorYearFile
	var node yaml.Node
	if err := yaml.Unmarshal(raw, &node); err != nil {
		return PriorYear{}, fmt.Errorf("%s: %w", FilePriorYear, err)
	}
	if err := rejectFractions(&node, reflect.TypeOf(f)); err != nil {
		return PriorYear{}, fmt.Errorf("%s: %w", FilePriorYear, err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return PriorYear{}, fmt.Errorf("%s: %w", FilePriorYear, err)
	}
	if f.SchemaVersion != 1 && f.SchemaVersion != PriorYearSchemaVersion {
		return PriorYear{}, fmt.Errorf("%s: schema_version must be %d (or 1, written by an earlier iris)", FilePriorYear, PriorYearSchemaVersion)
	}
	if f.FiscalYear == 0 || f.From.IsZero() || f.To.IsZero() || f.To.Before(f.From.Time) {
		return PriorYear{}, fmt.Errorf("%s: fiscal_year, from and to are required, from on or before to", FilePriorYear)
	}
	// Every comparison adds up some of these amounts, so it can't overflow
	// while all of them together fit.
	var total int64
	amount := func(where string, n yaml.Node) (int64, error) {
		text, ok, err := amountNodeText(n)
		if err != nil {
			return 0, fmt.Errorf("%s: %s: %w", FilePriorYear, where, err)
		}
		if !ok {
			return 0, nil
		}
		var v int64
		if f.SchemaVersion == 1 {
			v, err = strconv.ParseInt(text, 10, 64)
		} else {
			v, err = ParseDecimalAmount(text, scale)
		}
		if err != nil || v < 0 {
			return 0, fmt.Errorf("%s: %s: %q is not a non-negative amount at scale %d", FilePriorYear, where, text, scale)
		}
		if total, err = money.Add(total, v); err != nil {
			return 0, fmt.Errorf("%s: %s: %w", FilePriorYear, where, err)
		}
		return v, nil
	}
	p := PriorYear{SchemaVersion: f.SchemaVersion, FiscalYear: f.FiscalYear, From: f.From, To: f.To}
	first, last := p.From.Format("2006-01"), p.To.Format("2006-01")
	seen := map[string]bool{}
	for i, a := range f.Accounts {
		if a.Account == "" || seen[a.Account] {
			return PriorYear{}, fmt.Errorf("%s: accounts[%d]: account missing or listed twice", FilePriorYear, i)
		}
		seen[a.Account] = true
		acct := PriorYearAccount{Account: a.Account, Type: a.Type}
		var err error
		if acct.Opening.Debit, err = amount(a.Account+" opening debit", a.Opening.Debit); err != nil {
			return PriorYear{}, err
		}
		if acct.Opening.Credit, err = amount(a.Account+" opening credit", a.Opening.Credit); err != nil {
			return PriorYear{}, err
		}
		for _, m := range a.Months {
			if !priorYearMonth.MatchString(m.Month) || m.Month < first || m.Month > last {
				return PriorYear{}, fmt.Errorf("%s: %s: month %q is not a YYYY-MM between %s and %s", FilePriorYear, a.Account, m.Month, first, last)
			}
			month := PriorYearMonth{Month: m.Month}
			if month.Debit, err = amount(a.Account+" "+m.Month+" debit", m.Debit); err != nil {
				return PriorYear{}, err
			}
			if month.Credit, err = amount(a.Account+" "+m.Month+" credit", m.Credit); err != nil {
				return PriorYear{}, err
			}
			acct.Months = append(acct.Months, month)
		}
		p.Accounts = append(p.Accounts, acct)
	}
	return p, nil
}

// MarshalPriorYear renders the file `iris yearend` writes, at the current
// schema version: amounts as decimals at the book's scale.
func MarshalPriorYear(p PriorYear, scale int) ([]byte, error) {
	scalar := func(minor int64) *yaml.Node {
		if minor == 0 {
			return nil
		}
		return amountScalar(minor, scale)
	}
	f := priorYearOut{SchemaVersion: PriorYearSchemaVersion, FiscalYear: p.FiscalYear, From: p.From, To: p.To}
	for _, a := range p.Accounts {
		acct := priorYearOutAccount{Account: a.Account, Type: a.Type}
		if a.Opening.Debit != 0 || a.Opening.Credit != 0 {
			acct.Opening = &priorYearOutAmount{Debit: scalar(a.Opening.Debit), Credit: scalar(a.Opening.Credit)}
		}
		for _, m := range a.Months {
			acct.Months = append(acct.Months, priorYearOutMonth{Month: m.Month, Debit: scalar(m.Debit), Credit: scalar(m.Credit)})
		}
		f.Accounts = append(f.Accounts, acct)
	}
	var buf bytes.Buffer
	buf.WriteString("# Last year's figures, written by `iris yearend` from last year's book.\n")
	buf.WriteString("# Amounts are in the book currency, as journal files write them. Re-run\n")
	buf.WriteString("# `iris yearend` there to refresh them; edits here change only this book's\n")
	buf.WriteString("# comparisons.\n")
	if err := booktext.EncodeYAML(&buf, f); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
