package book

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// ErrNotABook is returned by LoadConfigForCommand when the path has no
// config/book.yaml. Callers translate this into a user-friendly message
// (e.g. "iris validate: <path> is not an IrisBooks book").
var ErrNotABook = errors.New("not an IrisBooks book (config/book.yaml missing)")

// LoadConfigForCommand parses config/book.yaml at bookPath. The bool
// return is true when the book is in archive mode (Config.IsArchive()).
// CLI commands use it as the canonical entry point: write commands
// refuse when the bool is true, read commands print the banner and
// proceed.
//
// Returns ErrNotABook (wrapped) when the file does not exist so
// callers can branch on errors.Is.
func LoadConfigForCommand(bookPath string) (Config, bool, error) {
	configPath := filepath.Join(bookPath, FileBook)
	if _, err := os.Stat(configPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, false, fmt.Errorf("%s: %w", bookPath, ErrNotABook)
		}
		return Config{}, false, fmt.Errorf("stat %s: %w", configPath, err)
	}
	cfg, err := ParseConfigFile(configPath)
	if err != nil {
		return Config{}, false, err
	}
	return cfg, cfg.IsArchive(), nil
}

// ArchiveBannerLine renders the single-line archive banner shown at
// the top of read-command output (and as the body of `iris status`).
// Format:
//
//	ARCHIVE — FY2025, archived 2026-04-30 (read-only)
//
// Returns "" when the config is not an archive — callers can
// unconditionally print the result and get nothing for live books.
func ArchiveBannerLine(c Config) string {
	if !c.IsArchive() {
		return ""
	}
	day := c.Archive.ArchivedAt.Format("2006-01-02")
	return fmt.Sprintf("ARCHIVE — FY%d, archived %s (read-only)", c.Archive.FiscalYear, day)
}

// PrintArchiveBanner writes the banner to w when the config is an
// archive. No-op for live books. Convenience over the formatter so
// every command site is one line.
func PrintArchiveBanner(w io.Writer, c Config) {
	if line := ArchiveBannerLine(c); line != "" {
		fmt.Fprintln(w, line)
	}
}

// ErrArchiveReadOnly is the sentinel used by write commands when they
// detect archive mode. Every surface shows the same message. No command
// turns an archive back into a live book, so it points at the live one.
var ErrArchiveReadOnly = errors.New("this folder is a read-only fiscal-year archive; edits and sync are disabled. To change that year, work in its live book (`iris clone <book-id>`)")

// EnsureWritable returns ErrArchiveReadOnly when bookPath is an
// archive. Returns nil for live books AND for paths that aren't
// IrisBooks books at all — write commands handle the "not a book"
// case via their own checks (or by creating one, e.g. iris init).
//
// The exception keeps `iris init` simple: it creates a new book and
// shouldn't fail just because the parent doesn't yet contain a
// config/book.yaml. iris init layers a separate refuse-if-archive
// check on the *target* path.
func EnsureWritable(bookPath string) error {
	info, err := ReadTransportConfig(bookPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.Archived {
		cfg, _, err := LoadConfigForCommand(bookPath)
		if err != nil {
			return fmt.Errorf("%s: %w", bookPath, ErrArchiveReadOnly)
		}
		return fmt.Errorf("%s: %w (archived %s, FY%d)",
			bookPath, ErrArchiveReadOnly,
			cfg.Archive.ArchivedAt.Format(time.RFC3339), cfg.Archive.FiscalYear)
	}
	return nil
}
