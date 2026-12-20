package book

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// sampleEntry is a compact description of a demo journal entry. We keep
// these as literal data rather than procedural generation so the demo is
// deterministic (same book every time) and reviewers can eyeball it.
type sampleEntry struct {
	date    string // YYYY-MM-DD
	payee   string
	slug    string // ASCII slug for filename
	body    string // free-form markdown body
	debit   int64
	credit  int64
	debAcc  string // debit-side account (language-specific)
	credAcc string
	tags    []string
}

// InstallSample writes ~40 realistic entries that validate against any of
// the bundled starter charts. Uses the core accounts every starter chart
// carries (the JP variants general / it / food, and the region-neutral
// default) so the demo book is green on `iris validate` regardless of
// which chart was installed.
//
// Entries use the book's language for account paths: "ja" → 日本語 paths,
// anything else → English. Amounts are written in the book's minor units
// (¥780 in a JPY book, $7.80 in a USD one), and outside JP the two
// Japan-only payees become their local equivalents. The demo models a
// small consulting practice's first quarter — a coherent narrative beats
// random data for onboarding.
//
// Callers: `iris init --sample` and the init wizard.
func InstallSample(bookRoot string, cfg Config) error {
	// Date the sample in the book's fiscal year, from its first day, so
	// the opening-balance entry sits at day 1.
	fyStart, _ := FiscalYearRange(cfg.FiscalYear, cfg.FiscalStartMonth)

	for _, e := range sampleEntries(cfg.Language, cfg.Region, fyStart) {
		if err := writeSampleJournal(bookRoot, e, cfg.Scale); err != nil {
			return fmt.Errorf("write sample %s: %w", e.slug, err)
		}
	}
	return nil
}

// sampleEntries returns the fixed demo dataset in book-language-appropriate
// accounts. Language other than "ja" renders English paths; a region other
// than JP swaps the Japan-only payees (see localizeSample).
func sampleEntries(language, region string, fyStart time.Time) []sampleEntry {
	// Account-path aliases that are stable across all three JP variants.
	cash := "資産:現金"
	bank := "資産:普通預金"
	ar := "資産:売掛金"
	owner := "資本:元入金"
	sales := "収益:売上"
	supplies := "費用:消耗品費"
	if language != "ja" {
		cash = "Assets:Cash"
		bank = "Assets:Bank"
		ar = "Assets:Receivables"
		owner = "Equity:Owner"
		sales = "Income:Sales"
		supplies = "Expenses:OfficeSupplies"
	}

	day := func(offset int) string {
		return fyStart.AddDate(0, 0, offset).Format("2006-01-02")
	}

	// 40 entries — opening balance + 3 months of a small consulting practice.
	entries := []sampleEntry{
		// --- Opening balance (single entry covers two accounts). Tagged
		// like the opening entry `iris yearend` writes into the next
		// year's book.
		{date: day(0), payee: "OpeningBalance", slug: "opening-balance", body: "Initial capital injection.",
			debit: 500000, credit: 500000, debAcc: bank, credAcc: owner, tags: []string{TagOpeningBalance}},

		// --- Month 1: getting started, small expenses, first sale
		{date: day(2), payee: "Daiso", slug: "daiso-supplies", body: "Office supplies, first stock-up.",
			debit: 1200, credit: 1200, debAcc: supplies, credAcc: cash},
		{date: day(4), payee: "Amazon", slug: "amazon-usb-cable", body: "USB-C cable for new monitor.",
			debit: 1800, credit: 1800, debAcc: supplies, credAcc: bank},
		{date: day(7), payee: "Starbucks", slug: "starbucks-meeting", body: "Client kickoff meeting.",
			debit: 780, credit: 780, debAcc: supplies, credAcc: cash},
		{date: day(10), payee: "ClientA", slug: "client-a-invoice-01", body: "First consulting invoice to ClientA.",
			debit: 150000, credit: 150000, debAcc: ar, credAcc: sales},
		{date: day(12), payee: "Amazon", slug: "amazon-notebook", body: "Notebook and pens.",
			debit: 2400, credit: 2400, debAcc: supplies, credAcc: bank},
		{date: day(15), payee: "ATM", slug: "atm-withdrawal-01", body: "Petty cash top-up.",
			debit: 20000, credit: 20000, debAcc: cash, credAcc: bank},
		{date: day(18), payee: "Konbini", slug: "konbini-printing", body: "Convenience-store printing.",
			debit: 520, credit: 520, debAcc: supplies, credAcc: cash},
		{date: day(22), payee: "ClientA", slug: "client-a-payment-01", body: "Payment for invoice 01.",
			debit: 150000, credit: 150000, debAcc: bank, credAcc: ar},
		{date: day(25), payee: "Amazon", slug: "amazon-paper", body: "Printer paper, 500 sheets.",
			debit: 890, credit: 890, debAcc: supplies, credAcc: bank},
		{date: day(27), payee: "Daiso", slug: "daiso-folders", body: "Document folders.",
			debit: 660, credit: 660, debAcc: supplies, credAcc: cash},

		// --- Month 2: steady rhythm
		{date: day(32), payee: "ClientB", slug: "client-b-invoice-01", body: "New client project, phase 1.",
			debit: 220000, credit: 220000, debAcc: ar, credAcc: sales},
		{date: day(35), payee: "Amazon", slug: "amazon-keyboard", body: "Mechanical keyboard.",
			debit: 9800, credit: 9800, debAcc: supplies, credAcc: bank},
		{date: day(37), payee: "ClientA", slug: "client-a-invoice-02", body: "ClientA follow-on work.",
			debit: 90000, credit: 90000, debAcc: ar, credAcc: sales},
		{date: day(40), payee: "Konbini", slug: "konbini-printing-02", body: "Contract printouts.",
			debit: 340, credit: 340, debAcc: supplies, credAcc: cash},
		{date: day(42), payee: "ClientB", slug: "client-b-payment-01", body: "Payment for phase 1.",
			debit: 220000, credit: 220000, debAcc: bank, credAcc: ar},
		{date: day(44), payee: "Amazon", slug: "amazon-desk-mat", body: "Desk mat.",
			debit: 3200, credit: 3200, debAcc: supplies, credAcc: bank},
		{date: day(47), payee: "ATM", slug: "atm-withdrawal-02", body: "Cash top-up.",
			debit: 10000, credit: 10000, debAcc: cash, credAcc: bank},
		{date: day(50), payee: "Starbucks", slug: "starbucks-followup", body: "Client check-in.",
			debit: 620, credit: 620, debAcc: supplies, credAcc: cash},
		{date: day(52), payee: "ClientC", slug: "client-c-invoice-01", body: "Small engagement for ClientC.",
			debit: 60000, credit: 60000, debAcc: ar, credAcc: sales},
		{date: day(55), payee: "Amazon", slug: "amazon-headphones", body: "Noise-cancel headphones.",
			debit: 14800, credit: 14800, debAcc: supplies, credAcc: bank},
		{date: day(58), payee: "ClientA", slug: "client-a-payment-02", body: "Payment for invoice 02.",
			debit: 90000, credit: 90000, debAcc: bank, credAcc: ar},
		{date: day(60), payee: "Daiso", slug: "daiso-binders", body: "Binders for archive.",
			debit: 880, credit: 880, debAcc: supplies, credAcc: cash},

		// --- Month 3: steady, a couple late payments
		{date: day(63), payee: "ClientB", slug: "client-b-invoice-02", body: "Phase 2 of ClientB project.",
			debit: 180000, credit: 180000, debAcc: ar, credAcc: sales},
		{date: day(65), payee: "ClientC", slug: "client-c-payment-01", body: "Payment for ClientC.",
			debit: 60000, credit: 60000, debAcc: bank, credAcc: ar},
		{date: day(67), payee: "Konbini", slug: "konbini-scanning", body: "Document scanning.",
			debit: 450, credit: 450, debAcc: supplies, credAcc: cash},
		{date: day(70), payee: "Amazon", slug: "amazon-monitor-arm", body: "Monitor arm mount.",
			debit: 5400, credit: 5400, debAcc: supplies, credAcc: bank},
		{date: day(72), payee: "ClientA", slug: "client-a-invoice-03", body: "ClientA retainer bump.",
			debit: 110000, credit: 110000, debAcc: ar, credAcc: sales},
		{date: day(74), payee: "ATM", slug: "atm-withdrawal-03", body: "Monthly cash replenish.",
			debit: 15000, credit: 15000, debAcc: cash, credAcc: bank},
		{date: day(77), payee: "Amazon", slug: "amazon-label-printer", body: "Label printer.",
			debit: 6900, credit: 6900, debAcc: supplies, credAcc: bank},
		{date: day(80), payee: "ClientB", slug: "client-b-payment-02", body: "Payment for phase 2.",
			debit: 180000, credit: 180000, debAcc: bank, credAcc: ar},
		{date: day(82), payee: "Starbucks", slug: "starbucks-eow", body: "End-of-week wind-down.",
			debit: 540, credit: 540, debAcc: supplies, credAcc: cash},
		{date: day(84), payee: "Daiso", slug: "daiso-cleaning", body: "Cleaning supplies.",
			debit: 1100, credit: 1100, debAcc: supplies, credAcc: cash},
		{date: day(86), payee: "ClientD", slug: "client-d-invoice-01", body: "Small audit engagement.",
			debit: 45000, credit: 45000, debAcc: ar, credAcc: sales},
		{date: day(88), payee: "Amazon", slug: "amazon-cable-organizer", body: "Cable organizer.",
			debit: 1400, credit: 1400, debAcc: supplies, credAcc: bank},
		{date: day(90), payee: "ClientA", slug: "client-a-payment-03", body: "Payment for retainer bump.",
			debit: 110000, credit: 110000, debAcc: bank, credAcc: ar},
		{date: day(92), payee: "Konbini", slug: "konbini-copies", body: "Contract copies.",
			debit: 260, credit: 260, debAcc: supplies, credAcc: cash},
		{date: day(94), payee: "ClientD", slug: "client-d-payment-01", body: "Payment from ClientD.",
			debit: 45000, credit: 45000, debAcc: bank, credAcc: ar},
		{date: day(96), payee: "Amazon", slug: "amazon-stickynote", body: "Sticky notes, misc.",
			debit: 980, credit: 980, debAcc: supplies, credAcc: bank},
		{date: day(98), payee: "Daiso", slug: "daiso-highlighters", body: "Highlighters.",
			debit: 330, credit: 330, debAcc: supplies, credAcc: cash},
	}
	return localizeSample(entries, region)
}

// samplePayeesOutsideJP maps the two Japan-only payees of the demo to a
// local equivalent, with the filename slug prefix that goes with each.
var samplePayeesOutsideJP = map[string]struct{ payee, slug string }{
	"Daiso":   {"Staples", "staples"},
	"Konbini": {"FedEx Office", "fedex-office"},
}

// localizeSample swaps the Japan-only payees for a non-JP book, so a demo
// book outside Japan does not read as a Japanese one. Everything else in
// the dataset is region-neutral already.
func localizeSample(entries []sampleEntry, region string) []sampleEntry {
	if region == "JP" {
		return entries
	}
	for i, e := range entries {
		sub, ok := samplePayeesOutsideJP[e.payee]
		if !ok {
			continue
		}
		entries[i].payee = sub.payee
		entries[i].slug = sub.slug + strings.TrimPrefix(e.slug, strings.ToLower(e.payee))
		if e.body == "Convenience-store printing." {
			entries[i].body = "Print-shop printing."
		}
	}
	return entries
}

// writeSampleJournal renders one sampleEntry to its canonical
// journals/YYYY-MM/<date>-<slug>.md path. Status is `posted` so the
// demo book looks "settled" rather than in-progress.
func writeSampleJournal(root string, e sampleEntry, scale int) error {
	d, err := time.Parse("2006-01-02", e.date)
	if err != nil {
		return fmt.Errorf("sample entry %s: bad date %q: %w", e.slug, e.date, err)
	}
	dir := filepath.Join(root, filepath.FromSlash(CanonicalJournalDir(d)))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	name := fmt.Sprintf("%s-%s.md", e.date, e.slug)
	target := filepath.Join(dir, name)
	tags := ""
	if len(e.tags) > 0 {
		tags = "tags:\n"
		for _, t := range e.tags {
			tags += fmt.Sprintf("  - %s\n", t)
		}
	}
	content := fmt.Sprintf(`---
schema_version: 1
date: %s
payee: %s
status: posted
%slines:
  - account: %s
    debit: %s
  - account: %s
    credit: %s
---

%s
`, e.date, e.payee, tags, e.debAcc, FormatDecimalAmount(e.debit, scale),
		e.credAcc, FormatDecimalAmount(e.credit, scale), e.body)
	return os.WriteFile(target, []byte(content), 0o644)
}
