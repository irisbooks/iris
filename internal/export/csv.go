// Package export writes book contents to portable formats.
//
// CSV is the primary format — journals.csv, trial-balance.csv, and per-account
// ledger-<account>.csv files, all emitted with UTF-8 BOM so Excel reads
// Japanese text correctly.
package export

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
)

// utf8BOM is emitted at the start of every CSV so Excel on macOS/Windows
// correctly detects UTF-8 and renders Japanese characters.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// textCell neutralizes a text cell against spreadsheet formula injection
// (CWE-1236). Payees, memos, tags and account names are written by the
// user's AI from receipts and emails, so their content is
// attacker-influenceable, and these CSVs are built to be opened in Excel
// (hence the BOM). A cell Excel would evaluate — one starting with
// = + - @, tab or CR — gets a leading ' so it stays text.
//
// Every free-text column goes through here; amount columns never do: they
// are engine-formatted numbers, and a negative one must stay a number so
// the column still SUMs.
func textCell(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

// JournalsHeader is the column order for journals.csv.
var JournalsHeader = []string{
	"date", "file", "payee", "status",
	"line_no", "account", "debit", "credit",
	"memo", "tags",
}

// WriteJournals writes one row per journal line to w. An entry with 3 lines
// produces 3 rows with identical date/file/payee/status prefixes.
//
// Journals are sorted by (date, file path) for deterministic output.
// scale is the book's minor-unit exponent — drives decimal precision in
// the debit / credit columns. (Consumption-tax columns are intentionally
// absent here — JP tax export is a Phase-1 region overlay, not part of
// the universal journals CSV.)
func WriteJournals(w io.Writer, journals []book.Journal, scale int) error {
	if _, err := w.Write(utf8BOM); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	if err := cw.Write(JournalsHeader); err != nil {
		return err
	}

	sorted := make([]book.Journal, len(journals))
	copy(sorted, journals)
	sort.Slice(sorted, func(i, j int) bool {
		if !sorted[i].Date.Equal(sorted[j].Date.Time) {
			return sorted[i].Date.Before(sorted[j].Date.Time)
		}
		return sorted[i].FilePath < sorted[j].FilePath
	})

	for _, j := range sorted {
		for i, line := range j.Lines {
			row := []string{
				j.Date.Format("2006-01-02"),
				textCell(j.FilePath),
				textCell(j.Payee),
				textCell(string(j.Status)),
				fmt.Sprintf("%d", i+1),
				textCell(line.Account),
				formatAmount(line.Debit, scale),
				formatAmount(line.Credit, scale),
				textCell(line.Memo),
				textCell(strings.Join(j.Tags, ",")),
			}
			if err := cw.Write(row); err != nil {
				return err
			}
		}
	}
	cw.Flush()
	return cw.Error()
}

// TrialBalanceHeader is the column order for trial-balance.csv.
var TrialBalanceHeader = []string{"account", "debits", "credits", "net"}

// WriteTrialBalance writes per-account totals (posted + closed journals only)
// as of asOf, in the chart's order (accounting.ChartOrder; chart is the
// chart's accounts as listed and may be nil). Passing zero time includes
// all journals (no cutoff). The first row is a metadata row showing the
// as-of date. scale controls decimal precision in the numeric columns.
func WriteTrialBalance(w io.Writer, journals []book.Journal, chart []book.Account, asOf time.Time, scale int) error {
	if _, err := w.Write(utf8BOM); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	asOfLabel := "(all journals)"
	if !asOf.IsZero() {
		asOfLabel = asOf.Format("2006-01-02")
	}
	if err := cw.Write([]string{"# as_of", asOfLabel, "", ""}); err != nil {
		return err
	}
	if err := cw.Write(TrialBalanceHeader); err != nil {
		return err
	}
	tb := accounting.TrialBalance(journals, asOf)
	accounting.OrderBalances(tb, chart)
	for _, b := range tb {
		row := []string{
			textCell(b.Account),
			formatAmount(b.Debits, scale),
			formatAmount(b.Credits, scale),
			formatAmount(b.Signed(), scale),
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// LedgerHeader is the column order for per-account ledger CSVs: the paper
// ledger's columns (日付 · 摘要 · 相手勘定 · 借方 · 貸方 · 借/貸 · 残高) plus
// the journal file, the payee and the 相手勘定's details.
var LedgerHeader = []string{"date", "file", "description", "counter_account", "payee", "debit", "credit", "balance_side", "balance", "opposite", "same_side"}

// ledgerWords are the ledger CSV's labels in the book's language.
var ledgerWords = map[string]map[string]string{
	"en": {"various": "Various", "opening": "Brought forward", "debit": "Dr", "credit": "Cr", "month": "Monthly total", "cumulative": "Cumulative total"},
	"ja": {"various": "諸口", "opening": "前期繰越", "debit": "借", "credit": "貸", "month": "月計", "cumulative": "累計"},
}

func ledgerWord(lang, key string) string {
	if w, ok := ledgerWords[lang]; ok {
		return w[key]
	}
	return ledgerWords["en"][key]
}

// counterLabel is a row's 相手勘定 as the paper ledger writes it.
func counterLabel(c accounting.Counter, lang string) string {
	switch c.Kind {
	case accounting.CounterAccount:
		return c.Account
	case accounting.CounterVarious:
		return ledgerWord(lang, "various")
	case accounting.CounterOpening:
		return ledgerWord(lang, "opening")
	}
	return ""
}

// entryLines writes a row's other lines as `account amount; account amount`.
func entryLines(lines []accounting.EntryLine, scale int) string {
	parts := make([]string, len(lines))
	for i, l := range lines {
		parts[i] = l.Account + " " + formatAmount(l.Amount, scale)
	}
	return strings.Join(parts, "; ")
}

// WriteAccountLedger writes one account's ledger through asOf in the paper
// layout:
// every posted line in date order with its 摘要, 相手勘定 (諸口 and
// 前期繰越 in the book's language, with the lines behind them in the
// opposite / same_side columns) and the 残高式 balance, then a 月計 and a
// 累計 row after each month. The opening-balances entry counts in
// neither. scale controls decimal precision in the numeric columns.
func WriteAccountLedger(w io.Writer, journals []book.Journal, accountPath string, asOf time.Time, lang string, scale int) error {
	if _, err := w.Write(utf8BOM); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	meta := make([]string, len(LedgerHeader))
	meta[0], meta[1] = "# account", textCell(accountPath)
	if err := cw.Write(meta); err != nil {
		return err
	}
	if err := cw.Write(LedgerHeader); err != nil {
		return err
	}
	ledger := accounting.AccountLedger(journals, accountPath, time.Time{}, asOf)
	side := func(s book.Side) string {
		if s == "" {
			return ""
		}
		return ledgerWord(lang, string(s))
	}
	months := ledger.Months
	total := func(label string, debit, credit int64) []string {
		row := make([]string, len(LedgerHeader))
		row[2], row[5], row[6] = label, formatAmount(debit, scale), formatAmount(credit, scale)
		return row
	}
	// flush writes the 月計 / 累計 rows of every month before `before` (YYYY-MM).
	flush := func(before string) error {
		for len(months) > 0 && months[0].Month < before {
			m := months[0]
			months = months[1:]
			if err := cw.Write(total(ledgerWord(lang, "month"), m.Debit, m.Credit)); err != nil {
				return err
			}
			if err := cw.Write(total(ledgerWord(lang, "cumulative"), m.CumulativeDebit, m.CumulativeCredit)); err != nil {
				return err
			}
		}
		return nil
	}
	for _, e := range ledger.Entries {
		if err := flush(e.Date[:7]); err != nil {
			return err
		}
		row := []string{
			e.Date,
			textCell(e.FilePath),
			textCell(accounting.LedgerDescription(e.Memo, e.Summary)),
			textCell(counterLabel(e.Counter, lang)),
			textCell(e.Payee),
			formatAmount(e.Debit, scale),
			formatAmount(e.Credit, scale),
			side(e.BalanceSide),
			formatAmount(e.Balance, scale),
			textCell(entryLines(e.Opposite, scale)),
			textCell(entryLines(e.SameSide, scale)),
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	if err := flush("9999-13"); err != nil {
		return err
	}
	cw.Flush()
	return cw.Error()
}

// WriteAllLedgers writes one ledger-<slug>.csv per account that has activity
// in posted or closed journals, through asOf.
// scale controls decimal precision in each ledger CSV.
func WriteAllLedgers(outDir string, journals []book.Journal, asOf time.Time, lang string, scale int) (written []string, err error) {
	accounts := map[string]bool{}
	for _, j := range journals {
		if j.Status != book.StatusPosted {
			continue
		}
		for _, line := range j.Lines {
			accounts[line.Account] = true
		}
	}
	// Sort for deterministic order.
	sorted := make([]string, 0, len(accounts))
	for a := range accounts {
		sorted = append(sorted, a)
	}
	sort.Strings(sorted)

	for _, account := range sorted {
		slug := SlugifyAccount(account)
		name := fmt.Sprintf("ledger-%s.csv", slug)
		path := filepath.Join(outDir, name)
		f, err := os.Create(path)
		if err != nil {
			return written, err
		}
		if err := WriteAccountLedger(f, journals, account, asOf, lang, scale); err != nil {
			f.Close()
			return written, err
		}
		if err := f.Close(); err != nil {
			return written, err
		}
		written = append(written, name)
	}
	return written, nil
}

// SlugifyAccount turns an account path into a filesystem-safe slug.
//
//	"Expenses:OfficeSupplies" -> "expenses-officesupplies"
//	"資産:普通預金"           -> "資産-普通預金"
//
// ASCII is lowercased; other runes preserved (modern filesystems handle CJK
// fine).
func SlugifyAccount(path string) string {
	s := strings.ReplaceAll(path, ":", "-")
	var b strings.Builder
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			b.WriteRune(r + 32)
		} else if r == '/' || r == '\\' {
			b.WriteRune('-')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// formatAmount renders an integer minor-unit amount at `scale`
// fractional digits, or an empty string for zero. Empties read cleaner
// than zeros in a two-sided ledger (most Excel users hide zero-rows
// already). Plain decimal — no currency symbol — so spreadsheet users
// can SUM the column.
func formatAmount(n int64, scale int) string {
	if n == 0 {
		return ""
	}
	return book.FormatDecimalAmount(n, scale)
}
