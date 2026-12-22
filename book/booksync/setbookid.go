package booksync

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookedit"
	"github.com/irisbooks/iris/book/booktext"
)

// SetBookID rewrites book_id in <bookPath>/config/book.yaml in place,
// keeping comments, field order and any extra YAML keys
// (WithBookID). A file without book_id gets it after
// schema_version.
//
// Changing identity retains the old sync directory in a local backup so
// receipts, queued mutations and snapshots cannot be applied to another book.
// A failed config write restores that directory. The local book ID is stable.
func SetBookID(bookPath, newID string) error {
	return setBookID(bookPath, newID, book.WriteFileAtomic)
}

func setBookID(bookPath, newID string, write func(string, []byte) error) error {
	unlock, err := Lock(bookPath)
	if err != nil {
		return err
	}
	defer unlock()
	return setBookIDLocked(bookPath, newID, write)
}

func setBookIDLocked(bookPath, newID string, write func(string, []byte) error) error {
	target := filepath.Join(bookPath, book.FileBook)
	body, err := book.ReadFileUpTo(target, booktext.MaxConfigBytes)
	if err != nil {
		return fmt.Errorf("read %s: %w", book.FileBook, err)
	}
	var current struct {
		BookID string `yaml:"book_id"`
	}
	if err := yaml.Unmarshal(body, &current); err != nil {
		return fmt.Errorf("parse %s: %w", book.FileBook, err)
	}
	if current.BookID == newID {
		return nil
	}

	out, err := bookedit.WithBookID(body, newID)
	if err != nil {
		return fmt.Errorf("set book_id in %s: %w", book.FileBook, err)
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
