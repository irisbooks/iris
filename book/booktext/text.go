package booktext

import (
	"bytes"
	"strings"
)

// Canonicalize returns the deterministic byte form of a book text file.
//
// The canonical form guarantees stable hashes across operating systems and
// editors. Rules:
//
//  1. Line endings normalized to LF (\n); CRLF and old Mac CR both become LF
//  2. Trailing whitespace (spaces, tabs) on each line removed
//  3. Exactly one trailing newline at the end of the file
//
// The YAML frontmatter is NOT re-serialized — it's treated as opaque text
// bytes. This preserves user formatting (comments, key order, quoting style)
// while still producing stable hashes.
//
// Binary files (PDFs, images) in raw/ should NOT be canonicalized; hash the
// raw bytes directly.
func Canonicalize(content []byte) []byte {
	// Normalize line endings.
	s := string(content)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")

	// Trim trailing whitespace on each line.
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t")
	}
	s = strings.Join(lines, "\n")

	// Exactly one trailing newline.
	s = strings.TrimRight(s, "\n") + "\n"

	return []byte(s)
}

// IsCanonical reports whether content is already in canonical form
// (byte-identical to Canonicalize(content)).
func IsCanonical(content []byte) bool {
	return bytes.Equal(content, Canonicalize(content))
}
