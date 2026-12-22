package accounting

import (
	"fmt"
	"sort"
	"strings"

	"github.com/irisbooks/iris/book"
)

// ValidateJournal checks what an entry must satisfy to count in the books:
// the rules every journal passes (book.JournalIssues: a date, a valid status,
// one non-negative amount on each line, an account), and on top of them
//
//   - schema_version is one this iris reads
//   - at least 2 lines
//   - sum(debits) == sum(credits) (double-entry balance)
//   - account paths are well-formed, and in the chart (if chart is non-nil)
//
// Returns all errors found (not short-circuit) so the caller can surface
// everything at once.
func ValidateJournal(j book.Journal, chart *Chart) []book.Issue {
	var errs []book.Issue
	push := func(field string, code book.MsgCode, args map[string]any) {
		errs = append(errs, book.FieldIssue(field, code, args))
	}

	if j.SchemaVersion == 0 {
		push("schema_version", book.MsgSchemaVersionMissing, nil)
	} else if j.SchemaVersion > book.SchemaVersion {
		push("schema_version", book.MsgSchemaVersionFuture, map[string]any{"got": j.SchemaVersion, "max": book.SchemaVersion})
	}
	errs = append(errs, book.JournalIssues(j)...)
	if len(j.Lines) == 1 {
		push("lines", book.MsgLinesTooFew, map[string]any{"got": len(j.Lines)})
	}

	var sumDebits, sumCredits int64
	for i, line := range j.Lines {
		sumDebits += line.Debit
		sumCredits += line.Credit
		if line.Account == "" {
			continue
		}
		field := fmt.Sprintf("lines[%d].account", i)
		if err := ValidatePath(line.Account); err != nil {
			push(field, book.MsgAccountBadPath, map[string]any{"err": err.Error()})
		}
		if chart != nil && chart.Lookup(line.Account) == nil {
			push(field, book.MsgAccountNotInChart, map[string]any{"path": fmt.Sprintf("%q", line.Account)})
		}
	}
	if sumDebits != sumCredits {
		push("lines", book.MsgLineImbalance, map[string]any{
			"debits":  sumDebits,
			"credits": sumCredits,
			"diff":    sumDebits - sumCredits,
		})
	}

	for i := range errs {
		errs[i].FilePath = j.FilePath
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
func UnlistedAccounts(j book.Journal, chart *Chart) (warnings, refusals []book.Issue) {
	seen := map[string]bool{}
	for i, line := range j.Lines {
		if line.Account == "" || seen[line.Account] || chart != nil && chart.Lookup(line.Account) != nil {
			continue
		}
		seen[line.Account] = true
		code, args, refused := UnlistedAccount(line.Account)
		e := book.FieldIssue(fmt.Sprintf("lines[%d].account", i), code, args)
		e.FilePath = j.FilePath
		if refused {
			refusals = append(refusals, e)
		} else {
			e.Severity = book.SeverityWarning
			warnings = append(warnings, e)
		}
	}
	return warnings, refusals
}

// ClosedAccountLines returns one problem per line of j on an account the
// chart closed (book.Account.Closed) before j's date. They are warnings: entries up to the close date are history, and a late line
// (a closing interest payment) may be right.
func ClosedAccountLines(j book.Journal, chart *Chart) []book.Issue {
	if chart == nil || j.Date.IsZero() {
		return nil
	}
	var out []book.Issue
	for i, line := range j.Lines {
		a := chart.Lookup(line.Account)
		if a == nil || a.Closed.IsZero() || !j.Date.After(a.Closed.Time) {
			continue
		}
		args := map[string]any{"account": line.Account, "closed": a.Closed.Format("2006-01-02"), "date": j.Date.Format("2006-01-02")}
		e := book.FieldIssue(fmt.Sprintf("lines[%d].account", i), book.MsgAccountClosed, args)
		e.Severity, e.FilePath = book.SeverityWarning, j.FilePath
		out = append(out, e)
	}
	return out
}

// ValidateChart checks a chart of accounts for internal consistency: the
// rules every chart passes (book.ChartIssues), a schema_version, and
// well-formed account paths.
func ValidateChart(c book.ChartOfAccounts) []book.Issue {
	var errs []book.Issue
	if c.SchemaVersion == 0 {
		errs = append(errs, book.FieldIssue("schema_version", book.MsgSchemaVersionMissing, nil))
	}
	errs = append(errs, book.ChartIssues(c)...)
	for i, a := range c.Accounts {
		if strings.TrimSpace(a.Path) == "" {
			continue
		}
		if err := ValidatePath(a.Path); err != nil {
			errs = append(errs, book.FieldIssue(fmt.Sprintf("accounts[%d].path", i), book.MsgAccountBadPath, map[string]any{"err": err.Error()}))
		}
	}
	for i := range errs {
		errs[i].FilePath = book.FileChart
	}
	return errs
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
