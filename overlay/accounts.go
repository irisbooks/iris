package overlay

import (
	"fmt"
	"sort"
	"strings"

	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/bykey"
)

func accountSelector(raw any) (map[string]any, error) {
	m, ok := raw.(map[string]any)
	if !ok || len(m) != 1 {
		return nil, fmt.Errorf("account_selector must contain exactly one of exact, subtree, contains")
	}
	for kind, value := range bykey.All(m) {
		switch kind {
		case "exact":
			var values []any
			switch v := value.(type) {
			case []any:
				values = v
			case []string:
				for _, s := range v {
					values = append(values, s)
				}
			}
			if len(values) == 0 {
				return nil, fmt.Errorf("account_selector.exact must be a non-empty list of account references")
			}
			refs := make([]string, 0, len(values))
			seen := map[string]bool{}
			for _, raw := range values {
				s, ok := raw.(string)
				if !ok || strings.TrimSpace(s) == "" {
					return nil, fmt.Errorf("account references must be non-empty strings")
				}
				if !seen[s] {
					refs = append(refs, s)
					seen[s] = true
				}
			}
			sort.Strings(refs)
			out := make([]any, len(refs))
			for i, s := range refs {
				out[i] = s
			}
			return map[string]any{"exact": out}, nil
		case "subtree", "contains":
			s, ok := value.(string)
			if !ok || strings.TrimSpace(s) == "" {
				return nil, fmt.Errorf("account_selector.%s must be a non-empty string", kind)
			}
			return map[string]any{kind: s}, nil
		default:
			return nil, fmt.Errorf("unknown account selector %s", kind)
		}
	}
	return nil, fmt.Errorf("missing account selector")
}

func matchesAccount(account string, selector map[string]any) bool {
	if values, ok := selector["exact"].([]any); ok {
		for _, v := range values {
			if account == v {
				return true
			}
		}
		return false
	}
	if root, ok := selector["subtree"].(string); ok {
		return account == root || strings.HasPrefix(account, root+":")
	}
	text, _ := selector["contains"].(string)
	return strings.Contains(account, text)
}

func selectorNative(v ref.Val) (map[string]any, error) {
	raw, err := limitedNative(v)
	if err != nil {
		return nil, err
	}
	// CEL maps convert to bounded JSON-compatible values.
	return accountSelector(raw)
}

func accountMatchesBinding(a, b ref.Val) ref.Val {
	account, ok := a.(types.String)
	if !ok {
		return types.NewErr("account_matches: account must be a string")
	}
	selector, err := selectorNative(b)
	if err != nil {
		return types.WrapErr(fmt.Errorf("account_matches: %w", err))
	}
	return types.Bool(matchesAccount(string(account), selector))
}

func selectAccountsBinding(a, b ref.Val) ref.Val {
	js, ok := a.(journalSet)
	if !ok {
		return types.NewErr("select_accounts: first argument must be journals")
	}
	selector, err := selectorNative(b)
	if err != nil {
		return types.WrapErr(fmt.Errorf("select_accounts: %w", err))
	}
	if len(js.selectors) >= 32 {
		return types.WrapErr(fmt.Errorf("%w: account selector chain exceeds 32", errExecutionLimit))
	}
	if js.budget != nil {
		work := uint64(js.lines+js.accountBytes) + 1
		if exact, ok := selector["exact"].([]any); ok {
			work *= uint64(len(exact)) + 1
		}
		if err := js.budget.charge(work); err != nil {
			return types.WrapErr(err)
		}
	}
	if js.sums != nil {
		js.selectors = append(append([]map[string]any(nil), js.selectors...), selector)
		return js
	}
	out := make([]book.Journal, 0, len(js.journals))
	for _, j := range js.journals {
		filtered := SelectJournalAccounts(j, []map[string]any{selector})
		if len(filtered.Lines) > 0 {
			out = append(out, filtered)
		}
	}
	lines := 0
	for _, journal := range out {
		lines += len(journal.Lines)
	}
	return journalSet{journals: out, budget: js.budget, lines: lines, inputBytes: js.inputBytes, accountBytes: js.accountBytes}
}

// SelectJournalAccounts applies the recipe's successive selectors to one
// streamed journal, preserving the same authored-reference matching.
func SelectJournalAccounts(j book.Journal, selectors []map[string]any) book.Journal {
	if len(selectors) == 0 {
		return j
	}
	out := j
	out.Lines = nil
	for _, line := range j.Lines {
		match := true
		for _, selector := range selectors {
			if !matchesAccount(line.Account, selector) {
				match = false
				break
			}
		}
		if match {
			out.Lines = append(out.Lines, line)
		}
	}
	return out
}

// freezeSelector replaces name matching with the resolved references in recipe
// provenance; replay does not expand a changed naming convention or account set.
func freezeSelector(raw any, js []book.Journal) (map[string]any, error) {
	selector, err := accountSelector(raw)
	if err != nil {
		return nil, err
	}
	if _, ok := selector["exact"]; ok {
		return selector, nil
	}
	seen := map[string]bool{}
	var refs []any
	for _, j := range js {
		for _, line := range j.Lines {
			if matchesAccount(line.Account, selector) && !seen[line.Account] {
				seen[line.Account] = true
				refs = append(refs, line.Account)
			}
		}
	}
	if len(refs) == 0 {
		return nil, fmt.Errorf("account selector matched no accounts; use exact references for an account with no activity")
	}
	return accountSelector(map[string]any{"exact": refs})
}
