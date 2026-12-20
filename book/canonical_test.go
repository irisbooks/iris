package book

import (
	"testing"
)

func TestCanonicalize(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", "\n"},
		{"single line no newline", "hello", "hello\n"},
		{"single trailing newline", "hello\n", "hello\n"},
		{"multiple trailing newlines", "hello\n\n\n", "hello\n"},
		{"CRLF normalized", "a\r\nb\r\nc", "a\nb\nc\n"},
		{"old Mac CR normalized", "a\rb\rc", "a\nb\nc\n"},
		{"mixed line endings", "a\r\nb\rc\nd", "a\nb\nc\nd\n"},
		{"trailing whitespace trimmed", "a  \nb\t\nc", "a\nb\nc\n"},
		{"trailing tab at EOF", "a\nb\t\n", "a\nb\n"},
		{"frontmatter preserved", "---\nfoo: bar\n---\n\nbody", "---\nfoo: bar\n---\n\nbody\n"},
		{"YAML structure preserved", "---\nkey1: v1\n  nested: v2\n---\n", "---\nkey1: v1\n  nested: v2\n---\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := string(Canonicalize([]byte(tc.in)))
			if got != tc.want {
				t.Errorf("Canonicalize(%q)\n  got:  %q\n  want: %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestIsCanonical(t *testing.T) {
	canonical := "a\nb\n"
	if !IsCanonical([]byte(canonical)) {
		t.Errorf("expected %q to be canonical", canonical)
	}
	nonCanonical := "a\r\nb\n"
	if IsCanonical([]byte(nonCanonical)) {
		t.Errorf("expected %q to be non-canonical", nonCanonical)
	}
}

func TestHashBytes_Stable(t *testing.T) {
	// Different line-ending representations of the same content must hash identically.
	variants := []string{
		"a\nb\nc\n",
		"a\r\nb\r\nc\r\n",
		"a\r\nb\nc\n",
		"a  \nb\nc\n",   // trailing whitespace
		"a\nb\nc\n\n\n", // multiple trailing newlines
	}
	first := HashBytes([]byte(variants[0]))
	for _, v := range variants[1:] {
		got := HashBytes([]byte(v))
		if got != first {
			t.Errorf("HashBytes(%q) = %s; want %s (from %q)", v, got, first, variants[0])
		}
	}
}

func TestHashBytes_Sensitive(t *testing.T) {
	// Different content must produce different hashes.
	a := HashBytes([]byte("hello world\n"))
	b := HashBytes([]byte("hello, world\n"))
	if a == b {
		t.Errorf("expected different hashes for different content; got %s for both", a)
	}
}

// TestContentSha_CrossPlatformText locks in the property the whole
// canonicalize-on-hash change exists for: the same logical text file edited
// on Windows (CRLF), Mac/Linux (LF), or classic Mac (CR) — with or without
// trailing whitespace and final-newline variations — hashes identically, so
// cross-platform editing/book-share doesn't churn or conflict.
func TestContentSha_CrossPlatformText(t *testing.T) {
	rel := "journals/2026-04/x.md"
	variants := map[string]string{
		"lf":               "---\ndate: 2026-04-27\n---\nbody\n",
		"crlf":             "---\r\ndate: 2026-04-27\r\n---\r\nbody\r\n",
		"cr":               "---\rdate: 2026-04-27\r---\rbody\r",
		"no final newline": "---\ndate: 2026-04-27\n---\nbody",
		"trailing ws":      "---\ndate: 2026-04-27  \n---\nbody\t\n",
		"double final nl":  "---\ndate: 2026-04-27\n---\nbody\n\n",
	}
	want := ContentSha(rel, []byte(variants["lf"]))
	for name, v := range variants {
		if got := ContentSha(rel, []byte(v)); got != want {
			t.Errorf("%s: ContentSha = %s; want %s (cross-platform text must match LF)", name, got, want)
		}
	}
}

// TestContentSha_BinaryVerbatim verifies raw/ binaries are hashed byte-for-
// byte — never canonicalized — so a PDF/image with bytes that look like
// CRLF is not corrupted and two blobs differing by one byte hash apart.
func TestContentSha_BinaryVerbatim(t *testing.T) {
	rel := "raw/receipts/scan.pdf"
	withCRLF := []byte("%PDF-1.7\r\n\x00\x01binary\r\n")
	withLF := []byte("%PDF-1.7\n\x00\x01binary\n")
	if ContentSha(rel, withCRLF) == ContentSha(rel, withLF) {
		t.Error("raw/ binary must be hashed verbatim; CRLF and LF should differ")
	}
	// And it equals the raw (non-canonical) hash.
	if got, want := ContentSha(rel, withCRLF), HashRawBytes(withCRLF); got != want {
		t.Errorf("ContentSha(raw) = %s; want HashRawBytes = %s", got, want)
	}
}

func TestIsBinaryPath(t *testing.T) {
	binary := []string{"raw/x.pdf", "raw/a/b.png", "compiled/report.pdf", "compiled/sheet.xlsx"}
	text := []string{
		"journals/2026-04/x.md", "assets/laptop.md", "notes/todos.md",
		"config/book.yaml", "config/chart-of-accounts.yaml",
		"compiled/summary.md", "compiled/data.csv", "README.md",
	}
	for _, p := range binary {
		if !IsBinaryPath(p) {
			t.Errorf("IsBinaryPath(%q) = false; want true", p)
		}
	}
	for _, p := range text {
		if IsBinaryPath(p) {
			t.Errorf("IsBinaryPath(%q) = true; want false", p)
		}
	}
}
