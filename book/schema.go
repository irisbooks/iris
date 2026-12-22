// Package book defines the IrisBooks book file format.
//
// A book is a directory on the user's disk containing one set of
// accounting records as plain files:
//
//	config/        YAML — book metadata, chart of accounts, rules
//	raw/           source documents (PDFs, CSVs, images) — untouched by us
//	journals/      journal entries as markdown + YAML frontmatter
//	seals/         legacy local seal files (period closes live server-side)
//	notes/         shared coordination markdown (todos, decisions, workflow)
//	compiled/      AI-maintained reports derived from journals
//
// Every user-authored file is markdown + YAML frontmatter. This package
// provides the schema types, a canonicalizer for deterministic hashing,
// and a parser that operates on that canonical form.
package book

import (
	"fmt"
	"slices"
	"time"

	"github.com/irisbooks/iris/internal/bykey"
)

// SchemaVersion is the current book format schema version. Breaking changes
// bump this; records must be resolved and validated before accounting.
const SchemaVersion = 1

// ---------------------------------------------------------------------------
// Book config types
// ---------------------------------------------------------------------------

// Config is the root config document (config/book.yaml).
//
// Region and Language are separate concerns:
//   - Region drives tax regime, legal entity forms, fiscal-year defaults,
//     compliance requirements. ISO 3166-1 alpha-2 (e.g. "JP").
//   - Language drives display strings, starter chart account paths, help
//     text. ISO 639-1 (e.g. "ja"). A Japanese corporation with bilingual
//     owners can use region=JP, language=en.
type Config struct {
	SchemaVersion    int                `yaml:"schema_version" json:"schemaVersion"`
	BookID           string             `yaml:"book_id" json:"bookId"`
	OpeningInventory []InventoryOpening `yaml:"opening_inventory,omitempty" json:"openingInventory,omitempty"`
	Name             string             `yaml:"name" json:"name"`
	Region           string             `yaml:"region" json:"region"` // ISO 3166-1 alpha-2
	// Overlay is a legacy scalar exact selection. Both scalar/plural selections
	// require authoritative Book copies. Omitted/empty selections are off.
	Overlay string `yaml:"overlay,omitempty" json:"overlay,omitempty"`
	// Overlays is an unordered set of exact published pins; mutually exclusive with Overlay.
	Overlays []string `yaml:"overlays,omitempty" json:"overlays,omitempty"`
	Language string   `yaml:"language" json:"language"` // ISO 639-1
	Currency string   `yaml:"currency" json:"currency"`
	// Scale is the minor-unit exponent: 0 for JPY/KRW/VND (whole-unit
	// currencies), 2 for USD/EUR/GBP/… (cents), 3 for BHD/KWD/OMR. Every
	// journal_lines.debit / .credit is stored as an integer in 10^-Scale
	// units of Currency. Defaulted from Currency at `iris init` time via
	// book.DefaultScale, also used when scale is omitted in YAML. The
	// validator warns when a well-known currency
	// carries a non-conventional scale, but doesn't refuse — exotic
	// currencies and intentional overrides are tolerated.
	Scale            int `yaml:"scale" json:"scale"`
	FiscalStartMonth int `yaml:"fiscal_start_month" json:"fiscalStartMonth"` // 1-12
	// FiscalYear is the fiscal year this book covers, begins-in (2026 on
	// an April-start book is 2026-04-01..2027-03-31). A book is one
	// business for one fiscal year: `iris init` sets it, and
	// `iris yearend` ends the year by copying out the next year's book.
	// Zero on books made before that — they hold every year and keep
	// working.
	FiscalYear int `yaml:"fiscal_year,omitempty" json:"fiscalYear,omitzero"`

	// StrictAccounts gates the UNKNOWN_ACCOUNT invariant. Pointer
	// distinguishes "absent" (nil → strict, current behavior) from
	// "explicitly relaxed" (&false → orphan account refs surface as
	// warnings instead of errors). The lenient mode supports the simplest
	// books where accounts are free-text with naming conventions and the
	// chart-of-accounts is optional or partial. Use StrictAccountsEnabled
	// to read the effective value.
	StrictAccounts *bool `yaml:"strict_accounts,omitempty" json:"strictAccounts,omitempty"`

	// Units overrides built-in currency precision and declares custom units
	// (crypto, metals, shares, etc.). Journal quantity resolution checks these
	// entries first, then DefaultScale for known currency symbols. Currency
	// and Scale independently define the book's monetary amount precision.
	Units []UnitDef `yaml:"units,omitempty" json:"units,omitempty"`

	CreatedAt time.Time `yaml:"created_at" json:"createdAt"`

	// Archive marks a downloaded + unzipped per-FY archive folder; nil
	// on a live book. When Archive.Locked is true, every IrisBooks tool
	// treats the folder as historical: read-only, no sync, no login.
	Archive *ArchiveMarker `yaml:"archive,omitempty" json:"archive,omitempty"`

	// Extra captures jurisdiction-specific book settings — notably the JP
	// `consumption_tax:` block — as opaque passthrough via yaml.v3's
	// inline mechanism. The region-agnostic engine ignores them; the
	// region overlay selected via Region reads its own concern block
	// (the JP rules read `book.consumption_tax`, see iris/overlays/jp@<version>).
	// See architecture/2026-06-20-region-discriminated-overlays.md.
	Extra map[string]any `yaml:",inline" json:"extra,omitempty"`
}

// InventoryOpening preserves independently usable acquisition basis at annual
// rollover. Amounts are held in book-currency minor units and quantities at
// the unit's scale; book.yaml writes both as decimals (opening_inventory.go).
// Carrying value and acquisition cost remain separate.
type InventoryOpening struct {
	Account              string                `yaml:"account" json:"account"`
	Unit                 string                `yaml:"unit" json:"unit"`
	Method               string                `yaml:"method,omitempty" json:"method,omitempty"`
	Quantity             int64                 `yaml:"quantity" json:"quantity"`
	CarryingValueMinor   *int64                `yaml:"carrying_value_minor,omitempty" json:"carryingValueMinor,omitempty"`
	AcquisitionCostMinor *int64                `yaml:"acquisition_cost_minor" json:"acquisitionCostMinor"`
	Lots                 []InventoryOpeningLot `yaml:"lots,omitempty" json:"lots,omitempty"`
	// Allocation basis may differ from the recorded carrying/acquisition cost
	// when an explicitly selected policy rounds and carries unit costs.
	AllocationCostMinor *int64 `yaml:"allocation_cost_minor,omitempty" json:"allocationCostMinor,omitempty"`
	AllocationPolicy    string `yaml:"allocation_policy,omitempty" json:"allocationPolicy,omitempty"`
}
type InventoryOpeningLot struct {
	ID        string `yaml:"id" json:"id"`
	Date      Date   `yaml:"date" json:"date"`
	Quantity  int64  `yaml:"quantity" json:"quantity"`
	CostMinor int64  `yaml:"cost_minor" json:"costMinor"`
}

// ArchiveMarker is the `archive:` block injected into config/book.yaml
// when an archive zip is built. Its presence + Locked=true is what
// flips the CLI / desktop into archive-mode.
//
// SourceBookID is the original (live) book id this archive was minted
// from.
type ArchiveMarker struct {
	ArchivedAt   time.Time `yaml:"archived_at" json:"archivedAt"`
	SourceBookID string    `yaml:"source_book_id" json:"sourceBookId"`
	FiscalYear   int       `yaml:"fiscal_year" json:"fiscalYear"`
	Locked       bool      `yaml:"locked" json:"locked"`
}

// IsArchive reports whether this config flips the tool into archive
// (read-only) mode. The marker must be present AND Locked=true; an
// `archive:` block with locked=false is treated as a live book (a
// human-edited override path for re-opening for amendment).
func (c Config) IsArchive() bool {
	return c.Archive != nil && c.Archive.Locked
}

// SelectedPins are the exact packages the book enables: Overlays, or the
// legacy scalar Overlay. Never nil; empty when the book selects none.
func (c Config) SelectedPins() []string {
	if c.Overlays != nil {
		return c.Overlays
	}
	if c.Overlay != "" {
		return []string{c.Overlay}
	}
	return []string{}
}

// StrictAccountsEnabled reports the effective value of strict_accounts.
// Default (nil pointer / field absent) is true — orphan account refs
// remain a hard error, matching pre-flag behavior. Only an explicit
// `strict_accounts: false` opts the book into lenient mode.
func (c Config) StrictAccountsEnabled() bool {
	if c.StrictAccounts == nil {
		return true
	}
	return *c.StrictAccounts
}

// ---------------------------------------------------------------------------
// Chart of accounts
// ---------------------------------------------------------------------------

// ChartOfAccounts is the root config document (config/chart-of-accounts.yaml).
type ChartOfAccounts struct {
	SchemaVersion int       `yaml:"schema_version" json:"schemaVersion"`
	Accounts      []Account `yaml:"accounts" json:"accounts"`
}

// Account describes a single account in the chart.
//
// Normal side (debit for assets/expenses, credit for liabilities/equity/
// income) is derived from Type via accounting.NormalSide — not declared
// per-account. A contra account keeps its type and names what it is
// deducted from in Contra instead of declaring the inverted side.
type Account struct {
	Path string      `yaml:"path" json:"path"`                     // e.g. 資産:銀行 or Assets:Bank; journals name the account by it
	Code string      `yaml:"code,omitempty" json:"code,omitempty"` // optional accounting code, shown on reports
	Type AccountType `yaml:"type" json:"type"`                     // asset | liability | equity | income | expense
	// Description says what the account is for, in the owner's words: what
	// goes here and what doesn't. It is shown wherever accounts are listed
	// or picked, to people and to the AI choosing an account; nothing
	// computes with it.
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	// Closed is the last day the account is used (a bank account closed,
	// a loan repaid). Its entries up to that day stay as they are; a line
	// dated after it is flagged (accounting.ClosedAccountLines), and
	// account pickers leave the account out for later dates. A warning,
	// not a refusal: a closing interest payment can still land late.
	Closed Date `yaml:"closed,omitempty" json:"closed,omitzero"`
	// Owner marks the owner's personal draw / contribution account (JP
	// 事業主貸 / 事業主借). Some regimes type these asset / liability so the
	// statutory balance sheet lays out as required, but they are the
	// owner's own money moving in and out, not something the business owns
	// or owes — Net Worth leaves them out. Types and reports are unchanged.
	Owner bool `yaml:"owner,omitempty" json:"owner,omitzero"`
	// RetainedEarnings marks the equity account `iris yearend` folds the
	// year's net income into (資本:元入金 for a sole proprietor,
	// 純資産:繰越利益剰余金 for a company). At most one account, and only an
	// equity one, may set it. Unset everywhere, the chart's only equity
	// account is used.
	RetainedEarnings bool `yaml:"retained_earnings,omitempty" json:"retainedEarnings,omitzero"`
	// Contra makes this a contra account (評価勘定: 減価償却累計額,
	// 貸倒引当金, 売上値引) deducted from the path it names: an account
	// (shown as a deduction under it, 個別控除) or a parent path (deducted
	// from that group's total, 一括控除). It keeps its own type, which must
	// match the target's; its balance stands on the other side.
	Contra string `yaml:"contra,omitempty" json:"contra,omitempty"`
	// Section places the account on the statements (book.Section: sales,
	// cost_of_sales, operating, non_operating, extraordinary, income_tax,
	// current, non_current); the book's layout groups and subtotals the
	// sections. Unset, an account takes its contra target's section, else
	// its nearest listed parent's, else it is unclassified.
	Section Section `yaml:"section,omitempty" json:"section,omitempty"`
	// Cash marks an asset account as cash or a cash equivalent, the
	// accounts the cash flow statement follows.
	Cash bool `yaml:"cash,omitempty" json:"cash,omitzero"`
	// CashFlow overrides the layout's cash flow category for movements
	// against this account (short-term borrowings are current but
	// financing).
	CashFlow CashFlow `yaml:"cash_flow,omitempty" json:"cashFlow,omitempty"`
}

// AccountType classifies an account into the five standard categories.
type AccountType string

const (
	AccountAsset     AccountType = "asset"
	AccountLiability AccountType = "liability"
	AccountEquity    AccountType = "equity"
	AccountIncome    AccountType = "income"
	AccountExpense   AccountType = "expense"
)

// IsValid reports whether t is one of the five account types.
func (t AccountType) IsValid() bool {
	switch t {
	case AccountAsset, AccountLiability, AccountEquity, AccountIncome, AccountExpense:
		return true
	}
	return false
}

// Side indicates which side of a journal entry (debit or credit).
type Side string

const (
	SideDebit  Side = "debit"
	SideCredit Side = "credit"
)

// ---------------------------------------------------------------------------
// Units
// ---------------------------------------------------------------------------

// Units is an in-memory unit table threaded into ParseJournalBytes /
// SerializeJournal to resolve per-unit scale. It is built from
// Config.Units (the `units:` list in config/book.yaml) via
// Config.UnitTable — there is no longer a separate config/units.yaml.
//
// Scale is universal — a property of the unit itself, not the
// jurisdiction. Jurisdiction-specific treatment of a unit (cost-basis
// method, income class, …) is decoded by the region overlay selected
// via book.yaml `region`, not stored on the unit entry.
type Units struct {
	Units []UnitDef
}

// UnitTable wraps the book config's declared units as a Units value for
// threading into ParseJournalBytes / SerializeJournal, with built-in
// currency precision resolved by Lookup.
func (c Config) UnitTable() Units { return Units{Units: c.Units} }

// UnitDef declares the precision (and optionally a display name) for a
// single unit. The Symbol is the canonical identifier used on
// journal-line `unit:` fields — case-sensitive, no whitespace. Scale is
// universal — a property of the unit, not the jurisdiction.
//
// Per-unit jurisdiction policy (JP cost-basis method / income class on
// disposal, etc.) is intentionally absent — it had no engine consumer
// (YAGNI). When one lands it rides as a concern field decoded by the
// region overlay selected via book.yaml `region`, per
// architecture/2026-06-20-region-discriminated-overlays.md.
type UnitDef struct {
	Symbol string `yaml:"symbol" json:"symbol"`                 // canonical id, e.g. "BTC"
	Scale  int    `yaml:"scale" json:"scale"`                   // decimal places
	Name   string `yaml:"name,omitempty" json:"name,omitempty"` // optional display name
}

// Lookup resolves explicit unit definitions first, then built-in currency
// precision. Unknown symbols require an explicit definition.
func (us Units) Lookup(symbol string) (UnitDef, bool) {
	for _, u := range us.Units {
		if u.Symbol == symbol {
			return u, true
		}
	}
	if scale, ok := DefaultScale(symbol); ok {
		return UnitDef{Symbol: symbol, Scale: scale}, true
	}
	return UnitDef{}, false
}

// ---------------------------------------------------------------------------
// Rules
// ---------------------------------------------------------------------------

// Rules is the categorization rules document (config/rules.yaml).
type Rules struct {
	SchemaVersion  int            `yaml:"schema_version"`
	Categorization []CategoryRule `yaml:"categorization,omitempty"`
}

// CategoryRule is a single pattern-based categorization suggestion.
type CategoryRule struct {
	When    RuleMatch    `yaml:"when"`
	Propose RuleProposal `yaml:"propose"`
}

// RuleMatch describes conditions under which a rule fires.
type RuleMatch struct {
	PayeeMatches   string `yaml:"payee_matches,omitempty"`
	AttachmentType string `yaml:"attachment_type,omitempty"` // matches the primary attachment's type
	MemoMatches    string `yaml:"memo_matches,omitempty"`
	// AmountMin and AmountMax are decimal text in the book's currency,
	// written as journal amounts are (`50000`, `49.99`).
	AmountMin string `yaml:"amount_min,omitempty"`
	AmountMax string `yaml:"amount_max,omitempty"`
}

// RuleProposal describes what the rule suggests when it fires.
type RuleProposal struct {
	Account    string  `yaml:"account"`
	TaxCode    string  `yaml:"tax_code,omitempty"`
	Confidence float64 `yaml:"confidence,omitempty"`
}

// ---------------------------------------------------------------------------
// Journal entries
// ---------------------------------------------------------------------------

// Journal is a single accounting entry, stored as markdown + YAML frontmatter.
//
// The filename (without extension) is the canonical identity of an entry.
// References use wiki-link style: [[2026-04-16-amazon-j001]]. No separate
// `id` field — the filename is the single source of truth.
//
// The Body field contains the free-form markdown body of the file (after the
// closing frontmatter delimiter). It is preserved as opaque bytes through
// canonicalization — the frontmatter is the structured view.
type Journal struct {
	SchemaVersion int           `yaml:"schema_version" json:"schemaVersion"`
	Date          Date          `yaml:"date" json:"date"`
	Payee         string        `yaml:"payee,omitempty" json:"payee"`
	Status        JournalStatus `yaml:"status" json:"status"`
	Tags          []string      `yaml:"tags,omitempty" json:"tags"`
	Attachments   []Attachment  `yaml:"attachments,omitempty" json:"attachments,omitempty"`
	Lines         []JournalLine `yaml:"lines" json:"lines"`

	// Extra keeps the frontmatter keys this struct doesn't name, as a line's
	// Extra does, so rewriting an entry (recording a package's suggestion,
	// say) keeps what a person or an assistant added. The engine never reads
	// it.
	Extra map[string]any `yaml:",inline" json:"extra,omitempty"`

	// Body and FilePath are not serialized to frontmatter but ARE serialized
	// to JSON for IPC so the UI can round-trip the full entry.
	Body     string `yaml:"-" json:"body"`
	FilePath string `yaml:"-" json:"filePath"`
}

// JournalStatus is the lifecycle stage of an entry.
//
// Users can transition in either direction (e.g. reopen a posted entry to fix
// a typo). Whether an entry is "closed" (covered by a fiscal-year seal) is
// derived from seals/, not stored in the frontmatter — see IRISBOOK-SPEC §8.4.
type JournalStatus string

const (
	StatusDraft  JournalStatus = "draft"  // not yet on the books; excluded from reports
	StatusPosted JournalStatus = "posted" // accepted into books

	// legacyStatusWorking is the pre-release spelling of StatusDraft.
	// Accepted on read (normalized to StatusDraft) so existing books
	// keep parsing; rewritten to `draft` on the next write. Remove the
	// alias once known books have been rewritten.
	legacyStatusWorking JournalStatus = "working"
)

// ValidStatuses returns all defined status values. Two states only:
// review is the act of flipping draft -> posted, not a stored stage.
// (A `reviewed` value existed pre-release and was cut: no lens ever
// consumed it, and a mutable enum bit can't say who reviewed or survive
// an edit-after-review — an accountant review flow needs review
// records, not a third status.)
func ValidStatuses() []JournalStatus {
	return []JournalStatus{StatusDraft, StatusPosted}
}

// IsValid reports whether s is a defined status.
func (s JournalStatus) IsValid() bool { return slices.Contains(ValidStatuses(), s) }

// NormalizeStatus maps legacy status spellings onto the current enum.
// Parse paths call this so downstream code only ever sees canonical
// values.
func NormalizeStatus(s JournalStatus) JournalStatus {
	if s == legacyStatusWorking {
		return StatusDraft
	}
	return s
}

// Attachment is one file referenced from a journal entry. A typed
// attachment (Type != "") is the entry's causal source — the origin
// document the entry was derived from. An untyped attachment is
// supporting material (contracts, correspondence, anything alongside
// the source). See IRISBOOK-SPEC §8.5.
//
// When a tool must pick a single "primary" source — e.g. for rule
// matching or audit-export labeling — it uses the first typed
// attachment in list order. The "manual entry" case (no causal
// document) corresponds to a journal with zero typed attachments.
//
// Locator is a free-form fragment pointer into the file, used when
// the causal source is a row/page within a larger document
// (e.g. "L47" for line 47 of a CSV, "p3" for page 3 of a PDF).
// Tools MAY ignore locators they don't understand.
type Attachment struct {
	Path    string         `yaml:"path" json:"path"`
	Type    AttachmentType `yaml:"type,omitempty" json:"type,omitempty"`
	Locator string         `yaml:"locator,omitempty" json:"locator,omitempty"`
}

// AttachmentType is the provenance kind of a causal-source attachment.
// Empty string on supporting (non-causal) attachments.
type AttachmentType string

const (
	AttachmentBankStatement AttachmentType = "bank_statement"
	AttachmentReceipt       AttachmentType = "receipt"
	AttachmentInvoice       AttachmentType = "invoice"
)

// IsValid reports whether t is a defined causal-source type.
// Empty t (supporting attachment) returns false.
func (t AttachmentType) IsValid() bool {
	switch t {
	case AttachmentBankStatement, AttachmentReceipt, AttachmentInvoice:
		return true
	}
	return false
}

// TagOpeningBalance marks a book's opening-balances entry (期首残高 /
// 開始仕訳): the one `iris yearend` writes as the first entry of the next
// year's book, or a user-authored opening entry at book inception.
// Balances need nothing special — it is the book's first entry — but
// cashflow skips it (a carried balance is not an inflow), and `iris
// yearend` never moves one into a book that gets its own. See
// architecture/2026-09-30-book-per-fiscal-year.md.
const TagOpeningBalance = "opening-balance"

// HasTag reports whether the journal carries the given tag.
func (j *Journal) HasTag(tag string) bool {
	for _, t := range j.Tags {
		if t == tag {
			return true
		}
	}
	return false
}

// PrimarySource returns the first typed attachment on j, the
// causal-source pick when a tool needs a single one. Returns
// nil when the journal has no typed attachments (manual entry).
func (j *Journal) PrimarySource() *Attachment {
	for i := range j.Attachments {
		if j.Attachments[i].Type != "" {
			return &j.Attachments[i]
		}
	}
	return nil
}

// JournalLine is one debit or credit line within a journal entry.
//
// Amounts are integer minor units of the book currency (no floating
// point). Side records which key (`debit` or `credit`) was present in
// the source YAML — it remains the direction marker even when the
// numeric value is pending fill. The numeric value lives in Debit when
// Side==SideDebit (Credit is 0 on a debit line, and vice versa). A
// value of 0 on the side marked by Side means the value is awaiting
// fill by the booking engine; until that engine lands, journals with
// pending-fill lines won't pass balance validation, which is the
// intended gate.
//
// Quantity + Unit OPTIONALLY annotate the line with the non-book
// denomination it physically moves. They appear on lines whose account
// holds a non-JPY thing — USD bank balance, BTC wallet, ounces of
// gold, shares of MSFT. Debit/Credit remains the JPY translation.
// Quantity is ALWAYS POSITIVE when present — direction comes from
// Side (i.e. from the debit/credit marker), never from a signed
// Quantity. Both Quantity and Unit move together; the 95% of JPY-only
// lines carry neither.
//
// Lot identifies an acquisition origin or a selected disposal allocation.
// A disposal lot selects portions only under a specific-identification policy;
// recorded allocations do not constrain FIFO or moving-average comparisons.
type JournalLine struct {
	Lot      string `yaml:"lot,omitempty" json:"lot,omitempty"`
	Account  string `yaml:"account" json:"account"`
	Side     Side   `yaml:"-" json:"side,omitempty"`
	Debit    int64  `yaml:"debit,omitempty" json:"debit"`
	Credit   int64  `yaml:"credit,omitempty" json:"credit"`
	Quantity int64  `yaml:"quantity,omitempty" json:"quantity,omitzero"`
	Unit     string `yaml:"unit,omitempty" json:"unit,omitempty"`
	Memo     string `yaml:"memo,omitempty" json:"memo"`

	// Extra captures jurisdiction-specific line fields — notably the JP
	// `tax:` consumption-tax block — as opaque passthrough via yaml.v3's
	// inline mechanism. The region-agnostic engine round-trips these
	// without naming them; the region overlay selected by book.yaml
	// `region` decodes its own typed view from the same bytes. A
	// jurisdiction concept must never become a typed field on this
	// universal struct. See
	// architecture/2026-06-20-region-discriminated-overlays.md.
	Extra map[string]any `yaml:",inline" json:"extra,omitempty"`
}

// ---------------------------------------------------------------------------
// Fixed assets
// ---------------------------------------------------------------------------

// Asset is a single tracked fixed asset, stored as markdown + YAML
// frontmatter under assets/YYYY/. Like Journal, the filename (without
// .md) is the canonical identity — there is no asset_id field.
//
// Universal fields live at the top level. Jurisdiction-specific data
// (e.g. JP 耐用年数省令 classification, the toku_rei regime label,
// 償却資産税 metadata) sits at the top level too, grouped by concern,
// captured opaquely in Extra. The generic engine reads only the
// universal fields; the region overlay selected via book.yaml `region`
// decodes its own concern fields from Extra. See
// architecture/2026-06-20-region-discriminated-overlays.md.
//
// Account references (AssetAccount, DepreciationExpenseAccount,
// AccumulatedDepreciationAccount) are chart paths — same shape as
// journal_lines.account. AcquisitionJournal points at the journal
// file that posted the acquisition entry, using a `[[wikilink]]` to
// the journal filename (without .md) — same convention as inter-
// journal references in the markdown body.
//
// Body and FilePath are not serialized to frontmatter but ARE
// serialized to JSON for IPC so the UI can round-trip the full record.
type Asset struct {
	SchemaVersion   int    `yaml:"schema_version" json:"schemaVersion"`
	Name            string `yaml:"name" json:"name"`
	Category        string `yaml:"category,omitempty" json:"category,omitempty"` // free-form taxonomy, e.g. equipment.computer
	AcquisitionDate Date   `yaml:"acquisition_date" json:"acquisitionDate"`
	// AcquisitionCost is integer minor units of the book currency.
	AcquisitionCost  int64       `yaml:"acquisition_cost" json:"acquisitionCost"`
	SalvageValue     int64       `yaml:"salvage_value" json:"salvageValue"`
	UsefulLifeMonths int         `yaml:"useful_life_months" json:"usefulLifeMonths"`
	Method           AssetMethod `yaml:"method" json:"method"`

	// Schedule is the recorded depreciation table. When present it is
	// AUTHORITATIVE — the engine emits it verbatim instead of computing,
	// does not truncate it at disposal, and does not prorate it.
	//
	// This is how jurisdictional algorithms reach the books without
	// reaching the binary. JP 定率法 needs a switch to 改定償却率 once
	// the charge drops below 償却保証額; MACRS crosses over to
	// straight-line on a different trigger. Owning those means owning
	// every jurisdiction's forever, so instead the LLM composes the
	// table from the universal primitives in accounting/asset (see
	// DecliningTable / StraightLineTable), looks up the rates live, and
	// records the result here — where it is sealed and git-tracked, the
	// same way a 固定資産台帳 records 償却額 rather than a formula.
	//
	// The validator checks the table is well-formed and sums to
	// (cost - salvage). It CANNOT check that a switch landed in the
	// right period: a mis-timed switch still ascends and still sums,
	// because the final row absorbs the remainder. That blind spot is
	// why the calculator primitives exist — so the LLM never does
	// carry-forward arithmetic by hand.
	//
	// Provenance for the rates used (償却率 / 保証率 / 改定償却率 and
	// the table cited) rides in Extra as opaque concern fields, so a
	// reviewer can hand-check without the engine knowing what they mean.
	Schedule []ScheduleRow `yaml:"schedule,omitempty" json:"schedule,omitempty"`

	// ScheduleSource records where a recorded Schedule came from when a
	// region-overlay recipe produced it: overlay id@version, recipe id,
	// the bindings and primitive versions it ran under, and the params
	// it was given. It is provenance the validator acts on — the table is
	// REPLAYED (same recipe, same versions, same params) and a mismatch
	// is refused, which closes the blind spot the sum invariant cannot
	// see (a switch a period late still sums). Absent on hand-written or
	// hand-composed tables, which are checked for shape only. Params are
	// kept exactly as given (integer minor units, never scale-rendered);
	// the rates the LLM looked up live here, where a reviewer checks them
	// against the cited table.
	ScheduleSource *RecipeSource `yaml:"schedule_source,omitempty" json:"scheduleSource,omitempty"`

	// Chart paths — must exist in chart-of-accounts at write time
	// (AssetReferentialIntegrity invariant).
	AssetAccount                   string `yaml:"asset_account" json:"assetAccount"`
	DepreciationExpenseAccount     string `yaml:"depreciation_expense_account" json:"depreciationExpenseAccount"`
	AccumulatedDepreciationAccount string `yaml:"accumulated_depreciation_account" json:"accumulatedDepreciationAccount"`

	// AcquisitionJournal is the wikilink to the journal that posted
	// the acquisition entry, e.g. "[[2026-04-15-macbook-acq]]".
	// Empty until the user creates the matching journal.
	AcquisitionJournal string `yaml:"acquisition_journal,omitempty" json:"acquisitionJournal,omitempty"`

	// Disposal is absent until the asset is disposed of.
	Disposal *Disposal `yaml:"disposal,omitempty" json:"disposal,omitempty"`

	// Extra captures jurisdiction-specific fields (toku_rei,
	// shoukyaku_shisanzei, …) as opaque passthrough — yaml.v3's inline
	// mechanism decodes unknown top-level keys into map[string]any. The
	// generic engine ignores them; the region overlay's rules
	// (iris/overlays/<id>@<version>/, evaluated by iris/overlay) read their own
	// concern fields. yaml.v3 alphabetizes map keys on emit so round-trips
	// are canonical, regardless of source order.
	Extra map[string]any `yaml:",inline" json:"extra,omitempty"`

	Body     string `yaml:"-" json:"body"`
	FilePath string `yaml:"-" json:"filePath"`
}

// AssetMethod is the depreciation method for an asset. The universal
// engine ships these three; jurisdiction-specific regimes (e.g. JP
// 一括償却資産 / 即時償却) are introduced by region overlays as their
// own method strings, not baked into the universal enum.
type AssetMethod string

const (
	AssetMethodStraightLine     AssetMethod = "straight_line"
	AssetMethodDecliningBalance AssetMethod = "declining_balance"
	AssetMethodExpensed         AssetMethod = "expensed"
)

// IsValid reports whether m is a defined depreciation method.
func (m AssetMethod) IsValid() bool {
	switch m {
	case AssetMethodStraightLine, AssetMethodDecliningBalance, AssetMethodExpensed:
		return true
	}
	return false
}

// ValidAssetMethods returns all defined method values, in spec order.
func ValidAssetMethods() []AssetMethod {
	return []AssetMethod{
		AssetMethodStraightLine,
		AssetMethodDecliningBalance,
		AssetMethodExpensed,
	}
}

// ScheduleRow is one recorded depreciation charge: the month it lands
// in and the amount, in integer minor units of the book currency.
//
// Period is a month rather than a fiscal year because the engine is
// month-granular throughout — a row maps 1:1 onto an asset.Entry with
// no fiscal-calendar plumbing. That also means the schema mandates no
// cadence: annual books record one row per fiscal year dated the FY's
// last month, month-granular books record twelve. Both work unchanged.
type ScheduleRow struct {
	Period Month `yaml:"period" json:"period"`
	Amount int64 `yaml:"amount" json:"amount"`
}

// Disposal captures the disposal event for an asset.
//
// Proceeds is in integer minor units of the book currency. Journal is
// a wikilink to the disposal journal entry, matching
// Asset.AcquisitionJournal's shape.
type Disposal struct {
	Date     Date   `yaml:"date" json:"date"`
	Proceeds int64  `yaml:"proceeds" json:"proceeds"`
	Journal  string `yaml:"journal,omitempty" json:"journal,omitempty"`
}

const JournalPathsBookRelativeV1 = "book-relative-v1"

// RecipeSource is the provenance of a recipe-produced record — an
// asset's Schedule (Asset.ScheduleSource) or a Filing's figures. Overlay
// is the `<id>@<version>` pin the recipe ran under (`jp-tax-filing@2026.10.1`, or
// `book:<sha>` for a book-layer recipe); Recipe is the recipe's full id
// (`jp-declining-balance.teiritsu`); Bindings and Primitives are the engine versions the
// result depends on; Params are the recipe's inputs as given.
type RecipeSource struct {
	Overlay           string                    `yaml:"overlay" json:"overlay"`
	Recipe            string                    `yaml:"recipe" json:"recipe"`
	Bindings          int                       `yaml:"bindings" json:"bindings"`
	Primitives        map[string]int            `yaml:"primitives,omitempty" json:"primitives,omitempty"`
	Params            map[string]any            `yaml:"params" json:"params"`
	InventoryPolicies map[string]map[string]any `yaml:"inventory_policies,omitempty" json:"inventoryPolicies,omitempty"`
	// Empty retains the original host-supplied path convention for old filings.
	JournalPaths string `yaml:"journal_paths,omitempty" json:"journalPaths,omitempty"`
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// Date is a YAML/JSON-friendly date-only type (no time component).
// Serialized as "YYYY-MM-DD".
type Date struct {
	time.Time
}

// NewDate constructs a Date from year/month/day.
func NewDate(y int, m time.Month, d int) Date {
	return Date{time.Date(y, m, d, 0, 0, 0, 0, time.UTC)}
}

// MarshalYAML renders the date as YYYY-MM-DD.
func (d Date) MarshalYAML() (interface{}, error) {
	return d.Format("2006-01-02"), nil
}

// UnmarshalYAML parses YYYY-MM-DD.
func (d *Date) UnmarshalYAML(unmarshal func(interface{}) error) error {
	var s string
	if err := unmarshal(&s); err != nil {
		return err
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return err
	}
	d.Time = t
	return nil
}

// Month is a YAML/JSON-friendly month-only type, serialized as
// "YYYY-MM". The underlying time is midnight UTC on the first of the
// month, matching asset.Entry.Period's canonical form so recorded
// schedule rows and engine-computed entries compare equal.
type Month struct {
	time.Time
}

// NewMonth constructs a Month from year/month.
func NewMonth(y int, m time.Month) Month {
	return Month{time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)}
}

// MarshalYAML renders the month as YYYY-MM.
func (m Month) MarshalYAML() (interface{}, error) {
	return m.Format("2006-01"), nil
}

// UnmarshalYAML parses YYYY-MM. A full YYYY-MM-DD is rejected rather
// than truncated — a schedule row names a period, and silently
// dropping a day the author wrote would hide a shape mistake.
func (m *Month) UnmarshalYAML(unmarshal func(interface{}) error) error {
	var s string
	if err := unmarshal(&s); err != nil {
		return err
	}
	t, err := time.Parse("2006-01", s)
	if err != nil {
		return err
	}
	m.Time = t
	return nil
}

// MarshalJSON renders the month as "YYYY-MM".
func (m Month) MarshalJSON() ([]byte, error) {
	return []byte(`"` + m.Format("2006-01") + `"`), nil
}

// UnmarshalJSON parses "YYYY-MM".
func (m *Month) UnmarshalJSON(b []byte) error {
	s := string(b)
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return errInvalidDate
	}
	t, err := time.Parse("2006-01", s[1:len(s)-1])
	if err != nil {
		return err
	}
	m.Time = t
	return nil
}

// MarshalJSON renders the date as "YYYY-MM-DD".
func (d Date) MarshalJSON() ([]byte, error) {
	return []byte(`"` + d.Format("2006-01-02") + `"`), nil
}

// UnmarshalJSON parses "YYYY-MM-DD".
func (d *Date) UnmarshalJSON(b []byte) error {
	s := string(b)
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return errInvalidDate
	}
	t, err := time.Parse("2006-01-02", s[1:len(s)-1])
	if err != nil {
		return err
	}
	d.Time = t
	return nil
}

// ProjectionExtra preserves new overlay configuration in the existing opaque
// config projection, without changing the relational schema.
func (c Config) ProjectionExtra() map[string]any {
	out := make(map[string]any, len(c.Extra)+5)
	for k, v := range c.Extra {
		out[k] = v
	}
	if c.Overlays != nil {
		out["overlays"] = c.Overlays
	}
	// Preserve binding scalars that have no dedicated projection columns.
	for key, value := range map[string]string{"name": c.Name, "language": c.Language} {
		if value != "" {
			out[key] = value
		}
	}
	return out
}

// RestoreProjectionExtra reconstructs typed pins and binding scalars from the
// opaque server projection, leaving jurisdiction blocks in Extra.
func (c *Config) RestoreProjectionExtra() error {
	for key, dest := range bykey.All(map[string]*string{"name": &c.Name, "language": &c.Language}) {
		if raw, exists := c.Extra[key]; exists {
			value, ok := raw.(string)
			if !ok {
				return fmt.Errorf("%s must be a string", key)
			}
			*dest = value
			delete(c.Extra, key)
		}
	}
	raw, exists := c.Extra["overlays"]
	if !exists {
		return nil
	}
	switch values := raw.(type) {
	case []string:
		c.Overlays = append([]string{}, values...)
	case []any:
		c.Overlays = []string{}
		for _, v := range values {
			s, ok := v.(string)
			if !ok {
				return fmt.Errorf("overlays must be a list of strings")
			}
			c.Overlays = append(c.Overlays, s)
		}
	default:
		return fmt.Errorf("overlays must be a list of strings")
	}
	delete(c.Extra, "overlays")
	return nil
}
