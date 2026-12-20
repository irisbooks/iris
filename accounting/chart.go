package accounting

import (
	"fmt"
	"strings"

	"github.com/irisbooks/iris/book"
)

// Chart wraps a ChartOfAccounts with lookup by path. A journal line, a
// package setting and an asset file name an account by its path and
// nothing else: a code is shown on reports, never resolved.
type Chart struct {
	Accounts []book.Account
	byPath   map[string]*book.Account
}

// NewChart indexes a ChartOfAccounts by path. Returns an error if two
// accounts share a path.
func NewChart(c book.ChartOfAccounts) (*Chart, error) {
	ch := &Chart{
		Accounts: c.Accounts,
		byPath:   make(map[string]*book.Account, len(c.Accounts)),
	}
	for i := range c.Accounts {
		a := &c.Accounts[i]
		if _, dup := ch.byPath[a.Path]; dup {
			return nil, fmt.Errorf("duplicate account path: %s", a.Path)
		}
		ch.byPath[a.Path] = a
	}
	return ch, nil
}

// Lookup returns the Account with the given path, or nil if not found.
func (c *Chart) Lookup(path string) *book.Account {
	return c.byPath[path]
}

// ValidatePath reports whether a path is well-formed. A valid path is
// colon-separated segments, each non-empty.
//
// The root segment is NOT validated against a language-specific enum —
// charts in Japanese use 資産/負債/資本/収益/費用 while English charts use
// Assets/Liabilities/Equity/Income/Expenses. The AccountType classification
// comes from the chart declaration (`type: asset` etc.), not from the path
// root. The real check is chart membership, done by the journal validator.
func ValidatePath(path string) error {
	if path == "" {
		return fmt.Errorf("account path is empty")
	}
	segments := strings.Split(path, ":")
	if len(segments) < 2 {
		return fmt.Errorf("account path %q must have at least 2 segments", path)
	}
	for _, seg := range segments {
		if seg == "" {
			return fmt.Errorf("account path %q has empty segment", path)
		}
	}
	return nil
}
