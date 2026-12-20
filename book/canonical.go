package book

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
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

// HashBytes returns the canonical SHA-256 hash of the given content as
// "sha256:<hex>".
func HashBytes(content []byte) string {
	canonical := Canonicalize(content)
	sum := sha256.Sum256(canonical)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// HashRawBytes returns the SHA-256 hash of the given content WITHOUT
// canonicalization. Use for binary files (PDFs, images, CSVs treated as
// binary).
func HashRawBytes(content []byte) string {
	sum := sha256.Sum256(content)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// ContentSha returns the wire-format ("sha256:<hex>") content hash for a
// book-relative path. Text files are canonicalized first so line endings,
// trailing whitespace, and final-newline differences don't change the hash
// across operating systems and editors; binary files (raw/, compiled
// binaries) are hashed verbatim. Both the sync client and server route
// through this single authority so the two can't compute divergent hashes
// for the same file.
func ContentSha(rel string, content []byte) string {
	if IsBinaryPath(rel) {
		return HashRawBytes(content)
	}
	return HashBytes(content)
}

// HashFile reads a file, canonicalizes its content, and returns the SHA-256
// hash. Canonicalizes text files; callers should use HashRawFile for binary.
func HashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		return "", err
	}
	return HashBytes(b), nil
}

// HashRawFile reads a file and returns the SHA-256 hash of its raw bytes
// without canonicalization. For binary content.
func HashRawFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// CanonicalizeReader canonicalizes content read from r.
func CanonicalizeReader(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return Canonicalize(b), nil
}

// IsCanonical reports whether content is already in canonical form
// (byte-identical to Canonicalize(content)).
func IsCanonical(content []byte) bool {
	return bytes.Equal(content, Canonicalize(content))
}
