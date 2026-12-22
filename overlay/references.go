package overlay

import (
	"fmt"
	"slices"
	"strings"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

// Reference fields name things the book already defines. A field of type
// account holds one path from the chart of accounts and accounts a list of
// them (a book with strict_accounts: false may also name an unlisted account
// with a recognized prefix, as its lines may); unit holds one unit symbol and units a list. A unit is one the book
// can use on a line: declared under units:, or a currency iris knows the
// precision of, which a book uses without declaring. Declaring
// a setting this way lets a form offer the chart instead of a text box, and
// catches a typo when the book is checked rather than when a completion first
// proposes an unknown account. account_types narrows an account field to the
// chart types it accepts. Values stay plain strings, so CEL reads them as
// before.

// referenceBindings is the first bindings version with reference field types.
// A book's own layer may use them under any version: only the binary at hand
// evaluates it.
const referenceBindings = 7

// maxReferences bounds a list of references, like the packages' own limits.
const maxReferences = 256

var referenceCELTypes = map[string]string{"account": "string", "accounts": "list", "unit": "string", "units": "list"}

// ReferenceType reports whether a field type names accounts or units.
func ReferenceType(t string) bool {
	_, ok := referenceCELTypes[t]
	return ok
}

// fieldCELType is the CEL type a field's value has.
func fieldCELType(t string) string {
	if c, ok := referenceCELTypes[t]; ok {
		return c
	}
	return t
}

var accountTypes = []string{string(book.AccountAsset), string(book.AccountLiability), string(book.AccountEquity), string(book.AccountIncome), string(book.AccountExpense)}

func checkReferenceDeclaration(f Field, o *Overlay, bookLayer bool) error {
	if !ReferenceType(f.Type) {
		if len(f.AccountTypes) > 0 {
			return fmt.Errorf("field %s: account_types applies only to account and accounts fields", f.Path)
		}
		return nil
	}
	if !bookLayer && o.RequiresBindings < referenceBindings {
		return fmt.Errorf("field %s: type %s needs requires_bindings: %d", f.Path, f.Type, referenceBindings)
	}
	if len(f.Enum) > 0 {
		return fmt.Errorf("field %s: a %s field takes its choices from the book, not enum", f.Path, f.Type)
	}
	if len(f.AccountTypes) > 0 && f.Type != "account" && f.Type != "accounts" {
		return fmt.Errorf("field %s: account_types applies only to account and accounts fields", f.Path)
	}
	for _, t := range f.AccountTypes {
		if !slices.Contains(accountTypes, t) {
			return fmt.Errorf("field %s: unknown account type %q (%s)", f.Path, t, strings.Join(accountTypes, " | "))
		}
	}
	return nil
}

// referenceShape checks a reference value's form: a non-empty string, or a
// bounded list of distinct non-empty strings.
func referenceShape(typ string, v any) (any, error) {
	if fieldCELType(typ) == "string" {
		s, ok := v.(string)
		if !ok || strings.TrimSpace(s) == "" {
			return nil, fmt.Errorf("expected %s, a non-empty string", typ)
		}
		return s, nil
	}
	list, ok := v.([]any)
	if !ok || len(list) > maxReferences {
		return nil, fmt.Errorf("expected %s, a list of at most %d strings", typ, maxReferences)
	}
	seen := map[string]bool{}
	for _, item := range list {
		s, ok := item.(string)
		if !ok || strings.TrimSpace(s) == "" {
			return nil, fmt.Errorf("expected %s, a list of non-empty strings", typ)
		}
		if seen[s] {
			return nil, fmt.Errorf("%s is listed twice", s)
		}
		seen[s] = true
	}
	return list, nil
}

func referenceValues(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// withArticle is how an English sentence names one account of a type.
var withArticle = map[string]string{"asset": "an asset", "liability": "a liability", "equity": "an equity", "income": "an income", "expense": "an expense"}

var accountTypeNames = map[string]map[string]string{
	"en": {"asset": "asset", "liability": "liability", "equity": "equity", "income": "income", "expense": "expense"},
	"ja": {"asset": "資産", "liability": "負債", "equity": "純資産", "income": "収益", "expense": "費用"},
}

func typeNames(language string, types []string) string {
	names := make([]string, 0, len(types))
	for _, t := range types {
		names = append(names, accountTypeNames[language][t])
	}
	if language == "ja" {
		return strings.Join(names, "・")
	}
	return strings.Join(names, " or ")
}

// referenceProblem says, by language, why a reference value doesn't name
// something the book defines. chart may be nil when the book's chart can't be
// read; accounts are then left to the book's own checks. With
// strict_accounts: false an account the chart doesn't list is accepted, as on
// a journal line, if it starts with a recognized prefix, and its type is the
// one the statements give it (accounting.Classify).
func (f Field) referenceProblem(value any, cfg book.Config, chart *book.ChartOfAccounts) map[string]string {
	switch f.Type {
	case "unit", "units":
		for _, symbol := range referenceValues(value) {
			if _, ok := cfg.UnitTable().Lookup(symbol); !ok {
				return map[string]string{
					"en": fmt.Sprintf("%s isn't declared under units: in config/book.yaml.", symbol),
					"ja": fmt.Sprintf("%s は config/book.yaml の units: に定義されていません。", symbol),
				}
			}
		}
	case "account", "accounts":
		if chart == nil {
			return nil
		}
		types := accounting.ChartTypes(chart.Accounts)
		for _, path := range referenceValues(value) {
			listed, ok := types[path]
			t := string(listed)
			if !ok {
				switch {
				case cfg.StrictAccountsEnabled():
					return map[string]string{
						"en": fmt.Sprintf("%s isn't in the chart of accounts.", path),
						"ja": fmt.Sprintf("%s は勘定科目表にありません。", path),
					}
				case accounting.ClassifyByPrefix(path) == "":
					return map[string]string{
						"en": fmt.Sprintf("%s isn't in the chart of accounts and doesn't start with a recognized prefix (%s).", path, accounting.AcceptedPrefixes()),
						"ja": fmt.Sprintf("%s は勘定科目表になく、認識されるプレフィックス(%s)でも始まっていません。", path, accounting.AcceptedPrefixes()),
					}
				}
				t = string(accounting.Classify(path, types))
			}
			if len(f.AccountTypes) > 0 && !slices.Contains(f.AccountTypes, t) {
				return map[string]string{
					"en": fmt.Sprintf("%s is %s account; this setting takes %s accounts.", path, withArticle[t], typeNames("en", f.AccountTypes)),
					"ja": fmt.Sprintf("%s は%sの勘定科目です。この設定には%sの勘定科目を指定してください。", path, accountTypeNames["ja"][t], typeNames("ja", f.AccountTypes)),
				}
			}
		}
	}
	return nil
}

// Accounts lists the account paths an account or accounts setting names;
// nothing for another type or an absent value.
func (s BookSetting) Accounts() []string {
	if !s.Set || (s.Type != "account" && s.Type != "accounts") {
		return nil
	}
	return referenceValues(s.Value)
}

func referenceIssue(f Field, texts map[string]string) *book.Issue {
	issue := book.NewIssue("error", book.FileBook, bookmsg.OverlayFieldInvalid, map[string]any{"field": f.Path, "err": texts["en"], "overlay": f.Owner})
	issue.Texts = texts
	return &issue
}

// ValidateReferences checks the book-level reference fields the selected
// overlays declare against the book's chart of accounts and units, as
// ValidateSettings checks their shape. It returns the first failure.
func (o *Overlay) ValidateReferences(cfg book.Config, chart *book.ChartOfAccounts) error {
	for _, s := range o.BookSettings(cfg, chart) {
		if s.Problem != nil && ReferenceType(s.Type) {
			if len(s.Problem.Texts) > 0 {
				return &ReferenceError{Field: s.Path, Texts: s.Problem.Texts}
			}
			return fmt.Errorf("%s", s.Problem.Message)
		}
	}
	return nil
}

// ReferenceError is a setting that names an account or unit the book lacks.
// Texts says why in each language, so a caller can answer in the book's.
type ReferenceError struct {
	Field string
	Texts map[string]string
}

func (e *ReferenceError) Error() string { return e.Field + ": " + e.Texts["en"] }
