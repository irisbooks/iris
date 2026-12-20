package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/irisbooks/iris/book"
)

func cmdInit(args []string) int {
	// Bare `iris init` on an interactive terminal launches the guided
	// wizard. Any args (a path or flags) or a non-terminal stdin (pipes,
	// file redirects, CI) fall through to the one-shot, scriptable path
	// below unchanged.
	if len(args) == 0 && stdinIsTerminal() {
		return runInitWizard()
	}

	fs := flag.NewFlagSet("iris init", flag.ContinueOnError)

	// User-facing flags. Region has no default; currency follows it.
	name := fs.String("name", "", "Book display name (e.g. 'Acme Design')")
	region := fs.String("region", "", "Region (ISO 3166-1 alpha-2), required: JP | US")
	language := fs.String("language", "", "Language (ISO 639-1); defaults to region's primary language")
	chart := fs.String("chart", "general", "Starter-chart variant, where the region offers several (general | it | food)")
	preset := fs.String("preset", "business", "Setup intent: personal (household chart) | business; does not establish legal entity or tax status")
	sample := fs.Bool("sample", false, "Seed ~40 realistic demo journals (for exploring the format)")

	// Advanced flags (rarely needed; kept for automation). book_id starts
	// as the freshly-minted local id (lb_<26>): a book is born local, and
	// `iris api books new` gives it a cloud id.
	currency := fs.String("currency", "", "Currency (ISO 4217); defaults to the region's")
	fiscalStart := fs.Int("fiscal-start-month", 0, "(advanced) Fiscal-year start month 1-12; defaults to 1 (January)")
	fiscalYear := fs.Int("fiscal-year", 0, "(advanced) The fiscal year this book covers (YYYY); defaults to the one holding today")

	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: iris init [flags] <path>")
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "Creates a local book for one business and one fiscal year at <path>: its")
		fmt.Fprintln(fs.Output(), "config, a starter chart of accounts, folders and the AGENTS.md your assistant")
		fmt.Fprintln(fs.Output(), "reads. Offline: it never contacts the cloud, even when you are signed in.")
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "Flags:")
		fs.PrintDefaults()
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "Run 'iris init' with no arguments in a terminal for a guided setup.")
	}
	if err := parseFlags(fs, args); err != nil {
		return flagExitCode(err)
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	path := fs.Arg(0)
	if _, _, err := book.ResolveRegionCurrency(*region, *currency); err != nil {
		fmt.Fprintf(os.Stderr, "iris init: %v; pass --region (e.g. --region US)\n", err)
		return 2
	}
	if *sample && *preset == "personal" {
		fmt.Fprintln(os.Stderr, "iris init: demo journals use the business chart; omit --sample for personal setup")
		return 2
	}

	// Refuse to overwrite an existing archive directory. iris init
	// otherwise tolerates writing into an empty folder; an archive is
	// the one shape that must not be re-initialized — doing so would
	// silently strip the marker and convert a frozen FY into a live
	// book, breaking the audit trail. Amendments happen in the live book.
	if err := book.EnsureWritable(path); err != nil {
		fmt.Fprintf(os.Stderr, "iris init: %v\n", err)
		return 1
	}

	// Pin the region overlay embedded in this binary — the lockfile the
	// book's rules are evaluated against from now on.
	cfg, err := initLocalBook(book.InitOptions{
		Path:             path,
		Name:             *name,
		Region:           *region,
		Preset:           *preset,
		Language:         *language,
		FiscalStartMonth: *fiscalStart,
		FiscalYear:       *fiscalYear,
		Currency:         *currency,
		ChartVariant:     *chart,
	}, *sample)
	if err != nil {
		fmt.Fprintf(os.Stderr, "iris init: %v\n", err)
		return 1
	}

	// printInitResult surfaces the underlying local handle (.iris/local-id)
	// and the same next-steps / escape-hatch block the guided wizard prints.
	printInitResult(path, cfg)
	return 0
}
