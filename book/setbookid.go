package book

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// SetBookID rewrites book_id in <bookPath>/config/book.yaml in place.
// Surgical line-replace — preserves comments, field ordering, and any
// extra YAML keys. Falls back to a full Config marshal only if the
// file has no book_id line at all (which would indicate a corrupt or
// pre-schema-version-1 file).
//
// Changing identity retains the old sync directory in a local backup so
// receipts, queued mutations and snapshots cannot be applied to another book.
// A failed config write restores that directory. The local book ID is stable.
func SetBookID(bookPath, newID string) error {
	return setBookID(bookPath, newID, writeFileAtomic)
}

func setBookID(bookPath, newID string, write func(string, []byte) error) error {
	unlock, err := LockSync(bookPath)
	if err != nil {
		return err
	}
	defer unlock()
	return setBookIDLocked(bookPath, newID, write)
}

func setBookIDLocked(bookPath, newID string, write func(string, []byte) error) error {
	target := filepath.Join(bookPath, FileBook)
	body, err := os.ReadFile(target)
	if err != nil {
		return fmt.Errorf("read %s: %w", FileBook, err)
	}
	var current struct {
		BookID string `yaml:"book_id"`
	}
	if err := yaml.Unmarshal(body, &current); err != nil {
		return fmt.Errorf("parse %s: %w", FileBook, err)
	}
	if current.BookID == newID {
		return nil
	}

	out, replaced := replaceBookIDLine(body, newID)
	if !replaced {
		// No book_id line in the file — load + rewrite the whole config
		// so the field is at least present. Loses comments; rare path.
		cfg, err := ParseConfigFile(target)
		if err != nil {
			return fmt.Errorf("parse %s: %w", FileBook, err)
		}
		cfg.BookID = newID
		out, err = marshalYAMLCanonical(cfg)
		if err != nil {
			return err
		}
	}

	syncPath := filepath.Join(bookPath, ".iris", "sync")
	backup, err := archiveSyncForRelink(syncPath)
	if err != nil {
		return err
	}
	if err := write(target, out); err != nil {
		if backup != "" {
			if restoreErr := os.Rename(backup, syncPath); restoreErr != nil {
				return fmt.Errorf("write book id: %w; restoring sync state failed: %v (backup: %s)", err, restoreErr, backup)
			}
		}
		return err
	}
	return nil
}

func archiveSyncForRelink(path string) (string, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("cannot relink: %s must be a directory, not a symlink or file", path)
	}
	backup, err := os.MkdirTemp(filepath.Dir(path), "sync-before-link-")
	if err != nil {
		return "", err
	}
	// Rename to an absent path for Windows compatibility; the random name
	// reserves the destination without replacing another retained backup.
	if err := os.Remove(backup); err != nil {
		return "", err
	}
	if err := os.Rename(path, backup); err != nil {
		return "", err
	}
	return backup, nil
}

// replaceBookIDLine swaps the value on the first top-level
// `book_id:` line. Returns the new bytes + a flag indicating whether
// a replacement happened. Top-level means the line has no leading
// whitespace; this avoids touching `source_book_id:` or any nested
// archive fields.
func replaceBookIDLine(body []byte, newID string) ([]byte, bool) {
	var out bytes.Buffer
	out.Grow(len(body) + len(newID))

	scanner := bufio.NewScanner(bytes.NewReader(body))
	// Default Scanner buffer (64KiB) is plenty for book.yaml, but bump
	// to be safe against unusually long comment lines.
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	replaced := false
	for scanner.Scan() {
		line := scanner.Text()
		if !replaced && isTopLevelBookIDLine(line) {
			out.WriteString("book_id: ")
			out.WriteString(yamlQuoteIfNeeded(newID))
			out.WriteByte('\n')
			replaced = true
			continue
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	if err := scanner.Err(); err != nil {
		// Malformed input — fall back to the original bytes so the
		// caller can take the full-rewrite path.
		return body, false
	}

	// If the original file didn't end with a newline, drop the trailing
	// one we added so we don't change file length unnecessarily.
	result := out.Bytes()
	if len(body) > 0 && body[len(body)-1] != '\n' && len(result) > 0 && result[len(result)-1] == '\n' {
		result = result[:len(result)-1]
	}
	return result, replaced
}

// isTopLevelBookIDLine reports whether a line starts a top-level
// `book_id:` mapping. Tolerates trailing whitespace before the colon
// but rejects indented lines (those belong to nested blocks like
// `archive.source_book_id:`).
func isTopLevelBookIDLine(line string) bool {
	if len(line) == 0 || line[0] == ' ' || line[0] == '\t' {
		return false
	}
	// Strip "book_id" prefix; what follows should be optional spaces
	// then a colon.
	if !strings.HasPrefix(line, "book_id") {
		return false
	}
	rest := line[len("book_id"):]
	rest = strings.TrimLeft(rest, " \t")
	return strings.HasPrefix(rest, ":")
}

// yamlQuoteIfNeeded returns s, double-quoted if it could otherwise be
// misinterpreted by YAML parsers (empty string, leading dash, etc.).
// Identifier-like strings (UUIDs, "bk_…", "lb_…") need no quoting.
func yamlQuoteIfNeeded(s string) string {
	if s == "" {
		return `""`
	}
	for _, r := range s {
		if !(r == '-' || r == '_' ||
			(r >= '0' && r <= '9') ||
			(r >= 'a' && r <= 'z') ||
			(r >= 'A' && r <= 'Z')) {
			b, err := yamlEncodeQuoted(s)
			if err != nil {
				return `""`
			}
			return b
		}
	}
	return s
}

// yamlEncodeQuoted wraps s as a YAML double-quoted scalar with backslash
// escapes for control / non-printable characters. Defensive — book ids
// are alphanumeric in practice, but a hand-edited book.yaml could pass
// arbitrary input through.
func yamlEncodeQuoted(s string) (string, error) {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String(), nil
}

// WithBookID changes only the top-level identity in a config byte slice.
func WithBookID(body []byte, id string) ([]byte, error) {
	if _, err := ParseConfigBytes(body); err != nil {
		return nil, err
	}
	out, ok := replaceBookIDLine(body, id)
	if !ok {
		return nil, fmt.Errorf("config/book.yaml has no book_id field")
	}
	return out, nil
}
