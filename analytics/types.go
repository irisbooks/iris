// Package analytics compiles file-first accounting facts into a disposable,
// queryable portfolio. It never fetches prices or changes the source ledger.
package analytics

import (
	"encoding/json/jsontext"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/money"
)

const SchemaVersion = 7

type Book struct {
	Config   book.Config
	Chart    book.ChartOfAccounts
	Journals []book.Journal
	Assets   []book.Asset
	Revision string
	// Unreadable is set by a loader that could not read this book's sources;
	// the compiler then leaves the book out and reports this text.
	Unreadable string `json:",omitempty"`
	// Excluded is the networth.Excluded… reason to report for an Unreadable
	// book; empty reports it as unreadable.
	Excluded string `json:",omitempty"`
}
type Input struct {
	Books       []Book
	Prices      []Price
	Currency    string
	Scale       int
	GeneratedAt time.Time
}
type Generation struct {
	SchemaVersion int    `json:"schema_version"`
	GeneratedAt   string `json:"generated_at"`
	Currency      string `json:"currency"`
	Scale         int    `json:"scale"`
}
type Source struct {
	BookID     string `json:"book_id"`
	Name       string `json:"name"`
	FiscalYear int    `json:"fiscal_year"`
	Revision   string `json:"revision"`
	From       string `json:"from_date"`
	Until      string `json:"until_date"`
}
type Line struct {
	BookID    string `json:"book_id"`
	Source    string `json:"source"`
	Date      string `json:"date"`
	Account   string `json:"account"`
	Unit      string `json:"unit"`
	Debit     int64  `json:"debit"`
	Credit    int64  `json:"credit"`
	Quantity  int64  `json:"quantity"`
	Opening   bool   `json:"opening"`
	LineIndex int    `json:"line_index"`
}
type State struct {
	BookID          string `json:"book_id"`
	Account         string `json:"account"`
	Unit            string `json:"unit"`
	Date            string `json:"date"`
	Sequence        int    `json:"sequence"`
	Currency        string `json:"currency"`
	Scale           int    `json:"scale"`
	UnitScale       int    `json:"unit_scale"`
	Quantity        int64  `json:"quantity"`
	CarryingValue   int64  `json:"carrying_value"`
	AcquisitionCost *int64 `json:"acquisition_cost"`
	BasisCurrency   string `json:"basis_currency"`
	Kind            string `json:"kind"`
	Source          string `json:"source"`
	StaleAfter      string `json:"stale_after"`
	InventoryMethod string `json:"inventory_method"`
	// Contra marks a contra account (the chart's contra): it stands on the
	// other side by design, so Net Worth's sign check skips it.
	Contra bool `json:"contra"`
}
type Price struct {
	Unit     string        `json:"unit"`
	Currency string        `json:"currency"`
	Date     string        `json:"date"`
	Price    money.Decimal `json:"price"`
	Source   string        `json:"source"`
}
type Coverage struct {
	BookID  string `json:"book_id"`
	Account string `json:"account"`
	Unit    string `json:"unit"`
	Date    string `json:"date"`
	Reason  string `json:"reason"`
	Source  string `json:"source"`
}
type Dataset struct {
	Generation   []Generation
	Sources      []Source
	Lines        []Line
	States       []State
	Prices       []Price
	Coverage     []Coverage
	Openings     map[string][]book.InventoryOpening
	RecordFields []RecordFields
	Unreadable   []Unreadable `json:",omitempty"`
}

// Unreadable names a book left out of the Dataset because its sources could
// not be compiled, with the reason. Its other books are unaffected.
type Unreadable struct {
	BookID     string `json:"book_id"`
	Name       string `json:"name"`
	FiscalYear int    `json:"fiscal_year"`
	Detail     string `json:"detail"`
	// Reason is the networth.Excluded… reason; empty means unreadable.
	Reason string `json:"reason,omitempty"`
	cause  error
}

// RecordFields has one row per original source grain, independent of the
// compiler's unit-first inventory ordering. -1 identifies a whole record.
type RecordFields struct {
	BookID    string         `json:"book_id"`
	Kind      string         `json:"kind"`
	Path      string         `json:"path"`
	LineIndex int            `json:"line_index"`
	Extra     jsontext.Value `json:"extra"`
	ValueText jsontext.Value `json:"value_text"`
}
