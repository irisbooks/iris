package booktext

import (
	"errors"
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

func TestSplitFrontmatter(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		in := "---\nfoo: bar\n---\n\nbody text\n"
		fm, body, err := SplitFrontmatter([]byte(in))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if string(fm) != "foo: bar\n" {
			t.Errorf("fm = %q; want %q", fm, "foo: bar\n")
		}
		// Body preserves the blank line separator — markdown convention.
		if string(body) != "\nbody text\n" {
			t.Errorf("body = %q; want %q", body, "\nbody text\n")
		}
	})

	t.Run("no body", func(t *testing.T) {
		in := "---\nfoo: bar\n---\n"
		fm, body, err := SplitFrontmatter([]byte(in))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if string(fm) != "foo: bar\n" {
			t.Errorf("fm = %q; want %q", fm, "foo: bar\n")
		}
		if len(body) != 0 {
			t.Errorf("body = %q; want empty", body)
		}
	})

	t.Run("missing opening delim", func(t *testing.T) {
		_, _, err := SplitFrontmatter([]byte("foo: bar\n---\nbody\n"))
		if !errors.Is(err, ErrMissingFrontmatter) {
			t.Errorf("err = %v; want ErrMissingFrontmatter", err)
		}
	})

	t.Run("unterminated", func(t *testing.T) {
		_, _, err := SplitFrontmatter([]byte("---\nfoo: bar\n"))
		if !errors.Is(err, ErrUnterminatedFrontmatter) {
			t.Errorf("err = %v; want ErrUnterminatedFrontmatter", err)
		}
	})

	t.Run("empty", func(t *testing.T) {
		_, _, err := SplitFrontmatter([]byte("---\n\n---\nbody\n"))
		if !errors.Is(err, ErrEmptyFrontmatter) {
			t.Errorf("err = %v; want ErrEmptyFrontmatter", err)
		}
	})
}
