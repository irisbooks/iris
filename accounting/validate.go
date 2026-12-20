package accounting

import (
	"fmt"
	"sort"
	"strings"

	"github.com/irisbooks/iris/book"
)

// ValidationError is a single problem found during journal validation.
//
// Code + Args describe the error in a locale-independent way. Message is
// the rendered English — kept for Error()/existing loggers. Callers that
// need a non-English rendering use book.FormatMessage directly or route
// through ToIssue(severity).
type ValidationError struct {
	FilePath string         // journal file path (may be empty for in-memory journals)
	Field    string         // "lines", "lines[0].account", "date", etc.
	Code     book.MsgCode   // localization code
	Args     map[string]any // substitution values
	Message  string         // rendered English (for Error() back-compat)
}

func (e ValidationError) Error() string {
	if e.FilePath != "" {
		return fmt.Sprintf("%s: %s: %s", e.FilePath, e.Field, e.Message)
	}
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

// Localize renders the error in the given language. Falls back to Message
// when no Code is present.
func (e ValidationError) Localize(lang string) string {
	if e.Code == "" {
		return e.Message
	}
	return book.FormatMessage(e.Code, e.Args, lang)
}

// ToIssue promotes this ValidationError to a book.Issue with the given
// severity and file path. The Issue's Message prefix includes the field
// so callers can render `field: message` without extra glue; Localize on
// the resulting Issue also includes the field prefix for consistency.
func (e ValidationError) ToIssue(severity, filePath string) book.Issue {
	// Field is not itself localized (it's a machine-readable selector like
	// "lines[0].account"). Prepend it to both the rendered message and
	// into the Args so Localize renders the same "field: msg" shape.
	return book.Issue{
		Severity: severity,
		FilePath: filePath,
		Code:     e.Code,
		Args:     mergeArgs(e.Args, map[string]any{"field": e.Field}),
		Message:  fmt.Sprintf("%s: %s", e.Field, e.Message),
	}
}

// AtScale writes the error's minor-unit amounts as decimals at the book's
// scale, as journal files write them. ValidateJournal runs without a scale.
func (e ValidationError) AtScale(scale int) ValidationError {
	e.Args = book.MessageAmountArgs(e.Code, e.Args, scale)
	if e.Code != "" {
		e.Message = book.FormatMessage(e.Code, e.Args, "en")
	}
	return e
}

func mergeArgs(a, b map[string]any) map[string]any {
	out := make(map[string]any, len(a)+len(b))
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

// ValidateJournal checks a journal entry against accounting rules:
//
//   - schema_version is recognized
//   - status is a valid enum value
//   - at least 2 lines
//   - each line has exactly one of debit/credit, both non-negative
//   - sum(debits) == sum(credits) (double-entry balance)
//   - every account path exists in the chart (if chart is non-nil)
//   - date is set
//
// Returns all errors found (not short-circuit) so the caller can surface
// everything at once.
func ValidateJournal(j book.Journal, chart *Chart) []ValidationError {
	var errs []ValidationError

	push := func(field string, code book.MsgCode, args map[string]any) {
		errs = append(errs, ValidationError{
			FilePath: j.FilePath,
			Field:    field,
			Code:     code,
			Args:     args,
			Message:  book.FormatMessage(code, args, "en"),
		})
	}

	if j.SchemaVersion == 0 {
		push("schema_version", book.MsgSchemaVersionMissing, nil)
	} else if j.SchemaVersion > book.SchemaVersion {
		push("schema_version", book.MsgSchemaVersionFuture, map[string]any{"got": j.SchemaVersion, "max": book.SchemaVersion})
	}

	if j.Date.IsZero() {
		push("date", book.MsgDateMissing, nil)
	}

	if !isValidStatus(j.Status) {
		push("status", book.MsgStatusInvalid, map[string]any{"got": fmt.Sprintf("%q", j.Status)})
	}

	if len(j.Lines) < 2 {
		push("lines", book.MsgLinesTooFew, map[string]any{"got": len(j.Lines)})
	}

	var sumDebits, sumCredits int64
	for i, line := range j.Lines {
		field := fmt.Sprintf("lines[%d]", i)

		// Exactly one of debit/credit must be non-zero.
		d := line.Debit != 0
		c := line.Credit != 0
		switch {
		case d && c:
			push(field, book.MsgLineBothSides, nil)
		case !d && !c:
			push(field, book.MsgLineNoSide, nil)
		}
		if line.Debit < 0 {
			push(field+".debit", book.MsgLineNegative, nil)
		}
		if line.Credit < 0 {
			push(field+".credit", book.MsgLineNegative, nil)
		}

		sumDebits += line.Debit
		sumCredits += line.Credit

		// Account path well-formed.
		if line.Account == "" {
			push(field+".account", book.MsgAccountMissing, nil)
		} else if err := ValidatePath(line.Account); err != nil {
			push(field+".account", book.MsgAccountBadPath, map[string]any{"err": err.Error()})
		}

		// Account exists in chart.
		if chart != nil && line.Account != "" {
			if chart.Lookup(line.Account) == nil {
				push(field+".account", book.MsgAccountNotInChart, map[string]any{"path": fmt.Sprintf("%q", line.Account)})
			}
		}
	}

	if sumDebits != sumCredits {
		push("lines", book.MsgLineImbalance, map[string]any{
			"debits":  sumDebits,
			"credits": sumCredits,
			"diff":    sumDebits - sumCredits,
		})
	}

	return errs
}

// UnlistedAccount judges a line account the chart doesn't list, in a book
// with strict_accounts: false. One under a recognized top-level prefix
// (ClassifyByPrefix) is accepted with a warning: reports type it by that
// prefix. One without is refused: neither the chart nor the convention says
// what kind of account it is. iris and the cloud judge by this one rule.
func UnlistedAccount(account string) (code book.MsgCode, args map[string]any, refused bool) {
	quoted := fmt.Sprintf("%q", account)
	if ClassifyByPrefix(account) != "" {
		return book.MsgUnknownAccountLenient, map[string]any{"account": quoted}, false
	}
	return book.MsgUnknownAccountNoPrefix, map[string]any{"account": quoted, "prefixes": AcceptedPrefixes()}, true
}

// AcceptedPrefixes lists the recognized top-level prefixes, sorted and
// comma-separated, for messages.
func AcceptedPrefixes() string {
	out := make([]string, 0, len(knownPrefixes))
	for p := range knownPrefixes {
		out = append(out, p)
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

// UnlistedAccounts applies UnlistedAccount to each account j's lines use
// that chart doesn't list, once per account at its first line. A nil chart
// lists nothing. Callers use it in place of ValidateJournal's chart check
// when the book's strict_accounts is false.
func UnlistedAccounts(j book.Journal, chart *Chart) (warnings, refusals []ValidationError) {
	seen := map[string]bool{}
	for i, line := range j.Lines {
		if line.Account == "" || seen[line.Account] || chart != nil && chart.Lookup(line.Account) != nil {
			continue
		}
		seen[line.Account] = true
		code, args, refused := UnlistedAccount(line.Account)
		e := ValidationError{
			FilePath: j.FilePath,
			Field:    fmt.Sprintf("lines[%d].account", i),
			Code:     code,
			Args:     args,
			Message:  book.FormatMessage(code, args, "en"),
		}
		if refused {
			refusals = append(refusals, e)
		} else {
			warnings = append(warnings, e)
		}
	}
	return warnings, refusals
}

// ClosedAccountLines returns one problem per line of j on an account the
// chart closed (book.Account.Closed) before j's date. Callers report them
// as warnings: entries up to the close date are history, and a late line
// (a closing interest payment) may be right.
func ClosedAccountLines(j book.Journal, chart *Chart) []ValidationError {
	if chart == nil || j.Date.IsZero() {
		return nil
	}
	var out []ValidationError
	for i, line := range j.Lines {
		a := chart.Lookup(line.Account)
		if a == nil || a.Closed.IsZero() || !j.Date.After(a.Closed.Time) {
			continue
		}
		args := map[string]any{"account": line.Account, "closed": a.Closed.Format("2006-01-02"), "date": j.Date.Format("2006-01-02")}
		out = append(out, ValidationError{
			FilePath: j.FilePath,
			Field:    fmt.Sprintf("lines[%d].account", i),
			Code:     book.MsgAccountClosed,
			Args:     args,
			Message:  book.FormatMessage(book.MsgAccountClosed, args, "en"),
		})
	}
	return out
}

// ValidateChart checks a chart of accounts for internal consistency.
func ValidateChart(c book.ChartOfAccounts) []ValidationError {
	var errs []ValidationError
	push := func(field string, code book.MsgCode, args map[string]any) {
		errs = append(errs, ValidationError{
			Field:   field,
			Code:    code,
			Args:    args,
			Message: book.FormatMessage(code, args, "en"),
		})
	}

	if c.SchemaVersion == 0 {
		push("schema_version", book.MsgSchemaVersionMissing, nil)
	}

	seenPaths := make(map[string]bool)
	seenCodes := make(map[string]bool)

	for i, a := range c.Accounts {
		field := fmt.Sprintf("accounts[%d]", i)

		if a.Path == "" {
			push(field+".path", book.MsgAccountMissing, nil)
		} else {
			if err := ValidatePath(a.Path); err != nil {
				push(field+".path", book.MsgAccountBadPath, map[string]any{"err": err.Error()})
			}
			if seenPaths[a.Path] {
				push(field+".path", book.MsgChartDuplicatePath, map[string]any{"path": fmt.Sprintf("%q", a.Path)})
			}
			seenPaths[a.Path] = true
		}

		if a.Code != "" {
			if seenCodes[a.Code] {
				push(field+".code", book.MsgChartDuplicateCode, map[string]any{"code": fmt.Sprintf("%q", a.Code)})
			}
			seenCodes[a.Code] = true
		}

		if !isValidAccountType(a.Type) {
			push(field+".type", book.MsgChartInvalidType, map[string]any{"got": fmt.Sprintf("%q", a.Type)})
		}
	}

	return errs
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func isValidStatus(s book.JournalStatus) bool {
	switch s {
	case book.StatusDraft, book.StatusPosted:
		return true
	}
	return false
}

func isValidAccountType(t book.AccountType) bool {
	switch t {
	case book.AccountAsset, book.AccountLiability, book.AccountEquity, book.AccountIncome, book.AccountExpense:
		return true
	}
	return false
}

// NormalSide returns the conventional side for an account type:
//
//	asset, expense            → debit
//	liability, equity, income → credit
//
// Derived, not declared — see Account doc.
func NormalSide(t book.AccountType) book.Side {
	switch t {
	case book.AccountAsset, book.AccountExpense:
		return book.SideDebit
	case book.AccountLiability, book.AccountEquity, book.AccountIncome:
		return book.SideCredit
	}
	return ""
}
