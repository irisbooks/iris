package main

// Loading a local book's journals and assets for the commands that read it.

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/asset"
	"github.com/irisbooks/iris/book"
)

// loadAllJournals reads and parses the book's journals; the first that can't
// be read fails the load, and so do amounts no report could add up.
func loadAllJournals(bookPath string) ([]book.Journal, error) {
	snapshot, cfg, err := readRecords(bookPath, book.DirJournals)
	if err != nil {
		return nil, err
	}
	var out []book.Journal
	for _, record := range snapshot.Records(book.DirJournals) {
		if record.Err != nil {
			return nil, record.Err
		}
		// The system's own separators: filings recorded before paths were
		// book-relative hold this path, and are replayed with it.
		path := filepath.Join(bookPath, filepath.FromSlash(record.Path))
		j, err := book.ParseJournalBytes(path, record.Raw, cfg.Scale, cfg.UnitTable())
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	if err := accounting.CheckTotals(out); err != nil {
		return nil, err
	}
	return out, snapshot.Verify()
}

func readRecords(bookPath, dir string) (*book.Snapshot, book.Config, error) {
	snapshot, err := book.ReadSnapshot(bookPath, dir)
	if err != nil {
		return nil, book.Config{}, err
	}
	raw, err := snapshot.Read(book.FileBook)
	if err != nil {
		return nil, book.Config{}, err
	}
	cfg, err := book.ParseConfigBytes(raw)
	return snapshot, cfg, err
}

// loadAllAssets walks bookPath/assets and parses every .md file as a
// book.Asset using the book's scale. Empty / missing assets dir
// returns an empty slice without error — the asset feature is
// optional per-book. The first file that doesn't parse, or whose
// schedule can't be worked out, fails the load.
func loadAllAssets(bookPath string) ([]book.Asset, error) {
	assets, broken, err := loadAssets(bookPath)
	if err != nil {
		return nil, err
	}
	if len(broken) > 0 {
		return nil, fmt.Errorf("%s: %w", broken[0].path, broken[0].err)
	}
	if err := asset.CheckTotals(assets); err != nil {
		return nil, err
	}
	return assets, nil
}

// brokenAsset is an asset file that doesn't parse, or whose schedule can't
// be worked out.
type brokenAsset struct {
	path string
	err  error
}

// loadAssets is loadAllAssets that keeps going past a broken file, for iris
// view's Fixed assets, which lists the rest and says what's wrong with it.
// The input limits still stop the load.
func loadAssets(bookPath string) ([]book.Asset, []brokenAsset, error) {
	snapshot, cfg, err := readRecords(bookPath, book.DirAssets)
	if err != nil {
		return nil, nil, err
	}
	var out []book.Asset
	var broken []brokenAsset
	work, inputBytes := 0, 0
	records := snapshot.Records(book.DirAssets)
	if len(records) > 4096 {
		return nil, nil, fmt.Errorf("asset input exceeds 4096 files")
	}
	for _, record := range records {
		path := filepath.Join(bookPath, filepath.FromSlash(record.Path))
		if record.Err != nil {
			broken = append(broken, brokenAsset{path, record.Err})
			continue
		}
		inputBytes += len(record.Raw)
		if inputBytes > 64<<20 {
			return nil, nil, fmt.Errorf("asset input exceeds 64 MiB aggregate source bytes")
		}
		a, err := book.ParseAssetBytes(path, record.Raw, cfg.Scale)
		if err != nil {
			broken = append(broken, brokenAsset{path, err})
			continue
		}
		rows := a.UsefulLifeMonths
		if len(a.Schedule) > 0 {
			rows = len(a.Schedule)
		} else if a.Method == book.AssetMethodExpensed {
			rows = 1
		}
		if rows > 100000-work {
			return nil, nil, fmt.Errorf("asset input exceeds 100000 aggregate schedule rows")
		}
		if _, err := asset.ComputeSchedule(a); err != nil {
			broken = append(broken, brokenAsset{path, err})
			continue
		}
		work += rows
		out = append(out, a)
	}
	return out, broken, nil
}

// relativizeJournalPaths rewrites each journal's absolute FilePath (set by
// ParseJournalFile) to a book-relative, forward-slash path so CLI output
// and the cross-reference matching in `iris search` use the same path
// vocabulary the files themselves carry (e.g. "journals/2026-…").
// A path that can't be relativized is left untouched.
func relativizeJournalPaths(journals []book.Journal, bookPath string) {
	for i := range journals {
		if rel, err := filepath.Rel(bookPath, journals[i].FilePath); err == nil {
			journals[i].FilePath = filepath.ToSlash(rel)
		}
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

// readBookError names the folder in an error from reading one of several
// books, unless the error does.
func readBookError(folder string, err error) error {
	var notBook *book.NotBookError
	if errors.As(err, &notBook) {
		return &book.NotBookError{Path: folder}
	}
	return fmt.Errorf("%s: %w", folder, err)
}
