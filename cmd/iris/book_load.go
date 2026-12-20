package main

// Loading a local book's journals and assets for the commands that read it.

import (
	"fmt"
	"path/filepath"

	"github.com/irisbooks/iris/accounting/asset"
	"github.com/irisbooks/iris/book"
)

func loadAllJournals(bookPath string) ([]book.Journal, error) {
	scale := 0
	if cfg, err := book.ParseConfigFile(filepath.Join(bookPath, book.FileBook)); err == nil {
		scale = cfg.Scale
	}
	units, err := book.LoadUnits(bookPath)
	if err != nil {
		return nil, fmt.Errorf("load units: %w", err)
	}
	dir := filepath.Join(bookPath, book.DirJournals)
	var out []book.Journal
	err = filepathWalkMD(dir, func(path string) error {
		j, err := book.ParseJournalFile(path, scale, units)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		out = append(out, j)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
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
	scale := 0
	if cfg, err := book.ParseConfigFile(filepath.Join(bookPath, book.FileBook)); err == nil {
		scale = cfg.Scale
	}
	dir := filepath.Join(bookPath, book.DirAssets)
	var out []book.Asset
	var broken []brokenAsset
	work, inputBytes := 0, 0
	err := filepathWalkMD(dir, func(path string) error {
		if len(out)+len(broken) >= 4096 {
			return fmt.Errorf("asset input exceeds 4096 files")
		}
		raw, err := book.ReadAssetFile(path)
		if err != nil {
			broken = append(broken, brokenAsset{path, err})
			return nil
		}
		inputBytes += len(raw)
		if inputBytes > 64<<20 {
			return fmt.Errorf("asset input exceeds 64 MiB aggregate source bytes")
		}
		a, err := book.ParseAssetBytes(path, raw, scale)
		if err != nil {
			broken = append(broken, brokenAsset{path, err})
			return nil
		}
		rows := a.UsefulLifeMonths
		if len(a.Schedule) > 0 {
			rows = len(a.Schedule)
		} else if a.Method == book.AssetMethodExpensed {
			rows = 1
		}
		if rows > 100000-work {
			return fmt.Errorf("asset input exceeds 100000 aggregate schedule rows")
		}
		if _, err := asset.ComputeSchedule(a); err != nil {
			broken = append(broken, brokenAsset{path, err})
			return nil
		}
		work += rows
		out = append(out, a)
		return nil
	})
	if err != nil {
		return nil, nil, err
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
