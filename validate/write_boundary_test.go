package validate

import (
	"errors"
	"strings"
	"testing"
)

// TestValidatePath_PathShape covers the cross-cutting checks that run
// before any per-prefix dispatch: empty paths, absolute paths, traversal.
func TestValidatePath_PathShape(t *testing.T) {
	cases := []struct {
		name string
		path string
		want string // substring expected in the first issue message
	}{
		{"empty", "", "required"},
		{"absolute", "/journals/x.md", "book-relative"},
		{"traversal-parent", "journals/../config/book.yaml", "traversal"},
		{"traversal-dot", "journals/./x.md", "traversal"},
		{"trailing-dotdot", "journals/..", "traversal"},
		{"backslash", "journals\\x.md", "forward slashes"},
		{"empty-segment", "config//overlays/x.yaml", "empty segments"},
		{"trailing-slash", "journals/2026-10/", "empty segments"},
		{"trailing-dot", "raw/x/CLAUDE.md.", "every OS"},
		{"trailing-space", "raw/x/receipt.pdf ", "every OS"},
		{"device-name", "raw/uploads/2026-11/abc/NUL", "every OS"},
		{"device-name-ext", "raw/com1.pdf", "every OS"},
		{"colon", "raw/a:b.pdf", "every OS"},
		{"question-mark", "raw/a?.pdf", "every OS"},
		{"escape-sequence", "raw/\x1b]52;c;eA==\x07x.pdf", "every OS"},
		{"c1-control", "journals/2026-10/\u009ba.md", "every OS"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ValidatePath(tc.path, []byte("x"), "", 0)
			if err == nil {
				t.Fatalf("expected error for path %q", tc.path)
			}
			var ve *Error
			if !errors.As(err, &ve) {
				t.Fatalf("expected *Error, got %T", err)
			}
			if len(ve.Issues) == 0 {
				t.Fatalf("expected at least one issue")
			}
			if !strings.Contains(ve.Issues[0].Message, tc.want) {
				t.Fatalf("issue[0].Message = %q, want substring %q",
					ve.Issues[0].Message, tc.want)
			}
		})
	}
}

// TestValidatePath_UnknownPrefix ensures reserved paths outside the known
// book subtrees surface as 400 — the plan's "reserve for future schemas"
// contract.
func TestValidatePath_UnknownPrefix(t *testing.T) {
	_, err := ValidatePath("weird/nowhere.txt", []byte("x"), "", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %v", err)
	}
	if !strings.Contains(ve.Issues[0].Message, "unknown path prefix") {
		t.Fatalf("unexpected message: %s", ve.Issues[0].Message)
	}
}

// TestValidatePath_TopLevel confirms README-style top-level files pass
// through as opaque (no parsing).
func TestValidatePath_TopLevel(t *testing.T) {
	pp, err := ValidatePath("README.md", []byte("hello"), "text/markdown", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pp.Kind != KindOpaque {
		t.Fatalf("kind = %q, want opaque", pp.Kind)
	}
}

// TestValidatePath_WitnessesOpaque confirms legacy Phase-0 witnesses/
// files now sync as opaque bytes rather than being rejected (commit
// 1c90679 retired the chain; this completes the cleanup so pre-pivot
// clones can sync). See architecture/2026-05-06-conventions-over-validators.md.
func TestValidatePath_WitnessesOpaque(t *testing.T) {
	pp, err := ValidatePath("witnesses/2026-04-19.json", []byte("{}"), "application/json", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pp.Kind != KindOpaque {
		t.Fatalf("kind = %q, want opaque", pp.Kind)
	}
}
