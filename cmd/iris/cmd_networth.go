package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/irisbooks/iris/accounting/networth"
	"github.com/irisbooks/iris/analytics"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/clock"
	"github.com/irisbooks/iris/internal/pricestore"
)

type localWorthBook struct {
	assets   []book.Asset
	path     string
	cfg      book.Config
	chart    book.ChartOfAccounts
	journals []book.Journal
	units    book.Units
}

func cmdNetworth(e *env, args []string) int {
	if len(args) > 0 {
		if sub := findSubcommand(networthSubcommands, args[0]); sub != nil {
			return sub.run(e, args[1:])
		}
	}
	return runNetworth(e, "current", args)
}

// networthSubcommands are the views besides the current value; all three
// share runNetworth's flags.
var networthSubcommands = []cmd{
	{name: "history", run: func(e *env, args []string) int { return runNetworth(e, "history", args) }},
	{name: "movers", run: func(e *env, args []string) int { return runNetworth(e, "movers", args) }},
}

func runNetworth(e *env, mode string, args []string) int {
	name := "iris networth"
	if mode != "current" {
		name += " " + mode
	}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	parent := fs.String("books-dir", "", "Parent folder; reads its immediate child books")
	currency := fs.String("currency", "", "Reporting currency; required when book currencies differ")
	asOf := fs.String("as-of", "", "YYYY-MM-DD; default today in the books' region")
	compare := fs.String("compare", "", "Prior date for movers; default prior month-end")
	months := fs.Int("months", 12, "History length, 1–600 months")
	asJSON := addJSONFlag(fs)
	fs.Usage = func() {
		out := fs.Output()
		switch mode {
		case "history":
			fmt.Fprintln(out, "Usage: iris networth history [--books-dir PARENT | FOLDER FOLDER ...] [--currency CUR] [--as-of YYYY-MM-DD] [--months N] [--json]")
			fmt.Fprintln(out, "")
			fmt.Fprintln(out, "Net worth at each month-end for the last --months months, up to --as-of.")
		case "movers":
			fmt.Fprintln(out, "Usage: iris networth movers [--books-dir PARENT | FOLDER FOLDER ...] [--currency CUR] [--as-of YYYY-MM-DD] [--compare YYYY-MM-DD] [--json]")
			fmt.Fprintln(out, "")
			fmt.Fprintln(out, "What changed net worth between --compare and --as-of, per account and unit,")
			fmt.Fprintln(out, "largest first, split into quantity and price effects.")
		default:
			fmt.Fprintln(out, "Usage: iris networth [history|movers] [--books-dir PARENT | FOLDER FOLDER ...] [--currency CUR] [--as-of YYYY-MM-DD] [--json]")
			fmt.Fprintln(out, "")
			fmt.Fprintln(out, "Net worth across several books as of --as-of. `iris networth history` gives")
			fmt.Fprintln(out, "month-end values; `iris networth movers` explains a change.")
		}
		fmt.Fprintln(out, "Reads posted local journals and the local price log, including unsynced edits.")
		fmt.Fprintln(out, "No network; no cloud book inclusion settings. Prints text; --json prints JSON.")
	}
	if err := parseFlags(e, fs, args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	fail := func(err error) int { return failed(e, "iris networth", err) }
	asOfDate, code := parseDateFlag(e, "iris networth", "--as-of", *asOf)
	if code != 0 {
		return code
	}
	compareDate, code := parseDateFlag(e, "iris networth", "--compare", *compare)
	if code != 0 {
		return code
	}
	if *months < 1 || *months > 600 {
		return fail(usagef("--months must be 1–600"))
	}
	paths := fs.Args()
	if (*parent == "") == (len(paths) == 0) {
		return fail(usagef("provide either --books-dir or an explicit list of book folders"))
	}
	if *parent != "" {
		entries, err := os.ReadDir(*parent)
		if err != nil {
			return fail(err)
		}
		for _, dirent := range entries {
			if dirent.IsDir() && book.IsBook(filepath.Join(*parent, dirent.Name())) {
				paths = append(paths, filepath.Join(*parent, dirent.Name()))
			}
		}
	}
	if len(paths) == 0 {
		return fail(usagef("no local books found"))
	}
	var books []localWorthBook
	seenPaths, seenIDs := map[string]bool{}, map[string]bool{}
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			return fail(err)
		}
		abs, err = filepath.EvalSymlinks(abs)
		if os.IsNotExist(err) {
			return fail(&book.NotBookError{Path: p})
		}
		if err != nil {
			return fail(err)
		}
		if seenPaths[abs] {
			return fail(usagef("duplicate book folder %s", p))
		}
		seenPaths[abs] = true
		captured, err := analytics.ReadBook(abs)
		if err != nil {
			return fail(readBookError(p, err))
		}
		cfg := captured.Config
		if cfg.FiscalYear == 0 {
			return fail(fmt.Errorf("%s: fiscal_year is required", p))
		}
		if cfg.BookID != "" && seenIDs[cfg.BookID] {
			return fail(usagef("duplicate book identity %s; select only one copy", cfg.BookID))
		}
		seenIDs[cfg.BookID] = true
		books = append(books, localWorthBook{path: abs, cfg: cfg, chart: captured.Chart, journals: captured.Journals, units: cfg.UnitTable(), assets: captured.Assets})
	}
	sort.Slice(books, func(i, j int) bool { return books[i].path < books[j].path })
	settings, err := effectiveSettings(*parent)
	if err != nil {
		return fail(err)
	}
	cur := strings.ToUpper(strings.TrimSpace(*currency))
	if cur == "" {
		cur = settings.ReportingCurrency
	}
	scale := 0
	if cur == "" {
		cur = books[0].cfg.Currency
		scale = books[0].cfg.Scale
		for _, b := range books {
			if b.cfg.Currency != cur || b.cfg.Scale != scale {
				return fail(usagef("mixed currencies/scales require --currency"))
			}
		}
	} else {
		var ok bool
		scale, ok = book.DefaultScale(cur)
		if !ok {
			return fail(usagef("unknown reporting currency %s", cur))
		}
	}
	regions := make([]string, 0, len(books))
	for _, b := range books {
		regions = append(regions, b.cfg.Region)
	}
	at := book.LatestTodayAt(clock.Now(), regions...)
	if *asOf != "" {
		at = asOfDate
	}
	observations, conflicts, err := reportPricesFor(*parent)
	if err != nil {
		return fail(err)
	}
	data, err := localAnalytics(books, observations, cur, scale)
	if err != nil {
		return fail(err)
	}
	// Every mode says which books it left out; history and movers have no
	// field for it, and a total that silently drops a book misleads.
	for _, u := range data.Unreadable {
		fmt.Fprintf(e.Err, "iris networth: %s couldn't be read, so it isn't counted: %s\n", u.BookID, u.Detail)
	}
	value := data.StatementAt
	switch mode {
	case "history":
		type point struct {
			Date           time.Time            `json:"date"`
			Total          int64                `json:"total" amount:"currency"`
			PriceConflicts []localPriceConflict `json:"priceConflicts,omitempty"`
		}
		points := []point{}
		end := time.Date(at.Year(), at.Month()+1, 0, 0, 0, 0, 0, time.UTC)
		for i := *months - 1; i >= 0; i-- {
			month := time.Date(end.Year(), end.Month()-time.Month(i)+1, 0, 0, 0, 0, 0, time.UTC)
			date := month
			if date.After(at) {
				date = at
			}
			if !data.KnownAt(date) {
				continue
			}
			statement := value(date)
			points = append(points, point{Date: date, Total: statement.Total, PriceConflicts: affectedPriceConflicts(statement, observations, conflicts)})
		}
		return emitOutput(e, struct {
			Currency      string  `json:"currency"`
			CurrencyScale int     `json:"currencyScale" amountscale:"currency"`
			Points        []point `json:"points"`
		}{cur, scale, points}, nil, *asJSON, textOptions{})
	case "movers":
		prior := time.Date(at.Year(), at.Month(), 0, 0, 0, 0, 0, time.UTC)
		if *compare != "" {
			prior = compareDate
		}
		current, previous := value(at), value(prior)
		affected := affectedPriceConflicts(current, observations, conflicts)
		affected = append(affected, affectedPriceConflicts(previous, observations, conflicts)...)
		return emitOutput(e, struct {
			networth.MoversResult
			PriceConflicts []localPriceConflict `json:"priceConflicts,omitempty"`
		}{networth.Movers(current, previous), affected}, nil, *asJSON, textOptions{})
	default:
		statement := value(at)
		return emitOutput(e, struct {
			networth.Statement
			PriceConflicts []localPriceConflict `json:"priceConflicts,omitempty"`
		}{statement, affectedPriceConflicts(statement, observations, conflicts)}, nil, *asJSON, textOptions{})
	}
}

func localAnalytics(books []localWorthBook, observations []pricestore.Observation, currency string, scale int) (analytics.Dataset, error) {
	in := analytics.Input{Currency: currency, Scale: scale, GeneratedAt: clock.Now()}
	for _, b := range books {
		c := b.cfg
		if c.BookID == "" {
			c.BookID = b.path
		}
		c.Units = b.units.Units
		in.Books = append(in.Books, analytics.Book{Config: c, Chart: b.chart, Journals: b.journals, Assets: b.assets})
	}
	for _, p := range observations {
		in.Prices = append(in.Prices, analytics.Price{Unit: p.Unit, Currency: p.Currency, Date: p.Date, ValueMicro: p.ValueMicro, Source: p.Source})
	}
	// One book that can't be read is listed as not counted; the others still are.
	return analytics.CompileAvailable(in)
}

// Price conflicts annotate positions selecting the conflicted observation.
type localConflictPosition struct {
	Book     string `json:"book"`
	Account  string `json:"account"`
	Unit     string `json:"unit"`
	Currency string `json:"currency"`
}
type localPriceConflict struct {
	pricestore.Conflict
	AsOf      time.Time               `json:"asOf"`
	Positions []localConflictPosition `json:"positions"`
}

func affectedPriceConflicts(st networth.Statement, observations []pricestore.Observation, conflicts []pricestore.Conflict) []localPriceConflict {
	selected := map[string]pricestore.Observation{}
	for _, o := range observations {
		if o.Currency != st.Currency || o.Date > st.AsOf.Format("2006-01-02") {
			continue
		}
		prev, ok := selected[o.Unit]
		if !ok || o.Date > prev.Date {
			selected[o.Unit] = o
		}
	}
	out := []localPriceConflict{}
	for _, c := range conflicts {
		price, ok := selected[c.Server.Unit]
		if !ok || price.Currency != c.Server.Currency || price.Date != c.Server.Date {
			continue
		}
		positions := []localConflictPosition{}
		for _, p := range st.Positions {
			if p.Unit == price.Unit || p.Currency != st.Currency && p.Currency == price.Unit {
				positions = append(positions, localConflictPosition{p.Book, p.Account, p.Unit, p.Currency})
			}
		}
		if len(positions) > 0 {
			out = append(out, localPriceConflict{Conflict: c, AsOf: st.AsOf, Positions: positions})
		}
	}
	return out
}
