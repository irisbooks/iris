package main

import (
	"flag"
	"fmt"
	"io"
	"path/filepath"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/export"
)

// cmdExportAssets is the `iris export assets` entry point — invoked by
// cmd_export.go's dispatcher when args[0] == "assets". Writes a single
// CSV with one row per asset: name, acquired, method, life, cost,
// salvage, opening_nbv, period_dep, closing_nbv, accumulated, disposal_*,
// and the three chart-account paths.
//
// Opening, closing and period figures cover the book's fiscal year
// (respecting book.fiscal_start_month).
func cmdExportAssets(e *env, args []string) int {
	fs := flag.NewFlagSet("iris export assets", flag.ContinueOnError)
	out := fs.String("out", "", "Output CSV path (default: ./<book-id>-assets-<YYYY-MM-DD>.csv)")
	asJSON := addJSONFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: iris export assets [flags] [book-path]")
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "Writes a per-asset depreciation schedule CSV (UTF-8 with BOM) for the book's")
		fmt.Fprintln(fs.Output(), "fiscal year.")
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "Flags:")
		fs.PrintDefaults()
	}
	if err := parseBookFlags(e, fs, args, 0); err != nil {
		return flagExitCode(err)
	}
	if fs.NArg() > 1 {
		fs.Usage()
		return 2
	}
	arg := ""
	if fs.NArg() == 1 {
		arg = fs.Arg(0)
	}
	bookPath, rc := resolveBookPath("iris export assets", arg, e.Err)
	if rc != 0 {
		return rc
	}
	cfg, err := book.ParseConfigFile(filepath.Join(bookPath, book.FileBook))
	if err != nil {
		return failed(e, "iris export assets", fmt.Errorf("load book: %w", err))
	}
	book.PrintArchiveBanner(exportBannerOutput(e, *asJSON), cfg)
	assets, err := loadAllAssets(bookPath)
	if err != nil {
		return failed(e, "iris export assets", fmt.Errorf("load assets: %w", err))
	}

	if *out == "" {
		if *out, err = defaultExportPath(cfg, "assets", book.Today(cfg.Region), ".csv"); err != nil {
			return failed(e, "iris export assets", err)
		}
	}

	_, fyStart, fyEnd := bookYearRange(cfg)

	if err := writeExport(bookPath, *out, func(f io.Writer) error {
		return export.WriteAssets(f, assets, fyStart, fyEnd, cfg.Scale)
	}); err != nil {
		return failed(e, "iris export assets", fmt.Errorf("write: %w", err))
	}

	if *asJSON {
		return emitJSON(e, exportAssetsJSON{Files: []string{exportPathJSON(bookPath, *out)}, AssetCount: len(assets)})
	}
	fmt.Fprintf(e.Out, "Wrote %s (%d asset(s))\n", *out, len(assets))
	return 0
}

// exportAssetsJSON is `iris export assets --json`: the CSV written (a path as
// exportPathJSON names it) and how many assets it lists.
type exportAssetsJSON struct {
	Files      []string `json:"files"`
	AssetCount int      `json:"assetCount"`
}
