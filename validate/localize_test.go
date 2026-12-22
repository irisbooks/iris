package validate

import (
	"errors"
	"testing"
)

// TestStructuralIssuesAreLocalized guards that the write-boundary validators
// emit Issues carrying a MsgCode (not bare Message-only literals), so JA
// surfaces render Japanese rather than silently falling back to EN. Each case
// also asserts the EN rendering is unchanged — MsgError pre-renders EN, so the
// wire contract must match the pre-localization string exactly.
func TestStructuralIssuesAreLocalized(t *testing.T) {
	cases := []struct {
		name   string
		path   string
		body   []byte
		wantEN string // exact pre-rendered EN Message
		wantJA string // exact JA rendering via MsgCode
	}{
		{
			name:   "book.yaml empty",
			path:   "config/book.yaml",
			body:   nil,
			wantEN: "file is empty",
			wantJA: "ファイルが空です",
		},
		{
			name:   "chart bad type",
			path:   "config/chart-of-accounts.yaml",
			body:   []byte("accounts:\n  - path: Asset:Cash\n    type: bogus\n"),
			wantEN: `invalid type "bogus" (must be asset, liability, equity, income or expense)`,
			wantJA: `不正な種別 "bogus"(asset・liability・equity・income・expense のいずれか)`,
		},
		{
			name:   "journal missing date",
			path:   "journals/2026/x.md",
			body:   []byte("---\nstatus: draft\nlines:\n  - {account: \"A:B\", debit: 1}\n  - {account: \"C:D\", credit: 1}\n---\n"),
			wantEN: "required (YYYY-MM-DD)",
			wantJA: "必須です(YYYY-MM-DD)",
		},
		{
			name:   "note not utf-8",
			path:   "notes/x.md",
			body:   []byte{0xff, 0xfe, 0x00},
			wantEN: "notes must be valid UTF-8",
			wantJA: "ノートは有効な UTF-8 である必要があります",
		},
		{
			name:   "path traversal",
			path:   "journals/../etc/passwd",
			body:   []byte("x"),
			wantEN: "path traversal not allowed",
			wantJA: "パスのトラバーサルは許可されていません",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ValidatePath(tc.path, tc.body, "", 0)
			var ve *Error
			if !errors.As(err, &ve) || len(ve.Issues) == 0 {
				t.Fatalf("expected a validation Error with issues, got %v", err)
			}
			iss := findIssue(ve.Issues, tc.wantEN)
			if iss == nil {
				t.Fatalf("no issue with EN message %q; got %+v", tc.wantEN, ve.Issues)
			}
			if iss.MsgCode == "" {
				t.Errorf("issue %q carries no MsgCode — JA surfaces will fall back to EN", tc.wantEN)
			}
			if got := iss.Localize("en"); got != tc.wantEN {
				t.Errorf("Localize(en) = %q, want %q (wire contract changed)", got, tc.wantEN)
			}
			if got := iss.Localize("ja"); got != tc.wantJA {
				t.Errorf("Localize(ja) = %q, want %q", got, tc.wantJA)
			}
		})
	}
}

func findIssue(issues []Issue, enMessage string) *Issue {
	for i := range issues {
		if issues[i].Message == enMessage {
			return &issues[i]
		}
	}
	return nil
}
