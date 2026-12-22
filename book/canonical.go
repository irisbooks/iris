package book

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"

	"github.com/irisbooks/iris/book/booktext"
)

// HashBytes returns the canonical SHA-256 hash of the given content as
// "sha256:<hex>".
func HashBytes(content []byte) string {
	canonical := booktext.Canonicalize(content)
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
