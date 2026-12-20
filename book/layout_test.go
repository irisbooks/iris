package book

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestFindBookRoot_FromBookRoot — passing the book root directly resolves
// to that same directory (after symlink/.. canonicalization).
func TestFindBookRoot_FromBookRoot(t *testing.T) {
	root := t.TempDir()
	mustMkBook(t, root)

	got, err := FindBookRoot(root)
	if err != nil {
		t.Fatalf("FindBookRoot: %v", err)
	}
	if !samePath(t, got, root) {
		t.Errorf("got %s; want %s", got, root)
	}
}

// TestFindBookRoot_FromSubdir — the headline behavior: invoke from deep
// inside the book tree, get the book root back. This is the case a fresh
// LLM agent in `journals/2026/04/` cares about.
func TestFindBookRoot_FromSubdir(t *testing.T) {
	root := t.TempDir()
	mustMkBook(t, root)
	deep := filepath.Join(root, "journals", "2026", "04")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatalf("mkdir deep: %v", err)
	}

	got, err := FindBookRoot(deep)
	if err != nil {
		t.Fatalf("FindBookRoot: %v", err)
	}
	if !samePath(t, got, root) {
		t.Errorf("got %s; want %s", got, root)
	}
}

// TestFindBookRoot_NotInBook — outside any book the search ends with
// NotInBookError, not a silent zero value. Callers branch on this to
// print a helpful "pass a path or cd into one" message.
func TestFindBookRoot_NotInBook(t *testing.T) {
	dir := t.TempDir()
	_, err := FindBookRoot(dir)
	if err == nil {
		t.Fatalf("expected error, got nil")
	}
	var nib *NotInBookError
	if !errors.As(err, &nib) {
		t.Errorf("expected *NotInBookError, got %T: %v", err, err)
	}
}

// TestFindBookRoot_EmptyStartUsesCwd — empty start means cwd. Verifies
// the convenience path the CLI relies on.
func TestFindBookRoot_EmptyStartUsesCwd(t *testing.T) {
	root := t.TempDir()
	mustMkBook(t, root)
	sub := filepath.Join(root, "notes")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	oldCwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	defer os.Chdir(oldCwd)
	if err := os.Chdir(sub); err != nil {
		t.Fatalf("chdir: %v", err)
	}

	got, err := FindBookRoot("")
	if err != nil {
		t.Fatalf("FindBookRoot: %v", err)
	}
	if !samePath(t, got, root) {
		t.Errorf("got %s; want %s", got, root)
	}
}

// TestFindBookRoot_NearestWins — when two books are nested (rare but
// possible: a book whose `raw/` holds a smaller sample book for tests),
// the nearest ancestor wins. We don't promise this corner case across
// versions, but locking the current behavior here keeps surprises out
// of the CLI.
func TestFindBookRoot_NearestWins(t *testing.T) {
	outer := t.TempDir()
	mustMkBook(t, outer)
	inner := filepath.Join(outer, "raw", "embedded")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	mustMkBook(t, inner)

	got, err := FindBookRoot(filepath.Join(inner, "notes"))
	if err != nil {
		// inner has no notes dir, but FindBookRoot only stats book.yaml
		// up the chain — fall through is unexpected.
		t.Fatalf("FindBookRoot: %v", err)
	}
	if !samePath(t, got, inner) {
		t.Errorf("got %s; want inner %s", got, inner)
	}
}

// mustMkBook writes the minimal config/book.yaml that IsBook checks for.
// Content doesn't need to parse — IsBook only stats the file.
func mustMkBook(t *testing.T, root string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "config"), 0o755); err != nil {
		t.Fatalf("mkdir config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, FileBook), []byte("schema_version: 1\n"), 0o644); err != nil {
		t.Fatalf("write book.yaml: %v", err)
	}
}

// samePath compares two paths after resolving symlinks. macOS /tmp →
// /private/tmp would otherwise make TempDir paths look mismatched.
func samePath(t *testing.T, a, b string) bool {
	t.Helper()
	ra, err := filepath.EvalSymlinks(a)
	if err != nil {
		t.Fatalf("evalsymlinks %s: %v", a, err)
	}
	rb, err := filepath.EvalSymlinks(b)
	if err != nil {
		t.Fatalf("evalsymlinks %s: %v", b, err)
	}
	return ra == rb
}

func TestIsCanonicalSyncPath(t *testing.T) {
	for p, want := range map[string]bool{
		"AGENTS.md":                    true,
		"journals/2026-10/a.md":        true,
		"config/overlays/overlay.yaml": true,
		"raw/receipts/r.pdf":           true,
		"":                             false,
		"CLAUDE.md":                    false,
		".mcp.json":                    false,
		".git":                         false,
		"compiled/g/config":            false,
		"agents.md":                    false,
		"config//overlays/x.yaml":      false,
		"journals/2026-10/":            false,
		"journals/./a.md":              false,
		"raw/../.git":                  false,
		// Agent-instruction names are refused below the root, so a
		// collaborator or an email attachment cannot plant them.
		"notes/CLAUDE.md":                           false,
		"notes/claude.md":                           false,
		"notes/GEMINI.md":                           false,
		"journals/2026-10/AGENTS.md":                false,
		"filings/AGENTS.override.md":                false,
		"raw/email/2026-10/abc/CLAUDE.md":           false,
		"raw/CLAUDE.local.md":                       false,
		"config/overlay-packages/local/x/AGENTS.md": false,
		"notes/claude-notes.md":                     true,
		"raw/email/2026-10/abc/CLAUDE.md.txt":       true,
		// Windows drops a trailing dot or space and cuts ":stream", so
		// these would land as CLAUDE.md on a Windows member's machine.
		"raw/x/CLAUDE.md.":            false,
		"raw/x/CLAUDE.md ":            false,
		"raw/x/claude.md . ":          false,
		"raw/x/CLAUDE.md::$DATA":      false,
		"notes/AGENTS.md.":            false,
		"raw/x/receipt.pdf.":          false,
		"raw/x /receipt.pdf":          false,
		"raw/NUL":                     false,
		"raw/nul.pdf":                 false,
		"raw/Con":                     false,
		"raw/COM1.txt":                false,
		"raw/lpt9":                    false,
		"raw/COM\u00b9":               false,
		"raw/CONOUT$":                 false,
		"raw/aux /x.pdf":              false,
		"raw/a:b.pdf":                 false,
		"raw/a<b.pdf":                 false,
		"raw/a>b.pdf":                 false,
		"raw/a\"b.pdf":                false,
		"raw/a|b.pdf":                 false,
		"raw/a?b.pdf":                 false,
		"raw/a*b.pdf":                 false,
		"raw/a\x1b]52;c;eA==\x07.pdf": false,
		"raw/a\x7f.pdf":               false,
		"raw/a\u009b2J.pdf":           false,
		"raw/a\tb.pdf":                false,
		// Lookalikes that are fine everywhere.
		"raw/COM10.pdf":      true,
		"raw/console.pdf":    true,
		"raw/nullable.pdf":   true,
		"raw/領収書 2026.pdf":   true,
		"raw/receipt.v2.pdf": true,
		"raw/ab\uff1f.pdf":   true, // full-width question mark is not reserved
		// The book layer's guides sync one level deep, Markdown only,
		// matching what the server's write boundary admits.
		"config/overlays/guides/help.md":     true,
		"config/overlays/guides/sub/help.md": false,
		"config/overlays/guides/help.txt":    false,
		"config/overlays/help.md":            false,
		"config/overlays/guides/CLAUDE.md":   false,
	} {
		if got := IsCanonicalSyncPath(p); got != want {
			t.Errorf("IsCanonicalSyncPath(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestIsAgentInstructionFile_WindowsForms(t *testing.T) {
	for name, want := range map[string]bool{
		"CLAUDE.md":       true,
		"CLAUDE.md.":      true,
		"CLAUDE.md ":      true,
		"Agents.MD. .":    true,
		"GEMINI.md:x":     true,
		"CLAUDE.md.txt":   false,
		"claude-notes.md": false,
		"CLAUDE.mdx":      false,
	} {
		if got := IsAgentInstructionFile(name); got != want {
			t.Errorf("IsAgentInstructionFile(%q) = %v, want %v", name, got, want)
		}
	}
}

// A refused agent-instruction name is refused by IsSyncable too, so the
// local walkers never push it either (scanLocal and loadLiveSyncableFiles
// both filter on IsSyncable).
func TestIsSyncable_RefusesTrailingDotAgentFile(t *testing.T) {
	for _, p := range []string{"raw/x/CLAUDE.md.", "notes/AGENTS.md "} {
		if IsSyncable(p) {
			t.Errorf("IsSyncable(%q) = true, want false", p)
		}
	}
}
