package main

import (
	"flag"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/irisbooks/iris/accounting/yearend"
	"github.com/irisbooks/iris/book"
)

// yearendHelp is `iris yearend --help` above the flags. The online edition
// sets its own, which adds a linked book's cloud copy and a sealed next year.
var yearendHelp = `Usage: iris yearend [--to PATH] [--carry notes,raw] [--dry-run] [--json] [book-path]

Creates next year's book as a standalone copy: config, guides and policy
notes, assets still held, and an opening-balances journal from this year's
closing balances. Entries already dated in the new year move to the new book.

The next book covers the fiscal year after this one. Re-run with the same --to
after correcting this year, and the new book's opening entry is refreshed.`

// `iris yearend [<fy>]` ends a fiscal year. A book covers one business
// for one fiscal year, so the close creates the next year's book as a
// standalone copy: a new folder carrying the config, the guides and
// policy notes, the assets still held, and an opening-balances journal
// (期首残高 / 開始仕訳) computed from <fy>'s closing position. Entries
// already dated in the new year are moved over. When this book is linked
// to the cloud, the new book's cloud copy is created in the same run
// (access copied, inbound address moved) and both books are synced.
//
// Nothing links the two books afterwards. Re-running with the same --to
// refreshes the new book — its opening entry, new-year entries that
// appeared here since, held assets it lacks — which is how late
// corrections to <fy> reach the next year. The frozen-close rule holds:
// once the next year is sealed its opening entry is never rewritten; a
// mismatch is reported with the standard remedies.
//
//	exit 0 — done / already up to date / nothing to carry
//	exit 1 — frozen mismatch, refused move, or compute/write/cloud failure
//	exit 2 — usage / setup error
func cmdYearend(e *env, args []string) int {
	fs := flag.NewFlagSet("iris yearend", flag.ContinueOnError)
	to := fs.String("to", "", "Folder of the next year's book (default: beside this one, named after it and the new year)")
	carry := fs.String("carry", "", "Also carry, comma-separated: notes (all of notes/), raw (all of raw/)")
	local := fs.Bool("local", false, "Don't create or sync the cloud book, even when this book is linked")
	yes := fs.Bool("yes", false, "Create the cloud book without asking")
	dryRunHelp := "Preview the next book and opening balances without changing files"
	if yearendCloudCopy != nil {
		dryRunHelp += " or cloud state"
	} else {
		// Without a cloud copy they change nothing; still accepted, so a
		// script runs on either edition.
		unlistFlags(fs, "local", "yes")
	}
	dryRun := fs.Bool("dry-run", false, dryRunHelp)
	asJSON := addJSONFlag(fs)
	bookRoot := fs.String("book-path", "", "Local source book folder; alternative to the positional book path")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), yearendHelp)
		fmt.Fprintln(fs.Output(), "")
		fs.PrintDefaults()
	}
	if err := parseFlags(e, fs, args); err != nil {
		return flagExitCode(err)
	}
	arg, hint, ok := lifecycleBookArg("iris yearend", fs.Args())
	if !ok {
		return lifecycleUsageError(fs, hint)
	}
	if *bookRoot != "" {
		if arg != "" {
			fmt.Fprintln(e.Err, "iris yearend: choose --book-path or a positional book path")
			return 2
		}
		arg = *bookRoot
	}
	carryNotes, carryRaw, err := parseCarry(*carry)
	if err != nil {
		fmt.Fprintf(e.Err, "iris yearend: %v\n", err)
		return 2
	}
	bookPath, rc := resolveBookPath("iris yearend", arg, e.Err)
	if rc != 0 {
		return rc
	}
	if !book.IsBook(bookPath) {
		fmt.Fprintf(e.Err, "iris yearend: %v\n", &book.NotBookError{Path: bookPath})
		return 2
	}
	cfg, err := book.ParseConfigFile(filepath.Join(bookPath, book.FileBook))
	if err != nil {
		fmt.Fprintf(e.Err, "iris yearend: parse book.yaml: %v\n", err)
		return 2
	}
	if cfg.IsArchive() {
		fmt.Fprintf(e.Err, "iris yearend: %s is an archive (read-only); year-end runs on a live book.\n", bookPath)
		return 2
	}
	fy, err := bookFiscalYear(cfg)
	if err != nil {
		fmt.Fprintf(e.Err, "iris yearend: %v.\n", err)
		return 2
	}

	journals, chart, entry, ok, err := yearendClosing(bookPath, cfg, fy)
	if err != nil {
		fmt.Fprintf(e.Err, "iris yearend: %v\n", err)
		return 1
	}
	if !*dryRun {
		warnUnpostedDrafts(e, journals, book.FiscalYearLastDay(fy, cfg.StartMonth()))
	}
	opts := nextBookOptions{
		to:         *to,
		carryNotes: carryNotes,
		carryRaw:   carryRaw,
		local:      *local,
		yes:        *yes,
		dryRun:     *dryRun,
		json:       *asJSON,
	}
	return yearendNextBook(e, bookPath, cfg, journals, chart, fy, entry, ok, opts)
}

// yearendClosing reads what the year's close is worked out from: the book's
// journals, their paths relative to the book, its chart (nil for a
// chartless book), and the entry that opens the next year from this year's
// closing balances (false when nothing is posted). The chart is read once,
// here: one that can't be read stops the close, as it stops validate and
// the reports, instead of classifying every account by its path.
func yearendClosing(bookPath string, cfg book.Config, fy int) ([]book.Journal, *book.ChartOfAccounts, book.Journal, bool, error) {
	journals, err := loadAllJournals(bookPath)
	if err != nil {
		return nil, nil, book.Journal{}, false, err
	}
	relativizeJournalPaths(journals, bookPath)
	chart, err := loadChart(bookPath)
	if err != nil {
		return nil, nil, book.Journal{}, false, err
	}
	entry, ok, err := yearend.Close(cfg, chart, journals, fy)
	return journals, chart, entry, ok, err
}

// yearendRunResult is what a run prints with --json: the preview's plan,
// carried out, with status "done", plus the next year's cloud book when
// it has one.
type yearendRunResult struct {
	yearendPreview
	CloudBookID string `json:"cloudBookId,omitempty"`
}

func parseCarry(s string) (notes, raw bool, err error) {
	for _, part := range strings.Split(s, ",") {
		switch strings.TrimSpace(part) {
		case "":
		case "notes":
			notes = true
		case "raw":
			raw = true
		default:
			return false, false, fmt.Errorf("--carry takes notes and/or raw, got %q", part)
		}
	}
	return notes, raw, nil
}

func warnUnpostedDrafts(e *env, journals []book.Journal, asOf time.Time) {
	n := yearend.UnpostedDrafts(journals, asOf)
	if n > 0 {
		fmt.Fprintf(e.Err, "warning: %d draft journal(s) dated on or before the close — they are NOT carried. Post them (`status: posted`) first if they belong in the year.\n", n)
	}
}
