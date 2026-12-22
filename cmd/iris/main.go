//go:build !js

// Command iris is the IrisBooks book CLI.
//
// Local bookkeeping operates on plain files. Commands are grouped by purpose;
// sync, clone, reopen and linked lifecycle operations can also contact the cloud.
// Explicit server administration lives under `iris api` and uses cloud book IDs.
//
// Compliance is anchored by the durable correction/deletion history the
// server keeps (`iris api history`); `iris seal` closes a fiscal year so
// late edits are flagged in that audit trail.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/irisbooks/iris/clock"
)

const (
	groupBook       = "Books and fiscal years"
	groupAccounting = "Bookkeeping and accounting rules"
	groupReports    = "Reports and evidence"
	groupSync       = "Sync and recovery"
	groupPortfolio  = "Portfolio and prices"
	groupAgent      = "AI assistant integration"
	groupAPI        = "Cloud administration"
	groupTools      = "Installation and reference"
	// groupUnlisted runs but stays out of help: a feature not yet shipped
	// (accounting views), or one kept only for clients set up before
	// (`iris mcp serve`; `iris onboard` removes those registrations).
	groupUnlisted = "unlisted"
)

var commands = []cmd{
	{"init", "Create a local book (offline)", cmdInit, groupBook, nil},
	{"clone", "Download a cloud book to a local folder (network)", nil, groupBook, nil},
	{"status", "What the book is and what can be done in it: packages and tasks; --task, --record, --packages go deeper (offline)", cmdStatus, groupBook, nil},
	{"yearend", "Create next year's book and carry opening balances (offline)", cmdYearend, groupBook, nil},
	{"seal", "Close the linked cloud book's fiscal year; --dry-run previews (network)", nil, groupBook, nil},
	{"reopen", "Unlock the linked cloud book's sealed fiscal year for amendments (network)", nil, groupBook, nil},
	{"validate", "Check book structure, entries and accounting rules (offline)", cmdValidate, groupAccounting, nil},
	{"journal", "Complete missing journal amounts, draft or posted: journal complete (offline)", cmdJournal, groupAccounting, journalSubcommands},
	{"reconcile", "Check recorded balances against evidence-backed observations (offline)", cmdReconcile, groupAccounting, nil},
	{"asset", "Calculate fixed-asset schedules and depreciation drafts; --apply writes drafts (offline)", cmdAsset, groupAccounting, assetSubcommands},
	{"overlay", "Manage the book's packages: install, select, guides, recipes and tests; install, fetch and upgrade may download", cmdOverlay, groupAccounting, overlaySubcommands},
	{"view", "Open books in a window to read reports and post or edit drafts (offline)", nil, groupReports, nil},
	{"report", "Trial balance, profit and loss, balance sheet, monthly trend, cash flow, ledger and grouped totals (offline)", cmdReport, groupReports, reportSubcommands},
	{"export", "Write journals, balances, ledgers or fixed assets as CSV (offline)", cmdExport, groupReports, exportSubcommands},
	{"hash", "Calculate a book file's canonical hash (offline)", cmdHash, groupReports, nil},
	{"sync", "Push and pull one whole-book pass (network)", nil, groupSync, nil},
	{"diff", "Inspect pending local changes since the last sync (offline)", nil, groupSync, nil},
	{"networth", "Value local books: current, history and movers (offline)", cmdNetworth, groupPortfolio, networthSubcommands},
	{"price", "Record and list local unit prices (offline)", cmdPrice, groupPortfolio, priceSubcommands},
	{"analytics", "Export local portfolio facts to DuckDB (offline)", cmdAnalytics, groupPortfolio, analyticsSubcommands},
	{"onboard", "Ready this machine's AI assistant for a book: guides, Claude Code skill, optional PATH install (offline)", cmdOnboard, groupAgent, nil},
	{"offboard", "Remove the Claude Code skill and any MCP registration for this book (offline)", cmdOffboard, groupAgent, nil},
	{"mcp", "Serve book tools over MCP to a client an earlier iris onboard registered", nil, groupUnlisted, nil},
	{"api", "Manage cloud accounts, books, access and inbox; read cloud reports and history (network)", nil, groupAPI, nil},
	{"docs", "Read bundled English reference topics and sections (offline)", cmdDocs, groupTools, nil},
	{"update", "Check or install a signed release (network)", cmdUpdate, groupTools, nil},
	{"uninstall", "Preview and confirm removal of binaries and machine configuration (offline)", cmdUninstall, groupTools, nil},
}

func main() {
	os.Exit(realMain(stdio(), os.Args[1:]))
}

func realMain(e *env, args []string) int {
	out, errOut := &inertWriter{w: e.Out}, &inertWriter{w: e.Err}
	defer out.flush()
	defer errOut.flush()
	return runCommand(&env{In: e.In, Out: out, Err: errOut}, args)
}

// runCommand runs the command args name. Only realMain calls it: what it
// prints is not yet safe for a terminal.
func runCommand(e *env, args []string) int {
	if err := clock.Check(); err != nil {
		return failed(e, "iris", usageError{err})
	}
	if len(args) == 0 {
		printUsage(e.Err)
		return 2
	}

	if req, ok := parseHelpRequest(args); ok {
		return runHelpRequest(e, req)
	}
	if rest, ok := versionArgs(args); ok {
		return runVersion(e, rest, true)
	}
	if args[0] == "version" {
		// Every installed `iris update` checks a download by running
		// `<new> version` and comparing stdout with "iris <version>", so
		// this answers on stdout as before, without the edition; the hint
		// goes to stderr.
		fmt.Fprintln(e.Err, "iris: Did you mean `iris --version`?")
		return runVersion(e, args[1:], false)
	}
	switch args[0] {
	case "-h", "--help":
		printUsage(e.Out)
		return 0
	}

	for _, c := range commands {
		if c.name == args[0] {
			if c.run == nil {
				return onlineOnly(e, c.name)
			}
			return c.run(e, args[1:])
		}
	}
	if hint := commandHint(args[0]); hint != "" {
		return failed(e, "iris", usagef("unknown command %q. %s Run 'iris -h' for commands.", args[0], hint))
	}
	fmt.Fprintf(e.Err, "iris: unknown command %q\n\n", args[0])
	printUsage(e.Err)
	return 2
}

// versionSpellings are the short forms people try for `iris --version`.
var versionSpellings = map[string]bool{"-v": true, "-V": true}

// versionArgs reports whether args are `iris --version` with flags only, in
// any order, and returns them without --version.
func versionArgs(args []string) ([]string, bool) {
	if !strings.HasPrefix(args[0], "-") {
		return nil, false
	}
	var rest []string
	found := false
	for _, arg := range args {
		if arg == "--version" || arg == "-version" {
			found = true
			continue
		}
		rest = append(rest, arg)
	}
	return rest, found
}

// commandHint names the command an unknown name most likely meant: a version
// flag, an `iris api` subcommand typed at the top level, or a near typo. A
// removed command gets no pointer to where its work went: it is unknown, as if
// it had never existed.
func commandHint(name string) string {
	if versionSpellings[name] {
		return "Did you mean `iris --version`?"
	}
	if api := findSubcommand(commands, "api"); api != nil && findSubcommand(api.subcommands, name) != nil {
		return "Use `iris api " + name + "`."
	}
	if best := nearestName(name, subcommandNames(commands)); best != "" {
		return "Did you mean `iris " + best + "`?"
	}
	return ""
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "iris — IrisBooks book CLI")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Usage: iris <command> [flags] [args]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Everyday loop: iris docs cli-and-llm --section the-everyday-loop")
	fmt.Fprintln(w, "Every command's help in one read: iris --help --full; add --json for flags as data")
	fmt.Fprintln(w, "")
	for _, group := range []string{groupBook, groupAccounting, groupReports, groupSync, groupPortfolio, groupAgent, groupAPI, groupTools} {
		var lines []string
		for _, c := range commands {
			if c.group == group && c.run != nil {
				lines = append(lines, fmt.Sprintf("  %-13s %s", c.name, c.summary))
			}
		}
		if len(lines) == 0 {
			continue
		}
		fmt.Fprintln(w, group+":")
		for _, line := range lines {
			fmt.Fprintln(w, line)
		}
		fmt.Fprintln(w)
	}
	root := rootFlags()
	fmt.Fprintln(w, "Flags:")
	root.SetOutput(longFlagWriter{w})
	root.PrintDefaults()
	if helpFlagRecorder != nil {
		helpFlagRecorder(root)
	}
	fmt.Fprintln(w)
	if findSubcommand(commands, "api") != nil {
		fmt.Fprintln(w, "Local book folders use --book-path PATH; cloud book IDs use --book-id ID.")
	} else {
		fmt.Fprintln(w, "Local book folders use --book-path PATH.")
	}
	fmt.Fprintln(w, "Run 'iris <command> -h' for command-specific flags.")
	fmt.Fprintln(w, "Results print as text; most commands accept --json for the same result as JSON.")
	if findSubcommand(commands, "api") != nil {
		fmt.Fprintln(w, "Run 'iris api -h' to list cloud subcommands.")
	}
}

// rootFlags are the flags iris takes without a command; `iris --help` lists
// them and `--help --json` reports them for the root page.
func rootFlags() *flag.FlagSet {
	fs := flag.NewFlagSet("iris", flag.ContinueOnError)
	fs.Bool("version", false, "Print the running iris version and edition; add --json for {\"version\": …, \"edition\": …}")
	return fs
}
