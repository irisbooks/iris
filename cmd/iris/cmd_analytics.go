package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/irisbooks/iris/analytics"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/clock"
)

func cmdAnalytics(e *env, args []string) int {
	return dispatch(e, "iris analytics", analyticsSubcommands, args, printAnalyticsUsage)
}

var analyticsSubcommands = []cmd{{name: "export", run: cmdAnalyticsExport}}

func printAnalyticsUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: iris analytics export [flags] [FOLDER ...]\nExport local portfolio facts to a DuckDB file. Reads local files and prices; no network.\nRun 'iris analytics export -h' for flags.")
}

func cmdAnalyticsExport(e *env, args []string) int {
	fs := flag.NewFlagSet("iris analytics export", flag.ContinueOnError)
	parent := fs.String("books-dir", "", "Parent folder containing annual books")
	output := fs.String("out", "", "New DuckDB output file; existing files are never overwritten")
	currency := fs.String("currency", "", "Reporting currency, required for mixed book currencies")
	executable := fs.String("duckdb", "duckdb", "Native DuckDB executable")
	asJSON := addJSONFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: iris analytics export --books-dir PARENT --out portfolio.duckdb [--currency CUR] [--duckdb EXECUTABLE] [--json]\nOr provide explicit book folders instead of --books-dir. Reads local files and prices; no network.")
	}
	if err := parseFlags(e, fs, args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	fail := func(err error) int { return failed(e, "iris analytics export", err) }
	paths := fs.Args()
	if *output == "" || (*parent == "") == (len(paths) == 0) {
		return fail(usagef("provide --out and either --books-dir or explicit folders"))
	}
	if *parent != "" {
		entries, err := os.ReadDir(*parent)
		if err != nil {
			return fail(err)
		}
		for _, dirent := range entries {
			path := filepath.Join(*parent, dirent.Name())
			if dirent.IsDir() && book.IsBook(path) {
				paths = append(paths, path)
			}
		}
	}
	if len(paths) == 0 {
		return fail(usagef("no books found"))
	}
	settings, err := effectiveSettings(*parent)
	if err != nil {
		return fail(err)
	}
	in := analytics.Input{Currency: strings.ToUpper(strings.TrimSpace(*currency)), GeneratedAt: clock.Now()}
	if in.Currency == "" {
		in.Currency = settings.ReportingCurrency
	}
	for _, path := range paths {
		b, err := analytics.ReadBook(path)
		if err != nil {
			return fail(readBookError(path, err))
		}
		in.Books = append(in.Books, b)
	}
	if in.Currency == "" {
		in.Currency = in.Books[0].Config.Currency
		in.Scale = in.Books[0].Config.Scale
		for _, b := range in.Books {
			if b.Config.Currency != in.Currency || b.Config.Scale != in.Scale {
				return fail(usagef("mixed book currencies/scales require --currency"))
			}
		}
	} else {
		var ok bool
		in.Scale, ok = book.DefaultScale(in.Currency)
		if !ok {
			return fail(usagef("unknown reporting currency %s", in.Currency))
		}
	}
	prices, conflicts, err := reportPricesFor(*parent)
	if err != nil {
		return fail(err)
	}
	if len(conflicts) > 0 {
		return fail(fmt.Errorf("settle the price conflicts in iris view (Settings → Price history) before exporting analytics"))
	}
	for _, p := range prices {
		in.Prices = append(in.Prices, analytics.Price{Unit: p.Unit, Currency: p.Currency, Date: p.Date, Price: p.Price, Source: p.Source})
	}
	data, err := analytics.Compile(in)
	if err != nil {
		return fail(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err = analytics.Export(ctx, *executable, *output, data); err != nil {
		return fail(err)
	}
	afterYear := 0
	for _, b := range in.Books {
		for _, j := range b.Journals {
			if j.Status == book.StatusPosted && analytics.AfterYear(b.Config, j) {
				afterYear++
			}
		}
	}
	return emitOutput(e, struct {
		Path           string `json:"path"`
		SchemaVersion  int    `json:"schemaVersion"`
		Books          int    `json:"books"`
		Positions      int    `json:"positions"`
		CoverageIssues int    `json:"coverageIssues"`
		// EntriesAfterYear counts the posted entries left out because they
		// are dated after their book's fiscal year.
		EntriesAfterYear int       `json:"entriesAfterYear,omitzero"`
		Currency         string    `json:"currency"`
		GeneratedAt      time.Time `json:"generatedAt"`
	}{*output, analytics.SchemaVersion, len(data.Sources), len(data.States), len(data.Coverage), afterYear, in.Currency, in.GeneratedAt}, nil, *asJSON, textOptions{})
}
