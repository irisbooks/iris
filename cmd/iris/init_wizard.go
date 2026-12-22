package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/irisbooks/iris/book"
)

// runInitWizard drives an interactive, step-by-step book setup — the
// guided counterpart to the flag-driven `iris init <path>`. cmdInit routes
// here only when invoked bare on an interactive terminal, so scripts and
// CI never see a prompt. Every value it gathers feeds the same
// book.InitBook / book.InstallSample path the one-shot command uses; the
// wizard is purely a front-end for collecting InitOptions, so the two
// surfaces can't drift apart.
func runInitWizard(e *env) int {
	r := bufio.NewReader(e.In)

	fmt.Fprintln(e.Out, "Let's set up a new IrisBooks book.")
	fmt.Fprintln(e.Out, "Press Enter to accept the [default] shown for a step. Region has none.")
	fmt.Fprintln(e.Out)

	// 1. Name — required, like region below.
	name := promptLine(e, r, "Book name (e.g. Acme Design)", "")
	for strings.TrimSpace(name) == "" {
		fmt.Fprintln(e.Out, "  A name is required.")
		name = promptLine(e, r, "Book name (e.g. Acme Design)", "")
	}
	name = strings.TrimSpace(name)

	// 2. Region — required, with no default. It drives the currency and
	// language defaults, the chart and the selected packages.
	region := strings.ToUpper(promptChoice(e, r, "Region", []string{"JP", "US"}, ""))
	currency := strings.ToUpper(strings.TrimSpace(promptLine(e, r, "Currency (ISO 4217)", book.RegionCurrency(region))))
	preset := promptChoice(e, r, "Setup intent (independent of legal entity and tax status)", []string{"personal", "business"}, "business")

	// 3. Fiscal-year start — January unless the business says otherwise.
	fiscalStart := promptMonth(e, r, "Fiscal-year start month (1-12)", 1)

	// 3b. The fiscal year the book covers — a book is one year. Default is
	// the year holding today; someone catching up on last year's filing
	// names that year instead.
	fiscalYear := promptYear(e, r, "Fiscal year this book covers",
		book.FiscalYearForDate(book.Today(region), fiscalStart))

	// 4. Chart-of-accounts template — asked only where the region offers
	// more than one.
	chart := "general"
	if variants := book.ChartVariants(region); preset == "business" && len(variants) > 1 {
		chart = promptChoice(e, r, "Chart-of-accounts template", variants, "general")
	}

	// 5. Demo journals — opt-in.
	seedSample := false
	if preset == "business" {
		seedSample = promptYesNo(e, r, "Seed ~40 demo journals to explore the format?", false)
	}

	// 6. Path — loop until it's a writable, non-book location.
	suggested := suggestInitPath(name)
	var path string
	for {
		path = expandHome(strings.TrimSpace(promptLine(e, r, "Folder to create the book in", suggested)))
		if path == "" {
			fmt.Fprintln(e.Out, "  A path is required.")
			continue
		}
		if book.IsBook(path) {
			fmt.Fprintf(e.Out, "  %s is already an IrisBooks book — choose another path.\n", path)
			continue
		}
		if err := book.EnsureWritable(path); err != nil {
			fmt.Fprintf(e.Out, "  %v\n", err)
			continue
		}
		break
	}

	// 7. Review + confirm.
	fmt.Fprintln(e.Out)
	fmt.Fprintln(e.Out, "Review:")
	fmt.Fprintf(e.Out, "  Name:         %s\n", name)
	fmt.Fprintf(e.Out, "  Region:       %s\n", region)
	fmt.Fprintf(e.Out, "  Currency:     %s\n", currency)
	fmt.Fprintf(e.Out, "  Fiscal start: month %d\n", fiscalStart)
	fmt.Fprintf(e.Out, "  Chart:        %s\n", chart)
	fmt.Fprintf(e.Out, "  Demo journals:%s\n", " "+yesNo(seedSample))
	fmt.Fprintf(e.Out, "  Path:         %s\n", path)
	fmt.Fprintln(e.Out)
	if !promptYesNo(e, r, "Create this book?", true) {
		fmt.Fprintln(e.Out, "Cancelled — nothing was written.")
		return 0
	}

	cfg, err := initLocalBook(book.InitOptions{
		Path:             path,
		Name:             name,
		Region:           region,
		Currency:         currency,
		Preset:           preset,
		FiscalStartMonth: fiscalStart,
		FiscalYear:       fiscalYear,
		ChartVariant:     chart,
	}, seedSample)
	if err != nil {
		fmt.Fprintf(e.Err, "iris init: %v\n", err)
		return 1
	}

	printInitResult(e, path, cfg)
	return 0
}

// printInitResult prints the post-init summary, next steps, and the two
// escape hatches (delete-and-restart, create-manually) shared by the
// guided wizard and the one-shot `iris init`. linked is true when the
// caller pre-linked a server book id via --book-id (the wizard never does).
func printInitResult(e *env, path string, cfg book.Config) {
	// `.iris/local-id` is the underlying local handle, surfaced separately
	// so the user can grep for it later (e.g. the matching sync queue dir).
	localID, _ := book.EnsureLocalID(path)

	fmt.Fprintf(e.Out, "\nInitialized IrisBooks book at %s\n", path)
	fmt.Fprintf(e.Out, "  Local ID:     %s\n", localID)
	fmt.Fprintf(e.Out, "  Book ID:      —  (assigned when you put the book online with `iris api books new`)\n")
	fmt.Fprintf(e.Out, "  Name:         %s\n", cfg.Name)
	fmt.Fprintf(e.Out, "  Region:       %s\n", cfg.Region)
	fmt.Fprintf(e.Out, "  Language:     %s\n", cfg.Language)
	if origin, ok := cfg.Extra["creation"].(map[string]any); ok {
		fmt.Fprintf(e.Out, "  Setup intent: %v (preset %v)\n", origin["preset"], origin["version"])
	}
	fmt.Fprintf(e.Out, "  Currency:     %s\n", cfg.Currency)
	fmt.Fprintf(e.Out, "  Fiscal start: month %d\n", cfg.FiscalStartMonth)
	if cfg.FiscalYear != 0 {
		start, end := book.FiscalYearRange(cfg.FiscalYear, cfg.FiscalStartMonth)
		fmt.Fprintf(e.Out, "  Fiscal year:  FY%d (%s .. %s)\n", cfg.FiscalYear, start.Format("2006-01-02"), end.AddDate(0, 0, -1).Format("2006-01-02"))
	}
	printSetupHints(e.Out, loadSetupHints(path, cfg))
	if _, commands := regionPackages(path, cfg); len(commands) > 0 {
		fmt.Fprintf(e.Out, "\nPackages for %s business books aren't included in iris. To add them (downloads and verifies them):\n", cfg.Region)
		for _, command := range commands {
			fmt.Fprintf(e.Out, "  %s\n", command)
		}
		fmt.Fprintf(e.Out, "  Or add them on the Packages screen in iris view.\n")
	}

	fmt.Fprintf(e.Out, "\nNext steps:\n")
	fmt.Fprintf(e.Out, "  cd %s\n", path)
	fmt.Fprintf(e.Out, "  Review the fiscal year, currency and accounts in config/.\n")
	fmt.Fprintf(e.Out, "  iris onboard    connect your AI assistant\n")
	fmt.Fprintf(e.Out, "  iris validate   check the book after each change\n")

	fmt.Fprintf(e.Out, "\nChanged your mind?\n")
	fmt.Fprintf(e.Out, "  • Delete & restart — a book is just a folder:\n")
	fmt.Fprintf(e.Out, "      rm -rf %s && iris init\n", path)
	fmt.Fprintf(e.Out, "  • Create manually — skip the wizard with flags:\n")
	fmt.Fprintf(e.Out, "      iris init <path> --name … --region … --chart … [--sample]\n")
	fmt.Fprintf(e.Out, "      (run 'iris init --help' for all options)\n")
}

// --- prompt helpers (file-local; no external dependency) ---

func promptLine(e *env, r *bufio.Reader, label, def string) string {
	if def != "" {
		fmt.Fprintf(e.Out, "%s [%s]: ", label, def)
	} else {
		fmt.Fprintf(e.Out, "%s: ", label)
	}
	line, _ := r.ReadString('\n')
	line = strings.TrimRight(line, "\r\n")
	if strings.TrimSpace(line) == "" {
		return def
	}
	return line
}

// promptChoice asks until one of choices is given. An empty def makes the
// choice required: Enter alone asks again.
func promptChoice(e *env, r *bufio.Reader, label string, choices []string, def string) string {
	for {
		if def == "" {
			fmt.Fprintf(e.Out, "%s (%s): ", label, strings.Join(choices, "/"))
		} else {
			fmt.Fprintf(e.Out, "%s (%s) [%s]: ", label, strings.Join(choices, "/"), def)
		}
		line, err := r.ReadString('\n')
		line = strings.TrimSpace(line)
		if line == "" && def != "" {
			return def
		}
		if line == "" && err != nil {
			return ""
		}
		for _, c := range choices {
			if strings.EqualFold(line, c) {
				return c
			}
		}
		fmt.Fprintf(e.Out, "  Please choose one of: %s\n", strings.Join(choices, ", "))
	}
}

func promptMonth(e *env, r *bufio.Reader, label string, def int) int {
	for {
		n, err := strconv.Atoi(strings.TrimSpace(promptLine(e, r, label, strconv.Itoa(def))))
		if err == nil && n >= 1 && n <= 12 {
			return n
		}
		fmt.Fprintln(e.Out, "  Enter a month from 1 to 12.")
	}
}

func promptYear(e *env, r *bufio.Reader, label string, def int) int {
	for {
		n, err := strconv.Atoi(strings.TrimSpace(promptLine(e, r, label, strconv.Itoa(def))))
		if err == nil && n >= 1900 && n <= 9999 {
			return n
		}
		fmt.Fprintln(e.Out, "  Enter a four-digit year, e.g. 2026.")
	}
}

func promptYesNo(e *env, r *bufio.Reader, label string, def bool) bool {
	hint := "y/N"
	if def {
		hint = "Y/n"
	}
	for {
		fmt.Fprintf(e.Out, "%s [%s]: ", label, hint)
		line, _ := r.ReadString('\n')
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "":
			return def
		case "y", "yes":
			return true
		case "n", "no":
			return false
		}
		fmt.Fprintln(e.Out, "  Please answer y or n.")
	}
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// suggestInitPath proposes ~/Documents/IrisBooks/<slug>, walking <slug>-2,
// <slug>-3, … past any existing folder. The iris view page suggests the same
// place, so a book lands beside the others whichever way it was made.
func suggestInitPath(name string) string {
	parent, err := defaultBooksParent()
	if err != nil {
		return ""
	}
	return suggestBookFolder(parent, name)
}

// slugForBookName makes a folder name from a book's name: letters, digits and
// combining marks from any script, lowercased, with spaces and underscores as
// single hyphens; everything else is dropped. Marks stay so a name typed in
// decomposed form (NFD) keeps its accents and voicing marks. The result is kept
// to slugMaxRunes so a long name in a three-byte script stays inside a file
// system's 255-byte limit, with room for a "-2" suffix. Empty yields "book".
func slugForBookName(name string) string {
	var out []rune
	hyphen := false
	for _, r := range name {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r):
			out = append(out, unicode.ToLower(r))
			hyphen = false
		case r == '-' || r == '_' || unicode.IsSpace(r):
			if len(out) > 0 && !hyphen {
				out = append(out, '-')
				hyphen = true
			}
		}
		if len(out) >= slugMaxRunes {
			break
		}
	}
	slug := strings.Trim(string(out), "-")
	if slug == "" {
		return "book"
	}
	return slug
}

const slugMaxRunes = 60

// expandHome resolves a leading ~ (or ~/) the user typed at the prompt.
// The shell would normally do this, but wizard input bypasses the shell.
func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}
