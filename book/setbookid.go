package book

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// SetBookID rewrites book_id in <bookPath>/config/book.yaml in place,
// keeping comments, field order and any extra YAML keys
// (setTopLevelScalars). A file without book_id gets it after
// schema_version.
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

	out, err := setBookIDText(body, newID)
	if err != nil {
		return fmt.Errorf("set book_id in %s: %w", FileBook, err)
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

// yamlQuoteIfNeeded returns s as a YAML scalar: as it is when it reads back
// as that string (identifier-like ids: UUIDs, "bk_…", "lb_…"), double-quoted
// otherwise. Identifier characters alone aren't enough: `---`, `null` and
// `123` don't read back as text.
func yamlQuoteIfNeeded(s string) string {
	plain := s != ""
	for _, r := range s {
		if !(r == '-' || r == '_' ||
			(r >= '0' && r <= '9') ||
			(r >= 'a' && r <= 'z') ||
			(r >= 'A' && r <= 'Z')) {
			plain = false
			break
		}
	}
	if plain {
		if back, err := topLevelMapping([]byte("v: " + s)); err == nil && len(back.Content) == 2 && back.Content[1].ShortTag() == "!!str" && back.Content[1].Value == s {
			return s
		}
	}
	b, err := yamlEncodeQuoted(s)
	if err != nil {
		return `""`
	}
	return b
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
	cfg, err := ParseConfigBytes(body)
	if err != nil {
		return nil, err
	}
	if root, err := topLevelMapping(body); err != nil || !hasKey(root, "book_id") {
		return nil, fmt.Errorf("config/book.yaml has no book_id field")
	}
	if cfg.BookID == id {
		return body, nil
	}
	return setBookIDText(body, id)
}

// setBookIDText sets the top-level book_id in book.yaml's text.
func setBookIDText(body []byte, id string) ([]byte, error) {
	return setTopLevelScalars(body, topLevelScalar{key: "book_id", text: yamlQuoteIfNeeded(id), after: "schema_version"})
}

func hasKey(mapping *yaml.Node, key string) bool {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return true
		}
	}
	return false
}
