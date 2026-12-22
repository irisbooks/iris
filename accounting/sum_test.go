package accounting

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
)

func sumJournal(date string, status book.JournalStatus, payee string, lines ...book.JournalLine) book.Journal {
	t, _ := time.Parse("2006-01-02", date)
	return book.Journal{Date: book.Date{Time: t}, Status: status, Payee: payee, Lines: lines}
}

func taxLine(account string, debit, credit int64, category, rate string) book.JournalLine {
	return book.JournalLine{
		Account: account,
		Debit:   debit,
		Credit:  credit,
		Extra: map[string]any{
			"tax": map[string]any{"category": category, "rate": rate},
		},
	}
}

func TestSumBy_GroupByAccount(t *testing.T) {
	journals := []book.Journal{
		sumJournal("2026-05-01", book.StatusPosted, "A",
			book.JournalLine{Account: "費用:消耗品費", Debit: 1100},
			book.JournalLine{Account: "資産:普通預金", Credit: 1100},
		),
		sumJournal("2026-06-01", book.StatusPosted, "B",
			book.JournalLine{Account: "費用:消耗品費", Debit: 2200},
			book.JournalLine{Account: "資産:普通預金", Credit: 2200},
		),
	}
	st := SumBy(journals, []string{"account"}, time.Time{}, mustTime(t, "2026-12-31"))
	if len(st.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(st.Rows))
	}
	// Rows sort by key tuple; 資産 sorts after 費用 in UTF-8 order? Assert by lookup instead.
	byKey := map[string]SumRow{}
	for _, r := range st.Rows {
		byKey[r.Keys[0]] = r
	}
	if r := byKey["費用:消耗品費"]; r.Debit != 3300 || r.Credit != 0 || r.Net != 3300 || r.Lines != 2 {
		t.Fatalf("費用 row = %+v", r)
	}
	if r := byKey["資産:普通預金"]; r.Credit != 3300 || r.Net != -3300 || r.Lines != 2 {
		t.Fatalf("資産 row = %+v", r)
	}
	if st.TotalDebit != 3300 || st.TotalCredit != 3300 || st.TotalNet != 0 || st.TotalLines != 4 {
		t.Fatalf("totals = %+v", st)
	}
}

func TestSumBy_DottedTaxKeys(t *testing.T) {
	journals := []book.Journal{
		sumJournal("2026-04-10", book.StatusPosted, "client X",
			taxLine("収益:売上", 0, 100000, "taxable_sale", "10"),
			book.JournalLine{Account: "資産:売掛金", Debit: 100000},
		),
		sumJournal("2026-05-10", book.StatusPosted, "client Y",
			taxLine("収益:売上", 0, 55000, "taxable_sale", "10"),
			taxLine("収益:売上", 0, 10800, "taxable_sale", "8r"),
			book.JournalLine{Account: "資産:売掛金", Debit: 65800},
		),
	}
	st := SumBy(journals, []string{"tax.category", "tax.rate"}, time.Time{}, mustTime(t, "2026-12-31"))
	if len(st.Rows) != 3 {
		t.Fatalf("rows = %d, want 3 (two rate buckets + the untagged bucket): %+v", len(st.Rows), st.Rows)
	}
	// Sorted by key tuple: "" (untagged 売掛金 lines) < taxable_sale/10 < taxable_sale/8r?
	// "10" < "8r" lexicographically, so: ["",""], [taxable_sale,10], [taxable_sale,8r].
	if !reflect.DeepEqual(st.Rows[0].Keys, []string{"", ""}) || st.Rows[0].Debit != 165800 {
		t.Fatalf("untagged bucket = %+v", st.Rows[0])
	}
	if !reflect.DeepEqual(st.Rows[1].Keys, []string{"taxable_sale", "10"}) || st.Rows[1].Credit != 155000 {
		t.Fatalf("10%% bucket = %+v", st.Rows[1])
	}
	if !reflect.DeepEqual(st.Rows[2].Keys, []string{"taxable_sale", "8r"}) || st.Rows[2].Credit != 10800 {
		t.Fatalf("8r bucket = %+v", st.Rows[2])
	}
}

func TestSumBy_PostedOnly(t *testing.T) {
	journals := []book.Journal{
		sumJournal("2026-04-10", book.StatusPosted, "",
			book.JournalLine{Account: "費用:会議費", Debit: 500}),
		sumJournal("2026-04-11", book.StatusDraft, "",
			book.JournalLine{Account: "費用:会議費", Debit: 999}),
	}
	st := SumBy(journals, []string{"account"}, time.Time{}, mustTime(t, "2026-12-31"))
	if st.TotalDebit != 500 || st.TotalLines != 1 {
		t.Fatalf("draft journal leaked into sum: %+v", st)
	}
}

func TestSumBy_DateRangeInclusive(t *testing.T) {
	journals := []book.Journal{
		sumJournal("2026-01-01", book.StatusPosted, "", book.JournalLine{Account: "a", Debit: 1}),
		sumJournal("2026-06-15", book.StatusPosted, "", book.JournalLine{Account: "a", Debit: 2}),
		sumJournal("2026-12-31", book.StatusPosted, "", book.JournalLine{Account: "a", Debit: 4}),
		sumJournal("2027-01-01", book.StatusPosted, "", book.JournalLine{Account: "a", Debit: 8}),
	}
	from, _ := time.Parse("2006-01-02", "2026-01-01")
	to, _ := time.Parse("2006-01-02", "2026-12-31")
	st := SumBy(journals, []string{"account"}, from, to)
	if st.TotalDebit != 7 {
		t.Fatalf("TotalDebit = %d, want 7 (both bounds inclusive, 2027 excluded)", st.TotalDebit)
	}
	if st.From != "2026-01-01" || st.To != "2026-12-31" {
		t.Fatalf("range labels = %q..%q", st.From, st.To)
	}
}

func TestSumBy_MonthAndPayeeKeys(t *testing.T) {
	journals := []book.Journal{
		sumJournal("2026-04-10", book.StatusPosted, "ACME",
			book.JournalLine{Account: "費用:会議費", Debit: 100}),
		sumJournal("2026-04-20", book.StatusPosted, "ACME",
			book.JournalLine{Account: "費用:会議費", Debit: 200}),
		sumJournal("2026-05-10", book.StatusPosted, "ACME",
			book.JournalLine{Account: "費用:会議費", Debit: 400}),
	}
	st := SumBy(journals, []string{"month", "payee"}, time.Time{}, mustTime(t, "2026-12-31"))
	if len(st.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(st.Rows))
	}
	if !reflect.DeepEqual(st.Rows[0].Keys, []string{"2026-04", "ACME"}) || st.Rows[0].Debit != 300 {
		t.Fatalf("april row = %+v", st.Rows[0])
	}
	if !reflect.DeepEqual(st.Rows[1].Keys, []string{"2026-05", "ACME"}) || st.Rows[1].Debit != 400 {
		t.Fatalf("may row = %+v", st.Rows[1])
	}
}

func TestSumBy_UniversalNameWinsOverExtra(t *testing.T) {
	journals := []book.Journal{
		sumJournal("2026-04-10", book.StatusPosted, "",
			book.JournalLine{Account: "real", Debit: 1, Extra: map[string]any{"account": "shadow"}}),
	}
	st := SumBy(journals, []string{"account"}, time.Time{}, mustTime(t, "2026-12-31"))
	if st.Rows[0].Keys[0] != "real" {
		t.Fatalf("Extra shadowed the universal account key: %+v", st.Rows[0])
	}
}

func TestExtraScalar(t *testing.T) {
	extra := map[string]any{
		"tax":  map[string]any{"category": "taxable_purchase", "invoice": true, "nested": map[string]any{}},
		"note": "plain",
		"nil":  nil,
	}
	cases := []struct{ path, want string }{
		{"tax.category", "taxable_purchase"},
		{"tax.invoice", "true"},
		{"tax", ""},        // map, not a scalar
		{"tax.nested", ""}, // map, not a scalar
		{"tax.missing", ""},
		{"note", "plain"},
		{"nil", ""},
		{"absent.deep", ""},
	}
	for _, c := range cases {
		if got := extraScalar(extra, c.path); got != c.want {
			t.Errorf("extraScalar(%q) = %q, want %q", c.path, got, c.want)
		}
	}
	if got := extraScalar(nil, "tax.category"); got != "" {
		t.Errorf("nil extra = %q, want empty", got)
	}
}

func TestSumAccumulatorParityAndBudgets(t *testing.T) {
	values := []any{nil, true, int64(42), "42", map[string]any{"nested": true}, []any{"x"}}
	journals := []book.Journal{}
	for i, v := range values {
		j := sumJournal("2026-06-01", book.StatusPosted, fmt.Sprint(i), book.JournalLine{Account: "authored alias", Debit: 100, Unit: "BTC", Extra: map[string]any{"tax": map[string]any{"value": v}, "account": "ignored"}})
		journals = append(journals, j)
	}
	journals = append(journals, sumJournal("2026-05-31", book.StatusPosted, "excluded", book.JournalLine{Debit: 999}), sumJournal("2026-06-01", book.StatusDraft, "draft", book.JournalLine{Debit: 999}))
	from, to := journals[0].Date.Time, journals[0].Date.Time
	keys := []string{"tax.value", "account", "unit"}
	want := SumBy(journals, keys, from, to)
	acc := NewSumAccumulator(keys, from, to)
	for i := len(journals) - 1; i >= 0; i-- {
		if err := acc.Add(context.Background(), journals[i], SumLimits{}); err != nil {
			t.Fatal(err)
		}
	}
	if got := acc.Statement(); !reflect.DeepEqual(got, want) {
		t.Fatalf("streaming parity: got=%+v want=%+v", got, want)
	}
	if want.TotalDebit != 600 || len(want.Rows) != 3 {
		t.Fatalf("scalar/filter semantics changed: %+v", want)
	}
	for _, limits := range []SumLimits{{Groups: 1}, {Lines: 1}, {KeyBytes: 1}} {
		acc := NewSumAccumulator(keys, from, to)
		var err error
		for _, j := range journals {
			if err = acc.Add(context.Background(), j, limits); err != nil {
				break
			}
		}
		if err == nil {
			t.Fatalf("budget ignored: %+v", limits)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := acc.Add(ctx, journals[0], SumLimits{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation ignored: %v", err)
	}
}
