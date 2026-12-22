package main

import (
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/pricestore"
)

// cmdPrice is the local-first, file-mode price surface behind Net Worth.
//
//	iris price add   --unit BTC --price 9850000 [--currency JPY] [--date YYYY-MM-DD] [--source coingecko]
//	iris price list  [--unit BTC] [--json]
//	iris price sync
//
// `add` and `list` work with no credential and no network: a
// price the user (or their LLM) records lands in an append-only log in the
// user-config tier (~/.config/irisbooks/prices/YYYY.jsonl), NOT in any book folder,
// so price bytes never enter the tax/git path. `sync` reconciles that log with
// the server's canonical user-keyed price table — pushing local captures up
// and pulling prices recorded on your other devices down. The server stays the
// source of truth; the local log is its mirror + capture buffer. A parent folder
// can keep its own log instead (--books-dir), outside every book as well; see
// pricestore.Layer. That one stays with the folder and never syncs.
//
// A local correction that disagrees with a price the server accepted is
// settled in iris view (Settings → Price history), which shows both side by
// side.
func cmdPrice(e *env, args []string) int {
	return dispatch(e, "iris price", priceSubcommands, args, printLocalPriceUsage)
}

var priceSubcommands = []cmd{
	{name: "add", run: cmdPriceAdd},
	{name: "list", run: cmdPriceList},
	{name: "sync"}, // the online edition's: cmd_price_sync.go
}

// priceScaleDigits mirrors networth.PriceScaleDigits: a price is stored as the
// value of one whole unit × 10^6. The CLI parses the decimal --price at this
// scale.
const priceScaleDigits = 6

// localBookCurrency reads the currency of the book in the current directory,
// or "" if there is none. Lets `iris price add` default --currency to the
// book you're working in without hard-wiring any currency.
func localBookCurrency() string {
	cfg, err := book.ParseConfigFile(book.FileBook)
	if err != nil {
		return ""
	}
	return cfg.Currency
}

// localBookToday is today where the book in the current directory is kept,
// or the UTC date outside a book: a price recorded at 08:00 in Tokyo is
// today's, though UTC is still on yesterday.
func localBookToday() time.Time {
	cfg, err := book.ParseConfigFile(book.FileBook)
	if err != nil {
		return book.Today("")
	}
	return book.Today(cfg.Region)
}

func printLocalPriceUsage(w io.Writer) {
	online := findSubcommand(priceSubcommands, "sync") != nil
	if online {
		fmt.Fprintln(w, "Usage: iris price <add|list|sync> [flags]")
	} else {
		fmt.Fprintln(w, "Usage: iris price <add|list> [flags]")
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Record / list unit prices (USD, BTC, XAU, a ticker, …) for Net Worth,")
	fmt.Fprintln(w, "offline. Prices are user-scoped and never touch the tax path — they live")
	fmt.Fprintln(w, "in ~/.config/irisbooks/, not in the book folder. With --books-dir, add and")
	fmt.Fprintln(w, "list use a parent folder's own history, which wins over your personal log")
	fmt.Fprintln(w, "for each unit it prices and never syncs.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Subcommands:")
	fmt.Fprintln(w, "  add   Record a price for one unit on one date (no network)")
	fmt.Fprintln(w, "  list  List the current price per unit from the local log (no network)")
	if !online {
		return
	}
	fmt.Fprintln(w, "  sync  Push pending edits and pull price changes from other devices")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "A local edit that disagrees with a price the cloud accepted is settled in")
	fmt.Fprintln(w, "iris view, under Settings → Price history.")
}

func cmdPriceAdd(e *env, args []string) int {
	fs := flag.NewFlagSet("iris price add", flag.ContinueOnError)
	unit := fs.String("unit", "", "Unit symbol (e.g. BTC, USD, XAU, 7203). Required.")
	priceStr := fs.String("price", "", "Value of ONE unit (decimal OK, e.g. 9850000 or 155.50). Required.")
	currency := fs.String("currency", "", "Reporting currency (e.g. JPY, USD). Default: current book's currency.")
	date := fs.String("date", "", "Observation date YYYY-MM-DD. Default: today in the current book's region (UTC outside a book).")
	source := fs.String("source", "", "Where the value came from (e.g. coingecko, manual).")
	parent := fs.String("books-dir", "", "Record in this parent folder's own price history, not your personal log.")
	asJSON := addJSONFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: iris price add --unit <sym> --price <value> [--currency JPY] [--date YYYY-MM-DD] [--books-dir PARENT] [--source <s>] [--json]")
		fs.PrintDefaults()
	}
	if err := parseFlags(e, fs, args); err != nil {
		return flagExitCode(err)
	}
	if strings.TrimSpace(*unit) == "" || strings.TrimSpace(*priceStr) == "" {
		fmt.Fprintln(e.Err, "iris price add: --unit and --price are required")
		return 2
	}
	valueMicro, err := book.ParseDecimalAmount(strings.TrimSpace(*priceStr), priceScaleDigits)
	if err != nil {
		fmt.Fprintf(e.Err, "iris price add: invalid --price %q: %v\n", *priceStr, err)
		return 2
	}
	if valueMicro <= 0 {
		fmt.Fprintln(e.Err, "iris price add: --price must be positive")
		return 2
	}
	when := localBookToday().Format("2006-01-02")
	if *date != "" {
		if _, err := time.Parse("2006-01-02", *date); err != nil {
			fmt.Fprintf(e.Err, "iris price add: invalid --date %q\n", *date)
			return 2
		}
		when = *date
	}

	// Currency precedence is offline-only: explicit flag > the book in the
	// current directory. This command must work with no network.
	cur := strings.TrimSpace(*currency)
	if cur == "" {
		cur = localBookCurrency()
	}
	if cur == "" {
		if settings, err := effectiveSettings(*parent); err == nil {
			cur = settings.ReportingCurrency
		}
	}
	if cur == "" {
		fmt.Fprintln(e.Err, "iris price add: --currency required (pass --currency, or run inside a book)")
		return 2
	}

	store, err := priceScope(*parent)
	if err != nil {
		fmt.Fprintf(e.Err, "iris price add: %v\n", err)
		return 1
	}
	if err := store.Append(pricestore.Observation{
		Unit:       strings.TrimSpace(*unit),
		Currency:   cur,
		Date:       when,
		ValueMicro: valueMicro,
		Source:     strings.TrimSpace(*source),
		Origin:     pricestore.OriginLocal,
	}); err != nil {
		fmt.Fprintf(e.Err, "iris price add: %v\n", err)
		return 1
	}
	if *asJSON {
		level := "user"
		if *parent != "" {
			level = "folder"
		}
		return emitJSON(e, priceAddJSON{Unit: strings.TrimSpace(*unit), Currency: cur, Date: when, ValueMicro: valueMicro, Source: strings.TrimSpace(*source), Level: level})
	}
	fmt.Fprintf(e.Out, "Recorded %s = %s %s on %s (local — run `iris price sync` to push)\n",
		strings.TrimSpace(*unit), book.FormatDecimalAmount(valueMicro, priceScaleDigits), cur, when)
	return 0
}

// priceAddJSON is `iris price add --json`: the price as recorded. Level is
// the log it went to: "user" (synced by `iris price sync`) or "folder" (a
// parent folder's own history, which never syncs).
type priceAddJSON struct {
	Unit       string `json:"unit"`
	Currency   string `json:"currency"`
	Date       string `json:"date"`
	ValueMicro int64  `json:"valueMicro" amount:"micro,as=price"`
	Source     string `json:"source,omitempty"`
	Level      string `json:"level"`
}

func cmdPriceList(e *env, args []string) int {
	fs := flag.NewFlagSet("iris price list", flag.ContinueOnError)
	unit := fs.String("unit", "", "Filter to one unit symbol.")
	year := fs.Int("year", 0, "Filter to one calendar year")
	currency := fs.String("currency", "", "Filter to one currency")
	jsonOut := addJSONFlag(fs)
	parent := fs.String("books-dir", "", "List what this parent folder's books are valued with: its own prices over your personal log.")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: iris price list [--unit <sym>] [--currency CUR] [--year YYYY] [--books-dir PARENT] [--json]")
		fs.PrintDefaults()
	}
	if err := parseFlags(e, fs, args); err != nil {
		return flagExitCode(err)
	}

	store, err := pricestore.Open()
	if err != nil {
		fmt.Fprintf(e.Err, "iris price list: %v\n", err)
		return 1
	}
	rows, conflicts, err := store.ReportPricesYear(*year)
	if err != nil {
		fmt.Fprintf(e.Err, "iris price list: %v\n", err)
		return 1
	}
	inFolder := map[string]bool{}
	if *parent != "" {
		folder, err := priceScope(*parent)
		if err != nil {
			fmt.Fprintf(e.Err, "iris price list: %v\n", err)
			return 1
		}
		if folder.Exists() {
			own, _, err := folder.ReportPricesYear(*year)
			if err != nil {
				fmt.Fprintf(e.Err, "iris price list: %v\n", err)
				return 1
			}
			rows = pricestore.Layer(own, rows)
			for _, r := range own {
				inFolder[r.Unit+"\x00"+r.Currency] = true
			}
		}
	}
	if *year != 0 || *currency != "" || *unit != "" {
		filter := strings.TrimSpace(*unit)
		kept := rows[:0]
		for _, r := range rows {
			if (filter == "" || r.Unit == filter) && (*currency == "" || r.Currency == *currency) && (*year == 0 || strings.HasPrefix(r.Date, fmt.Sprintf("%04d-", *year))) {
				kept = append(kept, r)
			}
		}
		rows = kept
	}
	if *jsonOut {
		if rows == nil {
			rows = []pricestore.Observation{}
		}
		type listedPrice struct {
			pricestore.Observation
			Pending  *pricestore.Observation `json:"pending,omitempty"`
			Conflict bool                    `json:"conflict,omitzero"`
			Level    string                  `json:"level,omitempty"`
		}
		out := []listedPrice{}
		for _, r := range rows {
			item := listedPrice{Observation: r}
			if *parent != "" {
				item.Level = "user"
				if inFolder[r.Unit+"\x00"+r.Currency] {
					item.Level = "folder"
				}
			}
			for _, c := range conflicts {
				if c.Server.Unit == r.Unit && c.Server.Currency == r.Currency && c.Server.Date == r.Date {
					copy := c.Local
					item.Pending, item.Conflict = &copy, true
				}
			}
			out = append(out, item)
		}
		return emitJSON(e, out)
	}
	if len(conflicts) > 0 {
		fmt.Fprintln(e.Err, "Unresolved price edits: accepted server prices shown; settle them in iris view, under Settings → Price history.")
	}
	if len(rows) == 0 {
		fmt.Fprintln(e.Out, "No prices recorded. Add one with `iris price add`.")
		return 0
	}
	fmt.Fprintf(e.Out, "%-8s  %-4s  %-12s  %18s  %-8s  %s\n", "Unit", "Cur", "Date", "Value/unit", "Origin", "Source")
	fmt.Fprintln(e.Out, strings.Repeat("-", 72))
	for _, r := range rows {
		fmt.Fprintf(e.Out, "%-8s  %-4s  %-12s  %18s  %-8s  %s\n",
			r.Unit, r.Currency, r.Date, book.FormatDecimalAmount(r.ValueMicro, priceScaleDigits), r.Origin, r.Source)
	}
	return 0
}
