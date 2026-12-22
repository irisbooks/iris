package verdict

import (
	"fmt"
	"strings"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/validate"
)

// AssetAccountRef is one of an asset's account references: the frontmatter
// field and the account path it names.
type AssetAccountRef struct {
	Field string
	Path  string
}

// AssetAccountRefs lists an asset's account references in a stable order,
// leaving out empty ones (the structural check requires them).
func AssetAccountRefs(a *book.Asset) []AssetAccountRef {
	out := make([]AssetAccountRef, 0, 3)
	for _, r := range []AssetAccountRef{
		{"asset_account", a.AssetAccount},
		{"depreciation_expense_account", a.DepreciationExpenseAccount},
		{"accumulated_depreciation_account", a.AccumulatedDepreciationAccount},
	} {
		if strings.TrimSpace(r.Path) != "" {
			out = append(out, r)
		}
	}
	return out
}

// UnlistedAssetAccounts judges an asset's references the chart doesn't list
// the way a journal's lines are judged, since the ledger turns them into
// depreciation lines. In a strict book each is refused. With
// strict_accounts: false one with a recognized prefix is accepted with a
// warning, and the statements type it by its prefix or nearest listed
// parent; one without a prefix is refused (accounting.UnlistedAccount).
func UnlistedAssetAccounts(unlisted []AssetAccountRef, strict bool) (warnings, refusals []validate.Issue) {
	for _, r := range unlisted {
		field := "frontmatter." + r.Field
		if strict {
			refusals = append(refusals, validate.MsgError(field, "UNKNOWN_ACCOUNT", bookmsg.AssetUnknownAccount,
				map[string]any{"field": r.Field, "account": fmt.Sprintf("%q", r.Path)}))
			continue
		}
		code, args, refused := accounting.UnlistedAccount(r.Path)
		if refused {
			refusals = append(refusals, validate.MsgError(field, "UNKNOWN_ACCOUNT", code, args))
			continue
		}
		warnings = append(warnings, validate.MsgWarning(field, "UNKNOWN_ACCOUNT", code, args))
	}
	return warnings, refusals
}
