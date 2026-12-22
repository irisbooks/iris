package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/irisbooks/iris/accounting/networth"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/pricestore"
	"github.com/irisbooks/iris/money"
)

func TestLocalNetworth_PricesDraftsAndDuplicateIdentity(t *testing.T) {
	isolateCredentials(t)
	root := reportTestBook(t)
	cfg := book.Config{Currency: "JPY", FiscalYear: 2026, FiscalStartMonth: 1}
	chart := book.ChartOfAccounts{Accounts: []book.Account{{Path: "Asset", Type: book.AccountAsset}, {Path: "Liability", Type: book.AccountLiability}, {Path: "Asset:Owner", Type: book.AccountAsset, Owner: true}}}
	posted := book.Journal{Status: book.StatusPosted, FilePath: "journals/posted.md", Date: book.NewDate(2026, 4, 1), Lines: []book.JournalLine{{Account: "Asset:Bank", Debit: 1000}, {Account: "Asset:BTC", Debit: 200, Unit: "BTC", Quantity: 100000000}, {Account: "Liability:Loan", Credit: 400}, {Account: "Asset:Owner:Cash", Debit: 500}, {Account: "Equity", Credit: 1300}}}
	draft := book.Journal{Status: book.StatusDraft, Date: book.NewDate(2026, 4, 1), Lines: []book.JournalLine{{Account: "Asset:Bank", Debit: 800}}}
	future := posted
	future.Date = book.NewDate(2026, 5, 1)
	future.FilePath = "journals/future.md"
	books := []localWorthBook{{path: root, cfg: cfg, chart: chart, journals: []book.Journal{posted, draft, future}, units: book.Units{Units: []book.UnitDef{{Symbol: "BTC", Scale: 8}}}}}
	prices := []pricestore.Observation{{Unit: "BTC", Currency: "JPY", Date: "2026-04-01", Price: money.NewDecimal(300000000, 6)}, {Unit: "BTC", Currency: "JPY", Date: "2026-05-01", Price: money.NewDecimal(900000000, 6)}}
	at := time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC)
	if got := localWorthForTest(books, prices, "JPY", 0, at); got.Total != 900 {
		t.Fatalf("wanted bank 1000 + BTC 300 - loan 400 = 900, got %+v", got)
	}
	if got := localWorthForTest(books, nil, "JPY", 0, at); got.Total != 800 || len(got.Unpriced) != 1 {
		t.Fatalf("missing prices must use book value and mark unpriced: %+v", got)
	}
	copy := filepath.Join(t.TempDir(), "copy")
	if err := os.MkdirAll(filepath.Join(copy, "config"), 0700); err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(filepath.Join(root, book.FileBook))
	mustWrite(t, filepath.Join(copy, book.FileBook), string(content))
	// Duplicate identity is refused before missing chart/journal data could be used.
	if code := cmdNetworth(discard(), []string{"--json", root, copy}); code == 0 {
		t.Fatal("counted duplicate cloud/local identity")
	}
}

func TestLocalNetworth_ConflictedPriceUsesConfirmedFactAndAnnotatesPositions(t *testing.T) {
	isolateCredentials(t)
	store, err := pricestore.Open()
	if err != nil {
		t.Fatal(err)
	}
	server := pricestore.Observation{Unit: "BTC", Currency: "JPY", Date: "2025-12-31", Price: money.NewDecimal(100000000, 6), Source: "manual", Origin: pricestore.OriginServer, Revision: 42}
	if err := store.Append(server); err != nil {
		t.Fatal(err)
	}
	local := server
	local.Origin = pricestore.OriginLocal
	local.Price = money.NewDecimal(120000000, 6)
	if err := store.Append(local); err != nil {
		t.Fatal(err)
	}
	server.Price, server.Revision = money.NewDecimal(110, 0), 43
	if err := store.Apply([]pricestore.Observation{server}, ""); err != nil {
		t.Fatal(err)
	}
	obs, conflicts, err := store.ReportPrices()
	if err != nil || len(conflicts) != 1 {
		t.Fatal(conflicts, err)
	}
	cfg := book.Config{Currency: "JPY", FiscalYear: 2026, FiscalStartMonth: 1}
	chart := book.ChartOfAccounts{Accounts: []book.Account{{Path: "Asset", Type: book.AccountAsset}}}
	journal := book.Journal{Status: book.StatusPosted, FilePath: "journals/posted.md", Date: book.NewDate(2026, 1, 1), Lines: []book.JournalLine{{Account: "Asset:BTC", Debit: 100, Unit: "BTC", Quantity: 100000000}, {Account: "Asset:Bank", Debit: 200}, {Account: "Equity", Credit: 300}}}
	books := []localWorthBook{{path: "test", cfg: cfg, chart: chart, journals: []book.Journal{journal}, units: book.Units{Units: []book.UnitDef{{Symbol: "BTC", Scale: 8}}}}}
	statement := localWorthForTest(books, obs, "JPY", 0, time.Date(2026, 1, 7, 0, 0, 0, 0, time.UTC))
	if statement.Total != 310 {
		t.Fatalf("expected accepted BTC 110 + cash 200 across year boundary: %+v", statement)
	}
	hints := affectedPriceConflicts(statement, obs, conflicts)
	if len(hints) != 1 || len(hints[0].Positions) != 1 || hints[0].Positions[0].Unit != "BTC" || hints[0].Local.Price != money.NewDecimal(120000000, 6) {
		t.Fatal(hints)
	}
	// A more recent clean observation makes the old conflict irrelevant to this report.
	obs = append(obs, pricestore.Observation{Unit: "BTC", Currency: "JPY", Date: "2026-01-02", Price: money.NewDecimal(130000000, 6)})
	statement = localWorthForTest(books, obs, "JPY", 0, statement.AsOf)
	if statement.Total != 330 || len(affectedPriceConflicts(statement, obs, conflicts)) != 0 {
		t.Fatal("unrelated historical conflict flagged", statement)
	}
}

func localWorthForTest(books []localWorthBook, observations []pricestore.Observation, currency string, scale int, at time.Time) networth.Statement {
	data, err := localAnalytics(books, observations, currency, scale)
	if err != nil {
		panic(err)
	}
	return data.StatementAt(at)
}
