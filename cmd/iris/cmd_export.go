package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/export"
)

// exportSubcommands are the named exports. Anything else is the default
// form: journals, trial balance and ledgers (`iris export ./book`).
var exportSubcommands = []cmd{{name: "assets", run: cmdExportAssets}}

func cmdExport(e *env, args []string) int {
	if len(args) > 0 {
		if sub := findSubcommand(exportSubcommands, args[0]); sub != nil {
			return sub.run(e, args[1:])
		}
	}
	fs := flag.NewFlagSet("iris export", flag.ContinueOnError)
	out := fs.String("out", "", "Output directory (default: ./<book-id>-export-<YYYY-MM-DD>/)")
	asOfStr := fs.String("as-of", "", "Last day to export (YYYY-MM-DD). Default: today, or the book's fiscal-year boundary when today is outside it.")
	asJSON := addJSONFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: iris export [flags] [book-path]")
		fmt.Fprintln(fs.Output(), "       iris export assets [flags] [book-path]")
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "Default form writes journals.csv, trial-balance.csv, and one")
		fmt.Fprintln(fs.Output(), "ledger-<account>.csv per account with activity, for the book's fiscal year")
		fmt.Fprintln(fs.Output(), "up to --as-of: the same dates the reports cover.")
		fmt.Fprintln(fs.Output(), "`iris export assets` writes a per-asset depreciation schedule CSV.")
		fmt.Fprintln(fs.Output(), "All files are UTF-8 with BOM, so Excel opens non-ASCII text (e.g. Japanese) correctly.")
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "Flags (default form):")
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
	bookPath, rc := resolveBookPath("iris export", arg, e.Err)
	if rc != 0 {
		return rc
	}

	if !book.IsBook(bookPath) {
		fmt.Fprintf(e.Err, "iris export: %v\n", &book.NotBookError{Path: bookPath})
		return 1
	}

	cfg, err := book.ParseConfigFile(filepath.Join(bookPath, book.FileBook))
	if err != nil {
		fmt.Fprintf(e.Err, "iris export: load book: %v\n", err)
		return 1
	}
	book.PrintArchiveBanner(exportBannerOutput(e, *asJSON), cfg)
	// Read before anything is written: a chart that can't be read stops
	// the export, as it stops the reports, rather than writing a trial
	// balance classified by path prefix.
	accounts, err := loadChartAccounts(bookPath)
	if err != nil {
		fmt.Fprintf(e.Err, "iris export: %v\n", err)
		return 1
	}

	today := book.Today(cfg.Region)
	if *out == "" {
		*out = fmt.Sprintf("./%s-export-%s", cfg.BookID, today.Format("2006-01-02"))
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintf(e.Err, "iris export: create out dir: %v\n", err)
		return 1
	}

	// The window every report lens covers by default: the book's fiscal
	// year up to today, or the whole year once it is over.
	window := defaultWindow(cfg.FiscalYear, cfg.FiscalStartMonth, today)
	var asOf time.Time
	if *asOfStr != "" {
		t, err := time.Parse("2006-01-02", *asOfStr)
		if err != nil {
			fmt.Fprintf(e.Err, "iris export: invalid --as-of date %q\n", *asOfStr)
			return 1
		}
		asOf = t
	}
	asOf = window.AsOf(asOf)

	journals, err := loadAllJournals(bookPath)
	if err != nil {
		fmt.Fprintf(e.Err, "iris export: load journals: %v\n", err)
		return 1
	}
	// journals.csv + ledgers document the window; the trial balance always
	// sees the whole book so it states BALANCES as of the cutoff — the
	// book's opening-balances entry included.
	all := journals
	journals = journalsBetween(journals, window.From, asOf)

	// journals.csv
	jPath := filepath.Join(*out, "journals.csv")
	if err := writeFile(jPath, func(f *os.File) error {
		return export.WriteJournals(f, journals, cfg.Scale)
	}); err != nil {
		fmt.Fprintf(e.Err, "iris export: journals.csv: %v\n", err)
		return 1
	}

	// trial-balance.csv
	tbPath := filepath.Join(*out, "trial-balance.csv")
	if err := writeFile(tbPath, func(f *os.File) error {
		return export.WriteTrialBalance(f, all, accounts, asOf, cfg.Scale)
	}); err != nil {
		fmt.Fprintf(e.Err, "iris export: trial-balance.csv: %v\n", err)
		return 1
	}

	// per-account ledger-<slug>.csv
	ledgerFiles, err := export.WriteAllLedgers(*out, journals, asOf, cfg.Language, cfg.Scale)
	if err != nil {
		fmt.Fprintf(e.Err, "iris export: ledgers: %v\n", err)
		return 1
	}

	if *asJSON {
		result := exportResultJSON{OutDir: exportPathJSON(bookPath, *out), Files: []string{}, JournalCount: len(journals)}
		for _, name := range append([]string{"journals.csv", "trial-balance.csv"}, ledgerFiles...) {
			result.Files = append(result.Files, exportPathJSON(bookPath, filepath.Join(*out, name)))
		}
		result.From = window.From.Format("2006-01-02")
		result.AsOf = asOf.Format("2006-01-02")
		return emitJSON(e, result)
	}
	fmt.Fprintf(e.Out, "Exported to %s\n", *out)
	fmt.Fprintf(e.Out, "  journals.csv       (%d entries, %s to %s)\n", len(journals), window.From.Format("2006-01-02"), asOf.Format("2006-01-02"))
	fmt.Fprintf(e.Out, "  trial-balance.csv  (as of %s)\n", asOf.Format("2006-01-02"))
	for _, name := range ledgerFiles {
		fmt.Fprintf(e.Out, "  %s\n", name)
	}
	return 0
}

// exportResultJSON is `iris export --json`. Paths are book-relative with
// forward slashes when they lie inside the book, absolute otherwise. The
// journals and ledgers cover From to AsOf, the trial balance's cutoff.
type exportResultJSON struct {
	OutDir       string   `json:"outDir"`
	Files        []string `json:"files"`
	JournalCount int      `json:"journalCount"`
	From         string   `json:"from"`
	AsOf         string   `json:"asOf"`
}

// exportBannerOutput keeps stdout for the one JSON document under --json.
func exportBannerOutput(e *env, asJSON bool) io.Writer {
	if asJSON {
		return e.Err
	}
	return e.Out
}

// exportPathJSON names an exported path for --json: book-relative with
// forward slashes inside the book, else absolute. Symlinks in the existing
// part are resolved on both sides, so a book reached through one (macOS
// /var → /private/var) still compares as containing its own export.
func exportPathJSON(bookPath, target string) string {
	resolve := func(p string) string {
		abs, err := filepath.Abs(p)
		if err != nil {
			return p
		}
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			return real
		}
		return abs
	}
	abs := resolve(target)
	rel, err := filepath.Rel(resolve(bookPath), abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return abs
	}
	return filepath.ToSlash(rel)
}

// writeFile opens path for writing, invokes fn, closes, and returns any
// error. Ensures file is closed on error.
func writeFile(path string, fn func(*os.File) error) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := fn(f); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// journalsBetween returns the journals dated from from to to, inclusive.
func journalsBetween(journals []book.Journal, from, to time.Time) []book.Journal {
	var out []book.Journal
	for _, j := range journals {
		// j.Date.Time is UTC midnight; safe to compare directly.
		if !j.Date.IsZero() && !j.Date.Time.Before(from) && !j.Date.Time.After(to) {
			out = append(out, j)
		}
	}
	return out
}

// filterByFiscalYear returns journals whose Date falls in FY{year}
// for the given startMonth (1-12). Mirrors book.FiscalYearRange's
// "begins-in" convention.
func filterByFiscalYear(journals []book.Journal, year int, startMonth int) []book.Journal {
	fyStart, fyEnd := book.FiscalYearRange(year, startMonth)
	var out []book.Journal
	for _, j := range journals {
		if j.Date.IsZero() {
			continue
		}
		// j.Date.Time is UTC midnight; safe to compare directly.
		if !j.Date.Time.Before(fyStart) && j.Date.Time.Before(fyEnd) {
			out = append(out, j)
		}
	}
	return out
}
