package book

import (
	"maps"
	"strings"

	"github.com/irisbooks/iris/book/bookmsg"
)

// Severity says what a finding means for the file it is about.
type Severity = string

const (
	// SeverityError: the file is refused, and `iris validate` exits 1. An
	// Issue without a severity is an error too: the cloud's answers have
	// always left it out for one.
	SeverityError Severity = "error"
	// SeverityWarning: the file is accepted, and someone should look at it.
	SeverityWarning Severity = "warning"
	// SeverityHint: a suggestion.
	SeverityHint Severity = "hint"
)

// Issue is a single finding about a book: the one shape that the record rules
// (JournalIssues, ChartIssues), the write boundary (package validate), the
// posting rules (package accounting), the packages' rules (package overlay)
// and `iris validate` all speak.
//
// MsgCode and Args are the finding in no particular language; Message is the
// same rendered in English. Localize renders another language.
//
// The fields with a JSON name are the cloud's error contract. The others stay
// on this side of it.
type Issue struct {
	// Field selects what the finding is about within the file:
	// "lines[0].debit", "accounts[2].contra", "path". Empty when it is about
	// the file as a whole.
	Field    string   `json:"field"`
	Message  string   `json:"message"`
	Severity Severity `json:"severity,omitempty"`
	// Class is the kind of refusal, in capitals (EMPTY_RAW,
	// PATH_DATE_MISMATCH), that clients of the cloud act on without reading
	// the message. Empty for a plain rule on a file's content.
	Class string `json:"code,omitempty"`
	// Rule is the package rule behind an OVERLAY_RULE issue (e.g.
	// asset.shoutoku-cost-max), so a client can name the rule;
	// `iris status --packages` shows it.
	Rule string `json:"rule,omitempty"`

	// FilePath is the file, book-relative in a Report.
	FilePath string `json:"-"`
	// MsgCode is the message's key in the catalog, or a package rule's id.
	// It is the `code` of `iris validate --json`. Empty for text from outside
	// the catalog, such as a YAML error.
	MsgCode bookmsg.Code   `json:"-"`
	Args    map[string]any `json:"-"`
	// Texts is the message pre-rendered per language for issues whose
	// template lives outside the catalog: package rules carry their own
	// message.{en,ja}. Localize prefers it over MsgCode.
	Texts map[string]string `json:"-"`
	// References are task/field/example/guide selectors, never instructions.
	References []string `json:"-"`
	// Source is the package that raised the issue, by its ID, or "book" for
	// the book's own package layer. Empty for iris's own checks.
	Source string `json:"-"`
}

// NewIssue is an Issue about a file as a whole, with its Message rendered.
func NewIssue(severity Severity, filePath string, code bookmsg.Code, args map[string]any) Issue {
	issue := FieldIssue("", code, args)
	issue.Severity, issue.FilePath = severity, filePath
	return issue
}

// FieldIssue is an error about one field, with its Message rendered. The
// caller knows the file.
func FieldIssue(field string, code bookmsg.Code, args map[string]any) Issue {
	return Issue{Field: field, MsgCode: code, Args: args, Message: bookmsg.Format(code, args, "en")}
}

// Localize returns the message in the given language: the pre-rendered Texts
// when present (falling back to their EN), else the catalog template for
// MsgCode, else Message.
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
	return bookmsg.Format(i.MsgCode, i.Args, lang)
}

// IsError reports whether the issue refuses its file.
func (i Issue) IsError() bool { return i.Severity == "" || i.Severity == SeverityError }

// Error renders the issue as "file: field: message", so a calculation that
// can't go on with a record returns its first issue as the reason.
func (i Issue) Error() string {
	var parts []string
	for _, part := range []string{i.FilePath, i.Field, i.Message} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, ": ")
}

// In is the issue as a Report lists it: about the file at rel, with its
// severity written out.
func (i Issue) In(rel string) Issue {
	i.FilePath = rel
	if i.Severity == "" {
		i.Severity = SeverityError
	}
	return i
}

// AtScale writes the issue's minor-unit amounts as decimals at the book's
// scale, as journal files write them. The rules run without a scale.
func (i Issue) AtScale(scale int) Issue {
	if i.MsgCode == "" {
		return i
	}
	i.Args = MessageAmountArgs(i.MsgCode, maps.Clone(i.Args), scale)
	i.Message = bookmsg.Format(i.MsgCode, i.Args, "en")
	return i
}
