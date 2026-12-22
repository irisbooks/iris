// Package validate is the write-boundary validator for the local-first
// sync API. Every PUT /v1/books/{id}/files/{path} runs through
// ValidatePath before the service hits S3 or DSQL; the goal is that a row
// in files always corresponds to bytes that parsed.
//
// Structural validation only — semantic checks (balanced debits/credits,
// known accounts, status transitions) live behind the structured
// POST /journals API and the stateful invariant package.
//
// The validator dispatches by path prefix. Known prefixes are parsed
// against the matching schema in internal/book. Unknown prefixes are
// rejected 400 so the reserved book subtrees cannot be polluted by
// typoed writes.
package validate

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/irisbooks/iris/book"
)

// Journal line-count limits.
//
// The hard cap exists because the server applies a journal write in ONE
// DSQL transaction — the files head, the file_history row, the journals
// row and every journal line — and DSQL rejects a transaction over 3000
// rows. Above the cap the write cannot commit at all, so it is rejected
// here, at the write boundary, where the user gets a clear error instead
// of a database failure.
//
// txCeilingLines is MEASURED, not estimated: 2997 lines commit and 2998
// are rejected (probed against the sync server's database, 2026-08-30).
// The cap counts distinct rows
// touched, so it is 3000 minus the three fixed rows every write carries.
// Notably it does NOT count secondary-index entries, and a rewrite costs
// the same as a create — both were assumed otherwise before the
// measurement.
//
// maxJournalLines is the PUBLISHED limit — the number users and their
// LLMs see, in the manual and in the rejection message. 999 is a product
// decision, not a derived one: a four-digit journal is a generator bug,
// not bookkeeping, and a three-digit cap is a number people can hold in
// their head and design around.
//
// It sits far below txCeilingLines on purpose. The technical ceiling is
// the point of FAILURE; the published cap is the point of REFUSAL, and
// keeping daylight between them means a journal we accept can still be
// edited, re-saved and migrated later even if a future write adds rows
// to the transaction. TestMaxJournalLines_UnderMeasuredCeiling pins the
// ordering.
//
// RE-RUN THE PROBE when the per-write row set changes, and move
// txCeilingLines to whatever it reports. maxJournalLines only needs
// revisiting if the ceiling ever drops near it.
const (
	txCeilingLines  = 2997
	maxJournalLines = 999
)

// PayloadKind identifies which branch of ParsedPayload is populated.
type PayloadKind string

const (
	KindJournal    PayloadKind = "journal"
	KindAsset      PayloadKind = "asset"
	KindBookConfig PayloadKind = "book_config"
	KindChart      PayloadKind = "chart"
	KindRules      PayloadKind = "rules"
	KindNote       PayloadKind = "note"
	KindRaw        PayloadKind = "raw"
	// KindFiling is a recorded return artifact (filings/*.md): parsed for
	// shape, replayed by the CLI against the journals; not projected.
	KindFiling PayloadKind = "filing"
	// KindOverlay is one file of the book's overlay layer
	// (config/overlays/*.yaml). Parsed as bounded YAML data here; only
	// local clients compile the complete layer.
	KindOverlay PayloadKind = "overlay"
	// KindOpaque is a tolerated path (e.g. compiled/, top-level README)
	// with no schema. Accepted as bytes but not projected.
	KindOpaque PayloadKind = "opaque"
)

// ParsedPayload is the successful output of ValidatePath. Exactly one of
// the typed-payload fields is populated for Kind ∈ {journal, book_config,
// chart, rules}; the others hold nil. Raw / note / opaque carry bytes
// only.
//
// Warnings holds non-blocking findings (Severity=warning) that did not
// fail validation but should still surface to the client. Errors travel
// via *Error; warnings travel here.
type ParsedPayload struct {
	Kind        PayloadKind
	Path        string
	Size        int
	ContentType string

	Journal *book.Journal
	// Scale is the currency scale a journal's amounts were parsed at, so a
	// later check can state them as decimals without reading the book again.
	Scale int
	// JournalViews holds every native-validated alternative, never extra
	// financial rows. Journal remains the declared default's read projection.
	JournalViews    []JournalViewPayload
	SourceViews     *book.ViewSet
	SourceViewNames []string
	Asset           *book.Asset
	AssetViews      []book.Asset
	Book            *book.Config
	Chart           *book.ChartOfAccounts
	Rules           *book.Rules
	Filing          *book.Filing
	// Body retains bounded reference bytes for the passive Overlay mirror.
	Body []byte

	Warnings []Issue
}

// Severity is the severity level of an Issue. Empty/SeverityError fails
// validation; SeverityWarning surfaces alongside a successful parse via
// ParsedPayload.Warnings.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Issue is a single field-level validation finding in the plan's error
// contract shape: { "field": "...", "message": "...", "severity": "..." }.
// Severity defaults to error when empty (omitted from JSON). Code is a
// stable machine-readable identifier (e.g. EMPTY_RAW, JOURNAL_EXTENSION,
// PATH_DATE_MISMATCH) used by the desktop attention queue and `iris
// organize` to match findings by class without parsing Message — see
// architecture/2026-05-06-conventions-over-validators.md.
//
// MsgCode + Args carry the localizable form (book.MsgCode template key +
// substitution map). Message is pre-rendered EN at construction so the
// existing wire contract is unchanged; Localize(lang) re-renders for
// surfaces that know the user's language. Both fields are JSON-omitted
// today — until the wire grows a locale-resolution policy, the
// pre-rendered EN Message is what callers see.
type Issue struct {
	Field    string         `json:"field"`
	Message  string         `json:"message"`
	Severity Severity       `json:"severity,omitempty"`
	Code     string         `json:"code,omitempty"`
	MsgCode  book.MsgCode   `json:"-"`
	Args     map[string]any `json:"-"`
	// Texts is the message pre-rendered per language for issues whose
	// template is not in the catalog (region-overlay rules carry their
	// own message.{en,ja}); Localize prefers it over MsgCode.
	Texts map[string]string `json:"-"`
	// Rule is the region-overlay rule id behind an OVERLAY_RULE issue
	// (e.g. asset.shoutoku-cost-max), so a client can name the rule;
	// `iris status --packages` shows it.
	Rule string `json:"rule,omitempty"`
}

// Localize renders the issue in the given language: the pre-rendered
// Texts when present (falling back to their EN), else the catalog
// template for MsgCode, else the pre-rendered Message (legacy emit sites
// or messages that aren't in the catalog yet).
func (i Issue) Localize(lang string) string {
	if t := i.Texts[lang]; t != "" {
		return t
	}
	if t := i.Texts["en"]; t != "" {
		return t
	}
	if i.MsgCode == "" {
		return i.Message
	}
	return book.FormatMessage(i.MsgCode, i.Args, lang)
}

// MsgError builds an error-severity Issue with a MsgCode template + args,
// pre-rendering the EN Message so legacy wire callers keep working. httpCode
// is the SCREAMING_SNAKE class (e.g. UNKNOWN_ACCOUNT, IMMUTABLE) — empty for
// structural validators where the handler renders PARSE_ERROR.
func MsgError(field, httpCode string, code book.MsgCode, args map[string]any) Issue {
	return Issue{
		Field:   field,
		Message: book.FormatMessage(code, args, "en"),
		Code:    httpCode,
		MsgCode: code,
		Args:    args,
	}
}

// MsgWarning is the Severity=warning variant of MsgError. Same arg shape.
func MsgWarning(field, httpCode string, code book.MsgCode, args map[string]any) Issue {
	return Issue{
		Field:    field,
		Message:  book.FormatMessage(code, args, "en"),
		Severity: SeverityWarning,
		Code:     httpCode,
		MsgCode:  code,
		Args:     args,
	}
}

// Error is returned by ValidatePath when the body does not satisfy the
// schema for its path prefix. The service layer wraps this in a
// ParseError; the HTTP handler renders it as 400 + PARSE_ERROR.
type Error struct {
	Path   string
	Issues []Issue
}

func (e *Error) Error() string {
	if len(e.Issues) == 0 {
		return fmt.Sprintf("validate %s: invalid", e.Path)
	}
	return fmt.Sprintf("validate %s: %s (%d issue(s))", e.Path, e.Issues[0].Message, len(e.Issues))
}

// ValidatePath validates with an empty unit table — equivalent to a
// book that declares no non-book units. Commodity-tagged journal lines
// (those with a `unit:`) fail to parse under this path. With no region,
// a journal's date warnings read today in UTC. File-mode and non-journal
// callers use it; the server write path threads the book's real unit
// table and region via ValidatePathWithUnits.
func ValidatePath(path string, body []byte, contentType string, scale int) (*ParsedPayload, error) {
	return ValidatePathWithUnits(path, body, contentType, scale, book.Units{}, "")
}

// ValidatePathWithUnits dispatches to a per-prefix validator. Content-type
// is advisory (only raw/ uses it today); callers pass "" when unknown.
//
// scale is the book's minor-unit exponent. It only matters for the
// journal branch — every other validator ignores it. Server callers
// read scale from book_config_projection; file-mode callers read it
// from the open book.Config. Pass 0 when no scale context exists
// (bootstrap before book.yaml has ever been written).
//
// units is the book's unit table (config/book.yaml#units), needed so the
// journal validator can resolve per-unit scale for commodity-tagged
// lines. Server callers read it from book_config_projection.units;
// pass book.Units{} when no unit context exists.
//
// region is the book's region (config/book.yaml#region). A journal's
// past/future-date warnings compare its date with today in the region's
// time zone (book.TodayAt): at 08:00 in Tokyo it is still yesterday in
// UTC, and an entry dated today would read as forward-dated. Pass "" when
// no region context exists; today is then the UTC date.
//
// Returns a non-nil *ParsedPayload on success. On failure, always returns
// *Error so handler code can assert the type.
func ValidatePathWithUnits(path string, body []byte, contentType string, scale int, units book.Units, region string) (*ParsedPayload, error) {
	if err := checkPathShape(path); err != nil {
		return nil, err
	}

	switch {
	case path == book.FileAgents:
		payload, err := validateNote(path, body)
		if err != nil {
			return nil, err
		}
		payload.Kind = KindOpaque // Book policy is a file, not a Notes-list entry.
		return payload, nil

	case path == book.FileBook:
		return validateBookConfig(path, body)

	case path == book.FileChart:
		return validateChart(path, body)

	case path == book.FileRules:
		return validateRules(path, body)
	case path == book.FileBalanceAssertions:
		if _, err := book.ParseBalanceAssertionsBytes(body); err != nil {
			return nil, &Error{Path: path, Issues: []Issue{{Field: "assertions", Code: "BALANCE_ASSERTION_INVALID", Message: err.Error()}}}
		}
		return &ParsedPayload{Kind: KindOpaque, Path: path, Size: len(body), ContentType: contentType}, nil
	case path == book.FilePriorYear:
		if _, err := book.ParsePriorYearBytes(body, scale); err != nil {
			return nil, &Error{Path: path, Issues: []Issue{{Field: "prior_year", Code: "PRIOR_YEAR_INVALID", Message: err.Error()}}}
		}
		return &ParsedPayload{Kind: KindOpaque, Path: path, Size: len(body), ContentType: contentType}, nil
	case strings.HasPrefix(path, book.DirOverlayPackages+"/"):
		if len(body) > book.MaxPackageStoreFileBytes {
			return nil, &Error{Path: path, Issues: []Issue{{Field: "body", Code: "OVERLAY_SNAPSHOT_LIMIT", Message: "snapshot file exceeds 4 MiB"}}}
		}
		return &ParsedPayload{Kind: KindOpaque, Path: path, Size: len(body), ContentType: contentType}, nil

	case strings.HasPrefix(path, book.DirOverlays+"/"):
		return validateOverlayFile(path, body, contentType)

	case strings.HasPrefix(path, book.DirFilings+"/"):
		return validateFiling(path, body)

	case strings.HasPrefix(path, book.DirConfig+"/"):
		// Unknown config/*.yaml — accept as opaque bytes (the user may be
		// using config/ for their own automation). Emit a soft warning
		// only when the path looks like a typo of one of the canonical
		// names so silent typos don't slip through. See
		// architecture/2026-05-06-conventions-over-validators.md.
		pp := &ParsedPayload{Kind: KindOpaque, Path: path, Size: len(body), ContentType: contentType}
		if canonical, ok := nearTypoCanonicalConfig(path); ok {
			pp.Warnings = append(pp.Warnings, MsgWarning(
				"path", "UNKNOWN_CONFIG_TYPO", book.MsgUnknownConfigTypo,
				map[string]any{"canonical": canonical},
			))
		}
		return pp, nil

	case strings.HasPrefix(path, book.DirJournals+"/"):
		return validateJournal(path, body, scale, units, region)

	case strings.HasPrefix(path, book.DirAssets+"/"):
		return validateAsset(path, body, scale)

	case strings.HasPrefix(path, book.DirNotes+"/"):
		return validateNote(path, body)

	case strings.HasPrefix(path, book.DirRaw+"/"):
		return validateRaw(path, body, contentType)

	case strings.HasPrefix(path, book.DirCompiled+"/"):
		// AI-derived reports. Schemaless; bytes pass through.
		return &ParsedPayload{Kind: KindOpaque, Path: path, Size: len(body), ContentType: contentType}, nil

	case strings.HasPrefix(path, book.DirSeals+"/"):
		// Seals are server-managed in DSQL + manifest S3; legacy local
		// seals/*.json files are tolerated but not projected.
		return &ParsedPayload{Kind: KindOpaque, Path: path, Size: len(body), ContentType: contentType}, nil

	case strings.HasPrefix(path, "witnesses/"):
		// Phase-0 witness chain was retired (commit 1c90679). Legacy
		// witnesses/*.json files in pre-pivot clones are tolerated as
		// opaque bytes — accepting them lets such books sync without
		// rejection. No projection. See
		// architecture/2026-05-06-conventions-over-validators.md.
		return &ParsedPayload{Kind: KindOpaque, Path: path, Size: len(body), ContentType: contentType}, nil

	case !strings.Contains(path, "/"):
		// Top-level book file (README.md, etc.). No schema.
		return &ParsedPayload{Kind: KindOpaque, Path: path, Size: len(body), ContentType: contentType}, nil

	default:
		return nil, &Error{
			Path:   path,
			Issues: []Issue{MsgError("path", "", book.MsgPathUnknownPrefix, nil)},
		}
	}
}

// configTypos maps common typos of canonical config filenames
// back to their canonical form. Hardcoded by design — Levenshtein-style
// fuzzy matching would mislabel intentional `config/integration.yaml` as
// a typo of `chart-of-accounts.yaml`. Add entries here as users hit them.
var configTypos = map[string]string{
	"config/book.yml":                book.FileBook,
	"config/books.yaml":              book.FileBook,
	"config/chart_of_accounts.yaml":  book.FileChart,
	"config/chart-of-accounts.yml":   book.FileChart,
	"config/chart_of_accounts.yml":   book.FileChart,
	"config/coa.yaml":                book.FileChart,
	"config/coa.yml":                 book.FileChart,
	"config/chart.yaml":              book.FileChart,
	"config/rules.yml":               book.FileRules,
	"config/balance-assertions.yml":  book.FileBalanceAssertions,
	"config/balance_assertions.yaml": book.FileBalanceAssertions,
}

// nearTypoCanonicalConfig reports whether the path matches a known typo
// of a canonical config filename, returning the canonical form. Used to
// surface UNKNOWN_CONFIG_TYPO warnings.
func nearTypoCanonicalConfig(path string) (string, bool) {
	canonical, ok := configTypos[path]
	return canonical, ok
}

// checkPathShape rejects obviously invalid paths before any dispatch:
// empties, absolute paths, traversal attempts, Windows separators and
// names that are not portable across operating systems.
func checkPathShape(path string) error {
	if path == "" {
		return &Error{Issues: []Issue{MsgError("path", "", book.MsgFieldRequired, nil)}}
	}
	if !utf8.ValidString(path) {
		return &Error{Path: path, Issues: []Issue{MsgError("path", "", book.MsgPathNotUTF8, nil)}}
	}
	if strings.ContainsRune(path, '\\') {
		return &Error{Path: path, Issues: []Issue{MsgError("path", "", book.MsgPathBackslash, nil)}}
	}
	if strings.HasPrefix(path, "/") {
		return &Error{Path: path, Issues: []Issue{MsgError("path", "", book.MsgPathAbsolute, nil)}}
	}
	if path == "." || path == ".." ||
		strings.HasPrefix(path, "./") || strings.HasPrefix(path, "../") ||
		strings.HasSuffix(path, "/.") || strings.HasSuffix(path, "/..") ||
		strings.Contains(path, "/./") || strings.Contains(path, "/../") {
		return &Error{Path: path, Issues: []Issue{MsgError("path", "", book.MsgPathTraversal, nil)}}
	}
	// One spelling per file: "config//overlays/x.yaml" would otherwise
	// pass prefix-based checks and then land on config/overlays/x.yaml
	// once a client cleans it into a local path.
	if strings.Contains(path, "//") || strings.HasSuffix(path, "/") {
		return &Error{Path: path, Issues: []Issue{MsgError("path", "", book.MsgPathNotCanonical, nil)}}
	}
	// Every member lands what one member writes, so a name Windows cannot
	// create or rewrites on create (NUL, a:b.pdf, CLAUDE.md.) would stall
	// or bypass sync on another machine; control characters would reach
	// terminals that print the path.
	for _, seg := range strings.Split(path, "/") {
		if !book.IsPortableSegment(seg) {
			return &Error{Path: path, Issues: []Issue{MsgError("path", "", book.MsgPathNotPortable, nil)}}
		}
	}
	return nil
}
