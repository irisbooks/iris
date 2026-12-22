package accounting

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/money"
)

func priorFixture() []book.Journal {
	d := func(y, m, day int) book.Date {
		return book.Date{Time: time.Date(y, time.Month(m), day, 0, 0, 0, 0, time.UTC)}
	}
	return []book.Journal{
		{Date: d(2025, 1, 1), FilePath: "j/open.md", Status: book.StatusPosted, Tags: []string{book.TagOpeningBalance},
			Lines: []book.JournalLine{{Account: "資産:現金", Debit: 500}, {Account: "資本:元入金", Credit: 500}}},
		{Date: d(2025, 1, 10), FilePath: "j/a.md", Status: book.StatusPosted,
			Lines: []book.JournalLine{{Account: "資産:現金", Debit: 1000}, {Account: "収益:売上", Credit: 1000}}},
		{Date: d(2025, 3, 5), FilePath: "j/b.md", Status: book.StatusPosted,
			Lines: []book.JournalLine{{Account: "費用:地代家賃", Debit: 300}, {Account: "資産:現金", Credit: 300}}},
		{Date: d(2025, 3, 9), FilePath: "j/draft.md", Status: book.StatusDraft,
			Lines: []book.JournalLine{{Account: "費用:地代家賃", Debit: 999}, {Account: "資産:現金", Credit: 999}}},
	}
}

// yearend's summary: the opening entry as opening, other posted lines by
// month, drafts left out; the file round-trips.
func TestPriorYearFromJournals_RoundTrips(t *testing.T) {
	chart := chartOf("資産:現金", "資本:元入金", "収益:売上", "費用:地代家賃")
	p := PriorYearFromJournals(priorFixture(), chart, 2025, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC))
	// At scale 2 the file writes decimals, as journal files do.
	raw, err := book.MarshalPriorYear(p, 2)
	if err != nil {
		t.Fatal(err)
	}
	back, err := book.ParsePriorYearBytes(raw, 2)
	if err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	got := fmt.Sprint(back.Accounts)
	want := "[{資産:現金 asset {500 0} [{2025-01 1000 0} {2025-03 0 300}]} {資本:元入金 equity {0 500} []} {収益:売上 income {0 0} [{2025-01 0 1000}]} {費用:地代家賃 expense {0 0} [{2025-03 300 0}]}]"
	if got != want || back.FiscalYear != 2025 || back.SchemaVersion != book.PriorYearSchemaVersion || !strings.Contains(string(raw), "opening: {debit: 5.00}") || !strings.Contains(string(raw), "debit: 10.00") {
		t.Fatalf("\n got %s\nwant %s\n%s", got, want, raw)
	}
}

// A version 1 file wrote minor units; it still reads as minor units, never
// as decimals at the book's scale (500 is $5.00, not $500.00).
func TestPriorYearVersion1StillReadsMinorUnits(t *testing.T) {
	v1 := []byte("schema_version: 1\nfiscal_year: 2025\nfrom: 2025-01-01\nto: 2025-12-31\naccounts:\n  - account: 資産:現金\n    opening: {debit: 500}\n    months:\n      - {month: 2025-01, debit: 1000}\n")
	p, err := book.ParsePriorYearBytes(v1, 2)
	if err != nil || p.Accounts[0].Opening.Debit != 500 || p.Accounts[0].Months[0].Debit != 1000 {
		t.Fatalf("%v %+v", err, p)
	}
	if _, err := book.ParsePriorYearBytes([]byte("schema_version: 1\nfiscal_year: 2025\nfrom: 2025-01-01\nto: 2025-12-31\naccounts:\n  - {account: 資産:現金, opening: {debit: 5.00}}\n"), 2); err == nil {
		t.Fatal("a version 1 file holds minor-unit integers only")
	}
	v2 := []byte("schema_version: 2\nfiscal_year: 2025\nfrom: 2025-01-01\nto: 2025-12-31\naccounts:\n  - {account: 資産:現金, opening: {debit: 5}}\n")
	if p, err := book.ParsePriorYearBytes(v2, 2); err != nil || p.Accounts[0].Opening.Debit != 500 {
		t.Fatalf("version 2 reads decimals at the scale: %v %+v", err, p)
	}
}

// Every comparison adds these amounts up, so a file whose amounts don't add
// up is refused where it is read.
func TestPriorYearAmountsAddUp(t *testing.T) {
	file := func(credit string) []byte {
		return []byte("schema_version: 2\nfiscal_year: 2025\nfrom: 2025-01-01\nto: 2025-12-31\naccounts:\n  - {account: A, opening: {debit: 9223372036854775806}}\n  - {account: B, opening: {credit: " + credit + "}}\n")
	}
	if _, err := book.ParsePriorYearBytes(file("1"), 0); err != nil {
		t.Errorf("amounts that fit: %v", err)
	}
	if _, err := book.ParsePriorYearBytes(file("2"), 0); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("amounts that don't: %v", err)
	}
}

// Comparisons: the P/L gets the same months a year earlier; the B/S the
// balance at the end of the same month a year earlier. Accounts only last
// year had appear with a zero current figure.
func TestComparePLAndBS(t *testing.T) {
	chart := chartOf("資産:現金", "資本:元入金", "収益:売上", "費用:地代家賃")
	p := PriorYearFromJournals(priorFixture(), chart, 2025, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC))
	income := []Balance{{Account: "収益:売上", Type: book.AccountIncome, Net: 4000}}
	var expenses []Balance
	pl := ComparePL(&income, &expenses, &p, chart, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC))
	if *income[0].Prior != 1000 || len(expenses) != 1 || expenses[0].Account != "費用:地代家賃" || expenses[0].Net != 0 || *expenses[0].Prior != 300 {
		t.Fatalf("income %+v expenses %+v", income, expenses)
	}
	if *pl != (PLPrior{From: "2025-01-01", To: "2025-03-31", TotalIncome: 1000, TotalExpense: 300, Net: 700}) {
		t.Fatalf("prior = %+v", *pl)
	}
	// February 2026 against the end of February 2025: the rent was in March.
	assets := []Balance{{Account: "資産:現金", Type: book.AccountAsset, Net: 9000}}
	var liabilities, equity []Balance
	bs := CompareBS(&assets, &liabilities, &equity, &p, chart, time.Date(2026, 2, 15, 0, 0, 0, 0, time.UTC))
	if *assets[0].Prior != 1500 || *equity[0].Prior != 500 || *bs != (BSPrior{AsOf: "2025-02-28", TotalAssets: 1500, TotalEquity: 500, CurrentEarnings: 1000}) {
		t.Fatalf("assets %+v equity %+v prior %+v", assets, equity, *bs)
	}
}

// The prior-year file ties to the opening entry yearend wrote from the same
// year: cash per account, equity (元入金 plus the year's 700 profit) as a
// total. An entry edited afterwards, or a stale file, shows where.
func TestPriorYearOpeningDifferences(t *testing.T) {
	chart := chartOf("資産:現金", "資本:元入金", "収益:売上", "費用:地代家賃")
	p := PriorYearFromJournals(priorFixture(), chart, 2025, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC))
	opening := func(lines ...book.JournalLine) []book.Journal {
		return []book.Journal{{Date: book.NewDate(2026, 1, 1), Status: book.StatusPosted, Tags: []string{book.TagOpeningBalance}, Lines: lines}}
	}
	carried := opening(book.JournalLine{Account: "資産:現金", Debit: 1200}, book.JournalLine{Account: "資本:元入金", Credit: 1200})
	if d := PriorYearOpeningDifferences(p, carried, chart); len(d) != 0 {
		t.Fatalf("a matching entry: %+v", d)
	}
	edited := opening(book.JournalLine{Account: "資産:現金", Debit: 1000}, book.JournalLine{Account: "資本:元入金", Credit: 1000})
	if got := fmt.Sprint(PriorYearOpeningDifferences(p, edited, chart)); got != "[{資産:現金 1200 1000} { -1200 -1000}]" {
		t.Fatalf("an edited entry: %s", got)
	}
	if got := fmt.Sprint(PriorYearOpeningDifferences(p, nil, chart)); got != "[{資産:現金 1200 0} { -1200 0}]" {
		t.Fatalf("no entry: %s", got)
	}
}
