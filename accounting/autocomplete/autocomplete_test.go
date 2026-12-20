package autocomplete

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
)

func input(t *testing.T) Input {
	t.Helper()
	cfg := book.Config{SchemaVersion: 1, BookID: "test", Currency: "JPY", FiscalYear: 2026, FiscalStartMonth: 1, Units: []book.UnitDef{{Symbol: "FUND", Scale: 0}}}
	parse := func(path, text string) book.Journal {
		j, err := book.ParseJournalTemplateBytes(path, []byte(text), cfg.Scale, cfg.UnitTable())
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	return Input{Config: cfg, Chart: book.ChartOfAccounts{Accounts: []book.Account{
		{Path: "Assets:Fund", Type: book.AccountAsset}, {Path: "Assets:Cash", Type: book.AccountAsset},
		{Path: "Income:Gain", Type: book.AccountIncome}, {Path: "Expenses:Fees", Type: book.AccountExpense},
	}}, Journal: parse("journals/2026-03/2026-03-01-sale.md", `---
schema_version: 1
date: 2026-03-01
status: draft
lines:
  - {account: Assets:Cash, debit: 120000}
  - {account: Assets:Fund, credit: null, quantity: 5, unit: FUND, memo: disposal}
---
Sale evidence stays here.
`), Journals: []book.Journal{
		parse("journals/2026-01/2026-01-01-buy.md", `---
schema_version: 1
date: 2026-01-01
status: posted
lines:
  - {account: Assets:Fund, debit: 100000, quantity: 10, unit: FUND}
  - {account: Assets:Cash, credit: 100000}
---
`), parse("journals/2026-02/2026-02-01-buy.md", `---
schema_version: 1
date: 2026-02-01
status: posted
lines:
  - {account: Assets:Fund, debit: 200000, quantity: 10, unit: FUND}
  - {account: Assets:Cash, credit: 200000}
---
`),
	}}
}

func TestInventoryCompletionMethodsAndImmutableSources(t *testing.T) {
	for _, tc := range []struct {
		method string
		cost   int64
	}{{"", 50000}, {"moving-average", 75000}, {"specific", 100000}} {
		t.Run(tc.method, func(t *testing.T) {
			in := input(t)
			if tc.method == "specific" {
				in.Journals[1].Lines[0].Lot = "chosen"
				in.Journal.Lines[1].Lot = "chosen"
			}
			before, _ := book.SerializeJournal(in.Journal, 0, in.Config.UnitTable())
			got, err := Call("inventory", in, map[string]any{"method": tc.method, "gain_account": "Income:Gain"})
			if err != nil {
				t.Fatal(err)
			}
			if got.Journal.Lines[1].Credit != tc.cost || got.Journal.Lines[2].Credit != 120000-tc.cost || got.Journal.Status != book.StatusDraft || got.Journal.Lines[1].Memo != "disposal" || got.Journal.Body != in.Journal.Body {
				t.Fatalf("incorrect completion: %+v", got)
			}
			if got.Allocations[0].Cost != tc.cost || got.Allocations[0].Quantity != 5 {
				t.Fatal(got.Allocations)
			}
			after, _ := book.SerializeJournal(in.Journal, 0, in.Config.UnitTable())
			if string(before) != string(after) || in.Journals[0].Lines[0].Lot != "" {
				t.Fatal("completion mutated source facts")
			}
			in.Journal = got.Journal
			again, err := Call("inventory", in, map[string]any{"method": tc.method, "gain_account": "Income:Gain"})
			if err != nil || !reflect.DeepEqual(again.Journal, got.Journal) {
				t.Fatalf("completion is not idempotent: %v", err)
			}
		})
	}
}

func TestCompletionRejectsUnknownOrConflictingFacts(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*Input, map[string]any)
		want string
	}{
		{"recorded cost", func(in *Input, _ map[string]any) { in.Journal.Lines[1].Credit = 75000 }, "conflicts"},
		{"oversell", func(in *Input, _ map[string]any) { in.Journal.Lines[1].Quantity = 21 }, "insufficient"},
		{"missing proceeds", func(in *Input, _ map[string]any) { in.Journal.Lines[0].Debit = 0 }, "settlement"},
		{"gain mapping", func(_ *Input, p map[string]any) { delete(p, "gain_account") }, "gain_account"},
		{"unknown gain account", func(_ *Input, p map[string]any) { p["gain_account"] = "Income:Missing" }, "account"},
		{"same gain account", func(_ *Input, p map[string]any) { p["gain_account"] = "Assets:Fund" }, "differ"},
		{"invalid method", func(_ *Input, p map[string]any) { p["method"] = "average" }, "method"},
		{"invalid method type", func(_ *Input, p map[string]any) { p["method"] = 12 }, "string"},
		{"draft acquisitions", func(in *Input, _ map[string]any) {
			in.Journals[0].Status = book.StatusDraft
			in.Journals[1].Status = book.StatusDraft
		}, "insufficient"},
		{"future acquisitions", func(in *Input, _ map[string]any) {
			for i := range in.Journals {
				in.Journals[i].Date.Time = in.Journals[i].Date.AddDate(1, 0, 0)
			}
		}, "insufficient"},
		{"missing opening basis", func(in *Input, _ map[string]any) { in.Journals[0].Tags = []string{book.TagOpeningBalance} }, "basis"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, params := input(t), map[string]any{"gain_account": "Income:Gain"}
			tc.edit(&in, params)
			if _, err := Call("inventory", in, params); err == nil || !strings.Contains(strings.ToLower(err.Error()), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

// Posting control belongs to the host, so a posted entry completes the same way
// as a draft and keeps its status.
func TestCompletionIgnoresTheEntrysStatus(t *testing.T) {
	draft, posted := input(t), input(t)
	posted.Journal.Status = book.StatusPosted
	params := map[string]any{"gain_account": "Income:Gain"}
	want, err := Call("inventory", draft, params)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Call("inventory", posted, params)
	if err != nil {
		t.Fatal(err)
	}
	if got.Journal.Status != book.StatusPosted || !reflect.DeepEqual(got.Journal.Lines, want.Journal.Lines) || !reflect.DeepEqual(got.Allocations, want.Allocations) {
		t.Fatalf("posted %+v, draft %+v", got, want)
	}
}

// A host explains a figure by how it was made, so each primitive names the line
// it filled with what balances the entry, and only that one.
func TestPrimitivesNameTheLineTheyBalanced(t *testing.T) {
	sale, err := Call("inventory", input(t), map[string]any{"gain_account": "Income:Gain"})
	if err != nil || !reflect.DeepEqual(sale.Balanced, []int{2}) || sale.Allocations[0].Line != 1 {
		t.Fatalf("inventory: balanced %v, allocations %+v, %v", sale.Balanced, sale.Allocations, err)
	}
	in := input(t)
	in.Journal.Lines = []book.JournalLine{{Account: "Expenses:Fees", Side: book.SideDebit, Debit: 300}, {Account: "Assets:Cash", Side: book.SideCredit}}
	plain, err := Call("balance", in, nil)
	if err != nil || !reflect.DeepEqual(plain.Balanced, []int{1}) {
		t.Fatalf("balance: %v %v", plain.Balanced, err)
	}
	in.Journal.Lines[1].Credit = 300
	whole, err := Call("balance", in, nil)
	if err != nil || whole.Balanced != nil {
		t.Fatalf("nothing missing, nothing balanced: %v %v", whole.Balanced, err)
	}
	// An amount the overlay sets itself was not balanced; only the remainder was.
	in.Journal.Lines = []book.JournalLine{{Account: "Expenses:Fees", Side: book.SideDebit}, {Account: "Assets:Cash", Side: book.SideCredit}}
	set, err := Call("postings", in, map[string]any{"amounts": []any{map[string]any{"line": int64(0), "side": "debit", "amount": int64(110)}}})
	if err != nil || !reflect.DeepEqual(set.Balanced, []int{1}) || set.Journal.Lines[1].Credit != 110 {
		t.Fatalf("postings: %v %+v %v", set.Balanced, set.Journal.Lines, err)
	}
}

// A proposal can say why it set a figure. The reason is kept by line for hosts
// to show and never reaches the entry.
func TestPostingProposalsCarryTheirReasons(t *testing.T) {
	in := input(t)
	in.Journal.Lines = []book.JournalLine{{Account: "Expenses:Fees", Side: book.SideDebit}, {Account: "Assets:Cash", Side: book.SideCredit}}
	why := map[string]any{"en": "Ten percent of the invoice", "ja": "請求額の10%"}
	got, err := Call("postings", in, map[string]any{
		"amounts": []any{map[string]any{"line": int64(0), "side": "debit", "amount": int64(110), "reason": why}},
		"append":  []any{map[string]any{"account": "Expenses:Fees", "side": "debit", "amount": int64(5), "reason": map[string]any{"en": "Transfer fee"}}, map[string]any{"account": "Assets:Cash", "side": "credit", "amount": int64(5)}},
	})
	if err != nil || got.Reasons[0]["ja"] != "請求額の10%" || got.Reasons[2]["en"] != "Transfer fee" || len(got.Reasons) != 2 || !reflect.DeepEqual(got.Balanced, []int{1}) {
		t.Fatalf("%+v %v", got, err)
	}
	if got.Journal.Lines[0].Extra != nil || got.Journal.Lines[0].Memo != "" {
		t.Fatal("a reason reached the entry", got.Journal.Lines[0])
	}
	for _, bad := range []any{"just text", map[string]any{"ja": "英語がない"}, map[string]any{"en": "two\nlines"}} {
		if _, err := Call("postings", in, map[string]any{"amounts": []any{map[string]any{"line": int64(0), "side": "debit", "amount": int64(110), "reason": bad}}}); err == nil {
			t.Errorf("accepted reason %v", bad)
		}
	}
}

func TestFeesLossAndIndependentSameDayOrdering(t *testing.T) {
	in := input(t)
	in.Journal.Lines[0].Debit = 39000
	in.Journal.Lines = append(in.Journal.Lines, book.JournalLine{Account: "Expenses:Fees", Side: book.SideDebit, Debit: 1000})
	got, err := Call("inventory", in, map[string]any{"gain_account": "Income:Gain"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Journal.Lines[3].Debit != 10000 || accounting.ProfitAndLoss([]book.Journal{got.Journal}, nil, time.Time{}, in.Journal.Date.Time, accounting.Comparison).Net != -11000 {
		t.Fatal(got.Journal)
	}
	// A later same-day acquisition cannot fund this earlier sale.
	in.Journal.Date = in.Journals[0].Date
	in.Journal.FilePath = "journals/2026-01/2026-01-01-aaa-sale.md"
	if _, err := Call("inventory", in, map[string]any{"gain_account": "Income:Gain"}); err == nil || !strings.Contains(err.Error(), "insufficient") {
		t.Fatalf("future same-day acquisition consumed: %v", err)
	}
}

func TestGenericBalanceCompletion(t *testing.T) {
	in := input(t)
	in.Journal.Lines = []book.JournalLine{{Account: "Assets:Cash", Side: book.SideDebit, Debit: 100}, {Account: "Income:Gain"}}
	got, err := Call("balance", in, nil)
	if err != nil || got.Journal.Lines[1].Credit != 100 {
		t.Fatalf("balance: %+v %v", got, err)
	}
	in.Journal.Lines[0].Debit = math.MaxInt64
	in.Journal.Lines = append(in.Journal.Lines, book.JournalLine{Account: "Expenses:Fees", Side: book.SideDebit, Debit: 1})
	if _, err := Call("balance", in, nil); err == nil || !strings.Contains(err.Error(), "overflow") {
		t.Fatalf("overflow: %v", err)
	}
}

func TestCompletionOpeningsAndTotalOverflow(t *testing.T) {
	in := input(t)
	in.Journals = in.Journals[:1]
	in.Journals[0].Tags = []string{book.TagOpeningBalance}
	basis, carrying := int64(80000), int64(100000)
	in.Config.OpeningInventory = []book.InventoryOpening{{Account: "Assets:Fund", Unit: "FUND", Quantity: 10, AcquisitionCostMinor: &basis, CarryingValueMinor: &carrying, Lots: []book.InventoryOpeningLot{{ID: "prior-year", Date: book.Date{Time: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}, Quantity: 10, CostMinor: basis}}}}
	got, err := Call("inventory", in, map[string]any{"gain_account": "Income:Gain"})
	if err != nil || got.Journal.Lines[1].Credit != 40000 || got.Allocations[0].Lots[0].Lot != "prior-year" {
		t.Fatalf("acquisition basis lost at rollover: %+v %v", got, err)
	}
	in.Journal.Lines = []book.JournalLine{{Account: "Assets:Cash", Side: book.SideDebit, Debit: math.MaxInt64}, {Account: "Income:Gain", Side: book.SideCredit, Credit: math.MaxInt64}, {Account: "Assets:Cash", Side: book.SideDebit, Debit: 1}, {Account: "Income:Gain", Side: book.SideCredit, Credit: 1}}
	if _, err := Call("balance", in, nil); err == nil || !strings.Contains(err.Error(), "overflow") {
		t.Fatal("overflowing balanced totals accepted", err)
	}
}
