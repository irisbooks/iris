package accounting

import (
	"strings"

	"github.com/irisbooks/iris/book"
)

// knownPrefixes maps a colon-terminated path prefix to the AccountType
// that any account starting with that prefix should classify as. Both
// English and Japanese starter-chart top levels are covered so a book
// in either language can rely on the convention without declaring every
// leaf in chart-of-accounts.yaml.
//
// Keys are stored lowercased; lookups lowercase the candidate too, so
// matching is case-insensitive (`資産:` and `資産:` agree, `Assets:` and
// `assets:` agree). Japanese characters have no case so ToLower is a
// no-op for them.
var knownPrefixes = map[string]book.AccountType{
	"income:":      book.AccountIncome,
	"収益:":          book.AccountIncome,
	"expenses:":    book.AccountExpense,
	"費用:":          book.AccountExpense,
	"assets:":      book.AccountAsset,
	"資産:":          book.AccountAsset,
	"liabilities:": book.AccountLiability,
	"負債:":          book.AccountLiability,
	"equity:":      book.AccountEquity,
	"純資産:":         book.AccountEquity,
	"資本:":          book.AccountEquity,
}

// KnownPrefixes returns a copy of the convention prefix → type table,
// keyed by the canonical (lowercased) prefix form. Callers that need to
// surface accepted prefixes in error messages should use this rather
// than hardcoding the list.
func KnownPrefixes() map[string]book.AccountType {
	out := make(map[string]book.AccountType, len(knownPrefixes))
	for k, v := range knownPrefixes {
		out[k] = v
	}
	return out
}

// ClassifyByPrefix returns the AccountType implied by the leading path
// segment alone, ignoring any chart. Returns "" if no recognized prefix
// matches. Case-insensitive on the Latin side; Japanese characters pass
// through unchanged.
//
// Used both by the report classifier (to type orphan accounts) and by
// the lenient-mode validator (to reject accounts that follow no
// recognizable convention).
func ClassifyByPrefix(account string) book.AccountType {
	lc := strings.ToLower(account)
	for prefix, t := range knownPrefixes {
		if strings.HasPrefix(lc, prefix) {
			return t
		}
	}
	return ""
}

// Classify determines an account's type using, in order:
//
//  1. an exact entry in `chart` (the chart-of-accounts type declaration);
//  2. the longest chart entry that is a parent path of `account`
//     (`資産:銀行:SBI` inherits from `資産:銀行` if declared);
//  3. the path-prefix heuristic in ClassifyByPrefix.
//
// Returns "" when none of the above resolves — typically a one-segment
// path like `Misc`, which the caller can drop from typed reports.
//
// `chart` may be nil; only step 3 then applies.
func Classify(account string, chart map[string]book.AccountType) book.AccountType {
	if t, ok := chart[account]; ok {
		return t
	}
	var bestKey string
	var bestType book.AccountType
	for path, t := range chart {
		if !strings.HasPrefix(account, path+":") {
			continue
		}
		if len(path) > len(bestKey) {
			bestKey = path
			bestType = t
		}
	}
	if bestKey != "" {
		return bestType
	}
	return ClassifyByPrefix(account)
}
