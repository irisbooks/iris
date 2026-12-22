package positions_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/autocomplete"
	"github.com/irisbooks/iris/accounting/holdings"
	"github.com/irisbooks/iris/accounting/inventory"
	"github.com/irisbooks/iris/accounting/ledger"
	"github.com/irisbooks/iris/accounting/positions"
	"github.com/irisbooks/iris/analytics"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
)

func day(s string) book.Date { d, _ := time.Parse("2006-01-02", s); return book.Date{Time: d} }

func TestOrderedPutsADaysOpeningsFirst(t *testing.T) {
	j := func(path, date string, tags ...string) book.Journal {
		return book.Journal{FilePath: path, Date: day(date), Status: book.StatusPosted, Tags: tags}
	}
	in := []book.Journal{j("b", "2026-01-01"), j("a", "2026-01-02"), j("z", "2026-01-01", book.TagOpeningBalance), j("a", "2026-01-01")}
	paths := func(js []book.Journal) (out []string) {
		for _, j := range js {
			out = append(out, j.FilePath)
		}
		return out
	}
	if got := paths(positions.Ordered(in)); !reflect.DeepEqual(got, []string{"z", "a", "b", "a"}) {
		t.Fatal(got)
	}
	if in[0].FilePath != "b" {
		t.Fatal("the argument was reordered")
	}
	// The opening named after the entry still comes before it.
	if got := paths(positions.Preceding(in, j("b", "2026-01-01"))); !reflect.DeepEqual(got, []string{"z", "a"}) {
		t.Fatal(got)
	}
}

func TestReadSettingsRefusesWhatItCannotRead(t *testing.T) {
	for want, block := range map[string]any{
		"must be a mapping":           "fifo",
		"unknown inventory setting":   map[string]any{"parms": map[string]any{}},
		"unknown inventory parameter": map[string]any{"params": map[string]any{"mehtod": "moving-average"}},
		"recipes require":             map[string]any{"recipe": "x"},
		"undeclared":                  map[string]any{"params": map[string]any{"commodity": "NOPE"}},
		"must differ":                 map[string]any{"params": map[string]any{"gain_account": "A", "accounts": map[string]any{"exact": []any{"A"}}}},
		"unsupported":                 map[string]any{"params": map[string]any{"method": "lifo"}},
	} {
		if _, _, err := positions.ReadSettings(book.Config{Extra: map[string]any{"inventory": block}}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v, want %q", block, err, want)
		}
	}
}

// One book gives one cost whichever calculation asks: the comparison, the
// completion, analytics' remaining cost and, for a pool, the policy.
func TestCalculationsAgreeOnAnOpening(t *testing.T) {
	const lots = "    lots: [{id: a, date: 2025-02-01, quantity: 5, cost: 300}, {id: b, date: 2025-03-01, quantity: 5, cost: 700}]\n"
	for _, tc := range []struct {
		name, method, opened, carrying, lots string
		cost                                 int64
	}{
		{"fifo", "fifo", "fifo", "1000", lots, 300 + 140},
		{"revalued", "fifo", "fifo", "1500", lots, 300 + 140},
		{"lots under moving average", "moving-average", "fifo", "1000", lots, 600},
		{"revalued pool", "moving-average", "moving-average", "1500", "", 600},
		{"pool under fifo", "fifo", "moving-average", "1000", "", 600},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := "schema_version: 1\nbook_id: b\nname: B\nregion: JP\ncurrency: JPY\nfiscal_year: 2026\nfiscal_start_month: 1\nunits: [{symbol: FUND, scale: 0}]\n" +
				"inventory: {params: {method: " + tc.method + ", gain_account: Income:Gain}}\nopening_inventory:\n  - account: Assets:Fund\n    unit: FUND\n    method: " + tc.opened +
				"\n    quantity: 10\n    carrying_value: " + tc.carrying + "\n    acquisition_cost: 1000\n" + tc.lots
			cfg, err := book.ParseConfigBytes([]byte(config))
			if err != nil {
				t.Fatal(err)
			}
			doc, err := booktext.ParseDocument(book.FileBook, []byte(config))
			if err != nil {
				t.Fatal(err)
			}
			in := ledger.Inputs{Config: doc}
			var journals []book.Journal
			for path, text := range map[string]string{
				// The opening sorts after the sale by name, and still comes first.
				"journals/z-opening.md": "date: 2026-01-01\ntags: [opening-balance]\nlines:\n  - {account: Assets:Fund, debit: " + tc.carrying + ", quantity: 10, unit: FUND}\n  - {account: Equity:Owner, credit: " + tc.carrying + "}\n",
				"journals/a-sale.md":    "date: 2026-01-01\nlines:\n  - {account: Assets:Fund, credit: 1, quantity: 6, unit: FUND}\n  - {account: Assets:Bank, debit: 900}\n  - {account: Income:Gain, credit: 899}\n",
			} {
				raw := []byte("---\nschema_version: 1\nstatus: posted\n" + text + "---\n")
				d, err := booktext.ParseDocument(path, raw)
				if err != nil {
					t.Fatal(err)
				}
				j, err := book.ParseJournalBytes(path, raw, 0, cfg.UnitTable())
				if err != nil {
					t.Fatal(err)
				}
				in.Journals, journals = append(in.Journals, d), append(journals, j)
			}
			chart := book.ChartOfAccounts{Accounts: []book.Account{{Path: "Assets:Fund", Type: book.AccountAsset}, {Path: "Assets:Bank", Type: book.AccountAsset}, {Path: "Income:Gain", Type: book.AccountIncome}, {Path: "Equity:Owner", Type: book.AccountEquity}}}

			compared, err := ledger.Build(in, ledger.Selection{Mode: accounting.Comparison})
			if err != nil {
				t.Fatal(err)
			}
			if got := compared.Inventory["Assets:Fund"]["FUND"].Disposals[0].Cost; got != tc.cost {
				t.Errorf("comparison: cost %d, want %d", got, tc.cost)
			}
			data, err := analytics.Compile(analytics.Input{Books: []analytics.Book{{Config: cfg, Chart: chart, Journals: journals}}, Currency: "JPY", GeneratedAt: day("2026-02-01").Time})
			if err != nil {
				t.Fatal(err)
			}
			if got := *data.Openings["b"][0].AcquisitionCostMinor; got != 1000-tc.cost {
				t.Errorf("analytics: %d left, want %d", got, 1000-tc.cost)
			}
			var sale book.Journal
			for _, j := range journals {
				if !j.HasTag(book.TagOpeningBalance) {
					sale = j
					sale.Lines = []book.JournalLine{j.Lines[0], j.Lines[1]}
					sale.Lines[0].Credit = 0
				}
			}
			completed, err := autocomplete.Call("inventory", autocomplete.Input{Config: cfg, Chart: chart, Journal: sale, Journals: journals}, map[string]any{"method": tc.method, "gain_account": "Income:Gain"})
			if err != nil {
				t.Fatal(err)
			}
			if got := completed.Allocations[0].Cost; got != tc.cost {
				t.Errorf("completion: cost %d, want %d", got, tc.cost)
			}
			if tc.opened != string(inventory.MovingAverage) || tc.method != tc.opened {
				return
			}
			p := holdings.Policy{ID: "p.pool", Source: "p@2026.1.1", Method: "moving-average", Accounts: []string{"Assets:Fund"}, Commodities: []string{"FUND"}}
			s, err := holdings.Calculate(cfg, journals, p, day("2026-01-01").Time, day("2026-12-31").Time)
			if err != nil {
				t.Fatal(err)
			}
			if s.Disposals[0].Cost != tc.cost || *s.Openings[0].AcquisitionCostMinor != 1000-tc.cost || *s.Openings[0].CarryingValueMinor != 1499 {
				t.Errorf("policy: %+v, carried on as %+v", s.Disposals, s.Openings)
			}
		})
	}
}

// Units of unknown cost keep a holding unknown until they are all sold.
func TestReplayKnowsACostAgainAfterSellingOut(t *testing.T) {
	cfg := book.Config{FiscalYear: 2026, FiscalStartMonth: 1, Units: []book.UnitDef{{Symbol: "FUND"}}}
	line := func(side book.Side, quantity, amount int64) book.JournalLine {
		l := book.JournalLine{Account: "Assets:Fund", Unit: "FUND", Side: side, Quantity: quantity}
		if side == book.SideDebit {
			l.Debit = amount
		} else {
			l.Credit = amount
		}
		return l
	}
	j := func(path, date string, l book.JournalLine, tags ...string) book.Journal {
		return book.Journal{FilePath: path, Date: day(date), Status: book.StatusPosted, Tags: tags, Lines: []book.JournalLine{l}}
	}
	journals := []book.Journal{
		j("open", "2026-01-01", line(book.SideDebit, 10, 100), book.TagOpeningBalance),
		j("sale", "2026-02-01", line(book.SideCredit, 9, 90)),
		j("rest", "2026-03-01", line(book.SideCredit, 1, 10)),
		j("buy", "2026-04-01", line(book.SideDebit, 3, 30)),
	}
	k := positions.Key{Account: "Assets:Fund", Unit: "FUND"}
	for n, known := range map[int]bool{1: false, 2: false, 3: true, 4: true} {
		got, _, err := positions.Replay(cfg, positions.Settings{}, journals[:n], positions.Settings{}.Covers)
		if err != nil || got[k].Known != known || got[k].Opening.Known {
			t.Errorf("after %d journals: %+v %v", n, got[k], err)
		}
	}
}
