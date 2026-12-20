// Package testgen builds random, valid books for property-based tests.
//
// Every choice reads from a byte string, so Go's fuzzer drives it:
//
//	f.Fuzz(func(t *testing.T, data []byte) {
//		b := testgen.NewBook(data)
//		…
//	})
//
// A failing case is saved and minimised like any fuzz input. Any byte string,
// the empty one included, gives a valid book: once the bytes run out, every
// further choice is the smallest one. Seeds gives fixed byte strings, so plain
// `go test` checks a few hundred books without -fuzz.
package testgen

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/irisbooks/iris/book"
)

// Source hands out choices from a byte string.
type Source struct {
	data []byte
	pos  int
}

// NewSource reads choices from data.
func NewSource(data []byte) *Source { return &Source{data: data} }

func (s *Source) next() byte {
	if s.pos >= len(s.data) {
		return 0
	}
	b := s.data[s.pos]
	s.pos++
	return b
}

// Intn returns a choice in [0, n). It reads one byte for n up to 256, two up
// to 65536 and four beyond, so short inputs stay meaningful to the fuzzer.
func (s *Source) Intn(n int) int {
	if n <= 1 {
		return 0
	}
	width := 4
	switch {
	case n <= 1<<8:
		width = 1
	case n <= 1<<16:
		width = 2
	}
	var v uint32
	for range width {
		v = v<<8 | uint32(s.next())
	}
	return int(v % uint32(n))
}

// Chance returns true about once in every `in` calls. A zero byte means
// false, so exhausted input gives the common case.
func (s *Source) Chance(in int) bool { return in <= 1 || s.Intn(in) == in-1 }

// Int64n returns a choice in [0, n) for n > 0, reading eight bytes.
func (s *Source) Int64n(n int64) int64 {
	var v uint64
	for range 8 {
		v = v<<8 | uint64(s.next())
	}
	return int64(v % uint64(n))
}

// Pick returns one of items.
func Pick[T any](s *Source, items []T) T { return items[s.Intn(len(items))] }

// Shuffle reorders n items through swap. Exhausted input leaves them in
// order.
func (s *Source) Shuffle(n int, swap func(i, j int)) {
	for i := n - 1; i > 0; i-- {
		if j := i - s.Intn(i+1); j != i {
			swap(i, j)
		}
	}
}

// Perm returns 0 … n-1 in an order chosen by Shuffle.
func (s *Source) Perm(n int) []int {
	p := make([]int, n)
	for i := range p {
		p[i] = i
	}
	s.Shuffle(n, func(i, j int) { p[i], p[j] = p[j], p[i] })
	return p
}

// Seeds returns n fixed pseudo-random byte strings for f.Add, so a property
// checks n books on every plain `go test` run. The same n always gives the
// same strings.
func Seeds(n int) [][]byte {
	r := rand.New(rand.NewPCG(1, 2))
	out := make([][]byte, n)
	for i := range out {
		// A 40-journal book reads about 4 KiB of choices.
		b := make([]byte, 256+r.IntN(8192))
		for j := range b {
			b[j] = byte(r.Uint32())
		}
		out[i] = b
	}
	return out
}

// FiscalYear is the year every generated book covers, January to December.
const FiscalYear = 2026

// From and To bound the generated book's fiscal year.
var (
	From = time.Date(FiscalYear, time.January, 1, 0, 0, 0, 0, time.UTC)
	To   = time.Date(FiscalYear, time.December, 31, 0, 0, 0, 0, time.UTC)
)

// Book is a generated book: its settings, chart and journals.
type Book struct {
	Scale    int
	Currency string
	Chart    book.ChartOfAccounts
	Journals []book.Journal
}

// Accounts returns the chart's accounts.
func (b Book) Accounts() []book.Account { return b.Chart.Accounts }

// Posted returns the posted journals.
func (b Book) Posted() []book.Journal {
	var out []book.Journal
	for _, j := range b.Journals {
		if j.Status == book.StatusPosted {
			out = append(out, j)
		}
	}
	return out
}

// Unlisted is an account path a journal may use without the chart listing it.
// Its prefix classifies it as an expense.
const Unlisted = "Expenses:Unlisted"

// accountPool is every account a generated chart may hold. The first is
// always kept: a book has cash and an equity account to fold profit into.
var accountPool = []book.Account{
	{Path: "Assets:Cash", Type: book.AccountAsset, Section: book.SectionCurrent, Cash: true},
	{Path: "Equity:Owner", Type: book.AccountEquity, RetainedEarnings: true},
	{Path: "Assets:Bank:Checking", Type: book.AccountAsset, Section: book.SectionCurrent, Cash: true},
	{Path: "Assets:Receivables", Type: book.AccountAsset, Section: book.SectionCurrent},
	{Path: "Assets:Equipment", Type: book.AccountAsset, Section: book.SectionNonCurrent},
	{Path: "Assets:EquipmentDepreciation", Type: book.AccountAsset, Section: book.SectionNonCurrent, Contra: "Assets:Equipment"},
	{Path: "Liabilities:Payables", Type: book.AccountLiability, Section: book.SectionCurrent},
	{Path: "Liabilities:Loan", Type: book.AccountLiability, Section: book.SectionNonCurrent},
	{Path: "Equity:Drawings", Type: book.AccountEquity, Owner: true},
	{Path: "Income:Sales", Type: book.AccountIncome, Section: book.SectionSales},
	{Path: "Income:Interest", Type: book.AccountIncome, Section: book.SectionNonOperating},
	{Path: "Expenses:Cost", Type: book.AccountExpense, Section: book.SectionCostOfSales},
	{Path: "Expenses:Rent", Type: book.AccountExpense, Section: book.SectionOperating},
	{Path: "Expenses:Office:Supplies", Type: book.AccountExpense, Section: book.SectionOperating},
	{Path: "費用:消耗品費", Type: book.AccountExpense, Section: book.SectionOperating},
	{Path: "Expenses:Tax", Type: book.AccountExpense, Section: book.SectionIncomeTax},
}

// NewBook builds a book from data: a chart drawn from a fixed pool (sections
// sometimes left out), and up to 40 journals in the fiscal year, each
// balanced, most posted, some drafts, a few naming an account the chart
// doesn't list, some lines holding a quantity of a unit (Quantities).
func NewBook(data []byte) Book {
	s := NewSource(data)
	b := Book{Scale: 2, Currency: "USD"}
	if s.Chance(3) {
		b.Scale, b.Currency = 0, "JPY"
	}
	b.Chart = Chart(s)
	n := s.Intn(41)
	for i := range n {
		b.Journals = append(b.Journals, NewJournal(s, b.Chart, i))
	}
	// Drawn after every journal, so the bytes before them make the same
	// journals as they did before quantities were generated.
	for i := range b.Journals {
		Quantities(s, &b.Journals[i])
	}
	return b
}

// Units is the unit table generated books declare: a coin and shares. Lines
// also hold EUR, a currency iris knows without a declaration.
var Units = book.Units{Units: []book.UnitDef{{Symbol: "BTC", Scale: 8}, {Symbol: "SHARE", Scale: 0}}}

// Quantities gives some of j's lines a quantity of a unit, sometimes with a
// lot, as a purchase, sale or transfer of a holding records it. The money
// stays as it was, so j still balances. A line may hold a unit in any
// account, as a person may write it; a quantity on an income or expense line
// carries nothing into the next year.
func Quantities(s *Source, j *book.Journal) {
	for i := range j.Lines {
		if !s.Chance(5) {
			continue
		}
		l := &j.Lines[i]
		l.Unit = Pick(s, []string{"BTC", "SHARE", "EUR"})
		l.Quantity = 1 + s.Int64n(Pick(s, []int64{10, 1000, 1_000_000_000_000}))
		if s.Chance(3) {
			l.Lot = Text(s)
		}
	}
}

// Chart draws a chart from the pool. The first two accounts are always kept,
// the contra account only with its target, and some sections are dropped.
func Chart(s *Source) book.ChartOfAccounts {
	chart := book.ChartOfAccounts{SchemaVersion: 1}
	kept := map[string]bool{}
	for i, a := range accountPool {
		if i >= 2 && s.Chance(4) {
			continue
		}
		if a.Contra != "" && !kept[a.Contra] {
			continue
		}
		if a.Section != "" && s.Chance(6) {
			a.Section = ""
		}
		kept[a.Path] = true
		chart.Accounts = append(chart.Accounts, a)
	}
	return chart
}

// NewJournal builds one balanced journal dated in the fiscal year. index
// keeps its file name unique within a book.
func NewJournal(s *Source, chart book.ChartOfAccounts, index int) book.Journal {
	month := time.Month(1 + s.Intn(12))
	day := 1 + s.Intn(28)
	if s.Chance(6) {
		// The month's last day: where month-end and year-end cut-offs fall.
		day = time.Date(FiscalYear, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	}
	j := book.Journal{
		SchemaVersion: 1,
		Date:          book.NewDate(FiscalYear, month, day),
		Status:        book.StatusPosted,
		Payee:         Text(s),
		Body:          Body(s),
		FilePath:      fmt.Sprintf("journals/%d-%02d/j%03d.md", FiscalYear, month, index),
	}
	if s.Chance(7) {
		j.Status = book.StatusDraft
	}
	if s.Chance(5) {
		j.Tags = []string{Pick(s, []string{"client-a", "q1", "two words", "日本", "x"})}
	}
	account := func() string {
		if s.Chance(25) {
			return Unlisted
		}
		return Pick(s, chart.Accounts).Path
	}
	debits := make([]int64, 1+s.Intn(3))
	var total int64
	for i := range debits {
		debits[i] = Amount(s)
		total += debits[i]
	}
	credits := Split(s, total, 1+s.Intn(3))
	for _, d := range debits {
		j.Lines = append(j.Lines, book.JournalLine{Account: account(), Side: book.SideDebit, Debit: d, Memo: Memo(s)})
	}
	for _, c := range credits {
		j.Lines = append(j.Lines, book.JournalLine{Account: account(), Side: book.SideCredit, Credit: c, Memo: Memo(s)})
	}
	// Mix the sides: files list lines in any order.
	for i := len(j.Lines) - 1; i > 0; i-- {
		k := s.Intn(i + 1)
		j.Lines[i], j.Lines[k] = j.Lines[k], j.Lines[i]
	}
	// Drawn last, so the bytes before them make the same journal as they
	// did before keys iris doesn't name were generated.
	if s.Chance(6) {
		j.Extra = Extra(s)
	}
	if s.Chance(8) {
		j.Lines[s.Intn(len(j.Lines))].Extra = Extra(s)
	}
	return j
}

// Extra returns frontmatter keys iris doesn't name, as a person or an
// assistant might add them to an entry or a line: text, numbers, lists and
// maps.
func Extra(s *Source) map[string]any {
	extra := map[string]any{}
	for range 1 + s.Intn(2) {
		key := Pick(s, []string{"reference", "note", "reviewed_by", "import"})
		switch s.Intn(4) {
		case 0:
			extra[key] = Text(s)
		case 1:
			extra[key] = int(s.Int64n(1_000_000))
		case 2:
			extra[key] = []any{Text(s), Text(s)}
		default:
			extra[key] = map[string]any{"id": Text(s), "batch": s.Intn(100)}
		}
	}
	return extra
}

// Amount returns a positive minor-unit amount: mostly small, sometimes up to
// ten million, rarely up to a trillion.
func Amount(s *Source) int64 {
	switch s.Intn(10) {
	case 9:
		return 1 + s.Int64n(1_000_000_000_000)
	case 6, 7, 8:
		return 1 + s.Int64n(10_000_000)
	default:
		return 1 + s.Int64n(100_000)
	}
}

// Split divides total into at most n positive parts that sum to it.
func Split(s *Source, total int64, n int) []int64 {
	if n < 1 || int64(n) > total {
		n = 1
	}
	parts := make([]int64, 0, n)
	left := total
	for i := n; i > 1; i-- {
		// Leave at least one minor unit for each part still to come.
		part := 1 + s.Int64n(left-int64(i-1))
		parts = append(parts, part)
		left -= part
	}
	return append(parts, left)
}

// tricky holds strings that YAML and the canonical form treat specially.
var tricky = []string{
	"", "Example Store", "yes", "no", "null", "~", "true", "123", "0x1F", "1e3",
	"2026-01-01", "- item", ": colon", "a: b", "#hash", "it's", `say "hi"`, `back\slash`,
	"tab\there", " leading", "trailing ", "サンプル商店", "receipt 🧾", "---", "...",
	"{flow}", "[list]", "&anchor", "*alias", "!tag", "%percent", "@at", "`tick`", "|", ">",
	"multi\nline", "space before break \nnext", "crlf\r\nline", "\ttabbed", "a\u00a0nbsp",
	"\ttab first\nline", "tab before\t\nbreak", "\n\nleading breaks",
}

// Text returns a short string, often one YAML treats specially.
func Text(s *Source) string {
	parts := make([]string, 1+s.Intn(2))
	for i := range parts {
		parts[i] = Pick(s, tricky)
	}
	return strings.Join(parts, " ")
}

// Memo is Text for a line, usually empty.
func Memo(s *Source) string {
	if s.Chance(3) {
		return Text(s)
	}
	return ""
}

// Body returns a journal's Markdown body: empty, or a few lines of Text.
func Body(s *Source) string {
	if s.Chance(3) {
		return ""
	}
	lines := make([]string, 1+s.Intn(4))
	for i := range lines {
		lines[i] = Text(s)
	}
	return strings.Join(lines, "\n") + "\n"
}
