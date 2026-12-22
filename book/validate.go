package book

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Report summarizes a book-wide validation pass.
type Report struct {
	BookRoot       string
	BookOK         bool
	ChartOK        bool
	RulesOK        bool
	JournalCount   int
	AssetCount     int
	NoteCount      int
	FilingCount    int
	AssertionCount int
	AssertionsOK   bool
	Issues         []Issue
}

// Issue is a single validation finding.
//
// Code + Args carry the localizable form; Message is the rendered English
// so existing callers keep working without a locale. Use Localize(lang) to
// render in another language.
type Issue struct {
	Severity string // "error" | "warning" | "hint"
	FilePath string
	Code     MsgCode        // optional — empty for legacy call sites
	Args     map[string]any // optional — substitution values for Code's template
	Message  string         // rendered English (back-compat; always populated)
	// Texts is the message pre-rendered per language for issues whose
	// template lives outside the catalog — region-overlay rules carry
	// their own message.{en,ja}. Localize prefers it over Code.
	Texts map[string]string
	// References are task/field/example/guide selectors, never instructions.
	References []string
	// Source is the package that raised the issue, by its ID, or "book" for
	// the book's own package layer. Empty for iris's own checks.
	Source string
}

// Localize returns the message rendered in the given language: the
// pre-rendered Texts when present (falling back to their EN), else the
// catalog template for Code, else Message.
func (i Issue) Localize(lang string) string {
	if t := i.Texts[lang]; t != "" {
		return t
	}
	if t := i.Texts["en"]; t != "" {
		return t
	}
	if i.Code == "" {
		return i.Message
	}
	return FormatMessage(i.Code, i.Args, lang)
}

// Err returns true if the report contains any error-severity issues.
func (r Report) Err() bool {
	for _, i := range r.Issues {
		if i.Severity == "error" {
			return true
		}
	}
	return false
}

// ValidatorOption configures validation behavior.
type ValidatorOption func(*validator)

// WithJournalValidator installs a custom journal validation function. The
// function receives a parsed Journal plus its book-relative path (slash-
// separated, e.g. "journals/2026/02/abc.md"). The relative path is
// supplied because per-file invariants like PATH_DATE_MISMATCH and
// raw-attachment existence need it but it isn't in the Journal struct
// (Journal.FilePath is the absolute path set by ParseJournalFile).
// Returns Issues (localizable). If nil, only format-level checks happen
// (no double-entry / chart lookup).
func WithJournalValidator(fn func(j Journal, rel string) []Issue) ValidatorOption {
	return func(v *validator) { v.journalValidator = fn }
}

// WithAssetValidator installs a custom asset validation function — runs
// against each parsed Asset, returns Issues. Callers wire structural
// (validate.validateAsset) + region-overlay (iris/overlay) checks here;
// the book package itself stays free of region-aware code.
func WithAssetValidator(fn func(Asset) []Issue) ValidatorOption {
	return func(v *validator) { v.assetValidator = fn }
}

// WithBookAssetsValidator installs a cross-asset check that runs once
// after the assets/ walk completes, receiving every parsed asset.
// Used for region-specific caps (JP ¥3M/yr 少額減価償却 ceiling).
func WithBookAssetsValidator(fn func([]Asset) []Issue) ValidatorOption {
	return func(v *validator) { v.bookAssetsValidator = fn }
}

// WithFilingValidator installs a check for each parsed filing under
// filings/ — the region overlay's replay of the recipe that produced it.
func WithFilingValidator(fn func(f Filing, rel string) []Issue) ValidatorOption {
	return func(v *validator) { v.filingValidator = fn }
}

type validator struct {
	journalValidator    func(j Journal, rel string) []Issue
	assetValidator      func(Asset) []Issue
	bookAssetsValidator func([]Asset) []Issue
	filingValidator     func(f Filing, rel string) []Issue
}

// NewIssue constructs an Issue with both the structured Code form and a
// rendered English Message (for callers that haven't switched to
// Localize). Central helper keeps both fields in sync so every emit site
// carries a MsgCode.
func NewIssue(severity, filePath string, code MsgCode, args map[string]any) Issue {
	return Issue{
		Severity: severity,
		FilePath: filePath,
		Code:     code,
		Args:     args,
		Message:  FormatMessage(code, args, "en"),
	}
}

// bookRel is path relative to root, slash-separated on every system: an
// issue names its file the way the book's own references do. It is "" when
// path isn't under root.
func bookRel(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return ""
	}
	return filepath.ToSlash(rel)
}

// stripAbsPathPrefix removes "<absPath>: " from the front of err if
// present. ParseJournalBytes / ParseAssetFile etc. prepend the file's
// absolute path to their errors; when the surrounding report Issue
// already carries the (book-relative) path the absolute one is just
// noise that the reader has to parse past. Falls through unchanged if
// the prefix doesn't match — defensive against future wrappers that
// re-shape the error.
func stripAbsPathPrefix(err, absPath string) string {
	prefix := absPath + ": "
	if strings.HasPrefix(err, prefix) {
		return err[len(prefix):]
	}
	return err
}

// ValidateBook walks a book and reports all issues found.
//
// It parses book.yaml, chart-of-accounts.yaml, rules.yaml (if present), then
// every journal under journals/. File-level parse errors and format issues
// are always reported. Domain-level journal checks (double-entry, chart
// lookup) are delegated to the journal validator option.
func ValidateBook(root string, opts ...ValidatorOption) (Report, error) {
	v := &validator{}
	for _, opt := range opts {
		opt(v)
	}

	rep := Report{BookRoot: root}

	// config/book.yaml — also captures scale so the journal pass can
	// resolve decimal amounts against the right exponent.
	var cfg Config
	bookPath := filepath.Join(root, FileBook)
	if _, err := os.Stat(bookPath); err != nil {
		rep.Issues = append(rep.Issues, NewIssue("error", FileBook, MsgBookMissing, nil))
	} else if parsed, err := ParseConfigFile(bookPath); err != nil {
		rep.Issues = append(rep.Issues, NewIssue("error", FileBook, MsgBookParseError, map[string]any{"err": err.Error()}))
	} else {
		cfg = parsed
		rep.BookOK = true
		if cfg.FiscalYear == 0 {
			rep.Issues = append(rep.Issues, NewIssue("error", FileBook, MsgFiscalYearMissing, nil))
		}
	}
	// The book's year, for the out-of-year checks in the journal pass.
	var fyStart, fyEnd time.Time
	if cfg.FiscalYear != 0 {
		fyStart, fyEnd = FiscalYearRange(cfg.FiscalYear, cfg.FiscalStartMonth)
	}

	// config/chart-of-accounts.yaml
	chartPath := filepath.Join(root, FileChart)
	if _, err := os.Stat(chartPath); err != nil {
		rep.Issues = append(rep.Issues, NewIssue("error", FileChart, MsgChartMissing, nil))
	} else if _, err := ParseChartFile(chartPath); err != nil {
		rep.Issues = append(rep.Issues, NewIssue("error", FileChart, MsgChartParseError, map[string]any{"err": err.Error()}))
	} else {
		rep.ChartOK = true
	}

	// config/rules.yaml (optional)
	rulesPath := filepath.Join(root, FileRules)
	if _, err := os.Stat(rulesPath); err == nil {
		if _, err := ParseRulesFile(rulesPath); err != nil {
			rep.Issues = append(rep.Issues, NewIssue("warning", FileRules, MsgRulesParseError, map[string]any{"err": err.Error()}))
		} else {
			rep.RulesOK = true
		}
	}

	if assertions, err := ParseBalanceAssertionsFile(filepath.Join(root, FileBalanceAssertions)); err == nil {
		rep.AssertionsOK, rep.AssertionCount = true, len(assertions.Assertions)
	} else if !os.IsNotExist(err) {
		rep.Issues = append(rep.Issues, NewIssue("error", FileBalanceAssertions, MsgBalanceAssertionInvalid, map[string]any{"err": err.Error()}))
	}

	// Unit table comes from config/book.yaml#units (parsed above into
	// cfg). Absence is fine — books that don't use unit-tagged lines need
	// no entries. A book.yaml parse error already surfaced above; the
	// journal pass then runs with an empty table.
	units := cfg.UnitTable()

	// journals/
	journalsDir := filepath.Join(root, DirJournals)
	var flatJournals, nestedJournals int
	if _, err := os.Stat(journalsDir); err == nil {
		err := filepath.Walk(journalsDir, func(path string, info os.FileInfo, err error) error {
			if vanished(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if info.IsDir() {
				return nil
			}
			if !strings.HasSuffix(info.Name(), ".md") {
				return nil
			}
			j, err := ParseJournalFile(path, cfg.Scale, units)
			if vanished(err) {
				return nil
			}
			rep.JournalCount++
			rel := bookRel(root, path)
			relFromJournals, _ := filepath.Rel(journalsDir, path)
			if strings.ContainsRune(relFromJournals, os.PathSeparator) {
				nestedJournals++
			} else {
				flatJournals++
			}
			if err != nil {
				// FrontmatterError carries one Issue per shape mismatch
				// so the user sees each field problem separately — with
				// line number and a paste-ready example — instead of a
				// single squashed MsgJournalParseError row.
				var fe *FrontmatterError
				if errors.As(err, &fe) {
					for _, si := range fe.Issues {
						rep.Issues = append(rep.Issues, si.ToIssue(rel))
					}
					return nil
				}
				// Fallback for any other parse error (truly malformed
				// YAML, frontmatter split failure, etc.). ParseJournalBytes
				// wraps with the absolute path — strip it because the
				// Issue's FilePath already carries the book-relative path.
				rep.Issues = append(rep.Issues, NewIssue("error", rel, MsgJournalParseError, map[string]any{"err": stripAbsPathPrefix(err.Error(), path)}))
				return nil
			}
			// A book covers one fiscal year. An entry dated before it
			// belongs in an earlier book; one dated after it is the next
			// year's, which `iris yearend` moves to that book.
			if !fyStart.IsZero() && !j.Date.IsZero() {
				switch {
				case j.Date.Before(fyStart):
					rep.Issues = append(rep.Issues, NewIssue("warning", rel, MsgJournalBeforeBookYear, map[string]any{
						"date": j.Date.Format("2006-01-02"), "fy": cfg.FiscalYear,
					}))
				case !j.Date.Before(fyEnd):
					rep.Issues = append(rep.Issues, NewIssue("hint", rel, MsgJournalAfterBookYear, map[string]any{
						"date": j.Date.Format("2006-01-02"), "fy": cfg.FiscalYear, "next": FiscalYearForDate(j.Date.Time, cfg.FiscalStartMonth),
					}))
				}
			}
			if v.journalValidator != nil {
				// Pass the book-relative path (slash-separated) so
				// path-aware checks (PATH_DATE_MISMATCH, raw-attachment
				// existence) can use it.
				for _, issue := range v.journalValidator(j, rel) {
					// Journal validator returns fully-formed Issues so
					// locale is preserved end-to-end. Prefix the field (if
					// set) into the rendered Message/Code args for context.
					if issue.FilePath == "" {
						issue.FilePath = rel
					}
					rep.Issues = append(rep.Issues, issue)
				}
			}
			return nil
		})
		if err != nil {
			return rep, fmt.Errorf("walk journals: %w", err)
		}
	}
	if flatJournals > 0 && nestedJournals > 0 {
		rep.Issues = append(rep.Issues, NewIssue("hint", DirJournals, MsgJournalLayoutMixed, map[string]any{
			"flat":   flatJournals,
			"nested": nestedJournals,
		}))
	}

	// assets/ — parse each asset MD, emit a per-file PARSE_ERROR for
	// malformed frontmatter, and run the optional per-asset and
	// cross-asset validators. Structural rules (required fields,
	// method enum) live in validate.validateAsset; region-specific
	// rules (JP regime checks, ¥3M cap) live in the book's region
	// overlay (iris/overlay). Callers wire both via the validator
	// options.
	assetsDir := filepath.Join(root, DirAssets)
	var allAssets []Asset
	if _, err := os.Stat(assetsDir); err == nil {
		err := filepath.Walk(assetsDir, func(path string, info os.FileInfo, err error) error {
			if vanished(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if info.IsDir() {
				return nil
			}
			if !strings.HasSuffix(info.Name(), ".md") {
				return nil
			}
			a, err := ParseAssetFile(path, cfg.Scale)
			if vanished(err) {
				return nil
			}
			rep.AssetCount++
			rel := bookRel(root, path)
			if err != nil {
				rep.Issues = append(rep.Issues, NewIssue("error", rel, MsgAssetParseError,
					map[string]any{"err": stripAbsPathPrefix(err.Error(), path)}))
				return nil
			}
			if v.assetValidator != nil {
				for _, issue := range v.assetValidator(a) {
					// Validators attach the asset's parsed FilePath (as
					// walked, under root); report it book-relative like
					// every other issue.
					if issue.FilePath == "" {
						issue.FilePath = rel
					} else if r, relErr := filepath.Rel(root, issue.FilePath); relErr == nil {
						issue.FilePath = filepath.ToSlash(r)
					}
					rep.Issues = append(rep.Issues, issue)
				}
			}
			allAssets = append(allAssets, a)
			return nil
		})
		if err != nil {
			return rep, fmt.Errorf("walk assets: %w", err)
		}
		if v.bookAssetsValidator != nil && len(allAssets) > 0 {
			for _, issue := range v.bookAssetsValidator(allAssets) {
				if issue.FilePath != "" {
					rel, relErr := filepath.Rel(root, issue.FilePath)
					if relErr == nil {
						issue.FilePath = filepath.ToSlash(rel)
					}
				}
				rep.Issues = append(rep.Issues, issue)
			}
		}
	}

	// filings/ — recorded return artifacts: parse each, then let the
	// caller's validator replay the recipe that produced it.
	filingsDir := filepath.Join(root, DirFilings)
	if _, err := os.Stat(filingsDir); err == nil {
		_ = filepath.Walk(filingsDir, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || !strings.HasSuffix(info.Name(), ".md") {
				return nil
			}
			rep.FilingCount++
			rel := bookRel(root, path)
			f, perr := ParseFilingFile(path)
			if perr != nil {
				rep.Issues = append(rep.Issues, NewIssue("error", rel, MsgFilingParseError,
					map[string]any{"err": stripAbsPathPrefix(perr.Error(), path)}))
				return nil
			}
			if v.filingValidator != nil {
				for _, issue := range v.filingValidator(f, rel) {
					if issue.FilePath == "" {
						issue.FilePath = rel
					}
					rep.Issues = append(rep.Issues, issue)
				}
			}
			return nil
		})
	}

	// notes/ — just count .md files; no schema validation for now
	notesDir := filepath.Join(root, DirNotes)
	if _, err := os.Stat(notesDir); err == nil {
		_ = filepath.Walk(notesDir, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return nil
			}
			if strings.HasSuffix(info.Name(), ".md") {
				rep.NoteCount++
			}
			return nil
		})
	}

	return rep, nil
}

// vanished reports a file removed after the walk listed it, as happens while
// an AI reorganizes the book under `iris view`. What is gone is no longer part
// of the book, so the pass leaves it out rather than failing or calling it
// unreadable.
func vanished(err error) bool {
	return errors.Is(err, os.ErrNotExist)
}
