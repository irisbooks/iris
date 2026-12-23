package main

import (
	jsonv2 "encoding/json/v2"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"time"

	"github.com/irisbooks/iris/analytics"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booksync"
)

// silenceCapture runs fn with its output discarded and its diagnostics
// kept in *errOut, for tests asserting on error guidance text.
func silenceCapture(t *testing.T, errOut *string, fn func(*env) int) int {
	t.Helper()
	var diagnostics strings.Builder
	code := fn(captured(io.Discard, &diagnostics))
	*errOut = diagnostics.String()
	return code
}

// yearendTestBook inits the FY2025 book of "acme" with FY2025 activity:
// capital 100000 into the bank, a 30000 sale. Closing position: bank
// 130000, 元入金 100000, net income 30000.
func yearendTestBook(t *testing.T) string {
	t.Helper()
	bookPath := filepath.Join(t.TempDir(), "acme-2025")
	if code := silence(t, func(e *env) int {
		return cmdInit(e, []string{"--region", "JP", "--name", "Acme", "--fiscal-year", "2025", bookPath})
	}); code != 0 {
		t.Fatalf("init: %d", code)
	}
	writeJournal(t, filepath.Join(bookPath, "journals/2025-01/j001.md"), `---
schema_version: 1
date: 2025-01-05
payee: Owner
status: posted
lines:
  - account: 資産:普通預金
    debit: 100000
  - account: 資本:元入金
    credit: 100000
---
Capital.
`)
	writeJournal(t, filepath.Join(bookPath, "journals/2025-06/j002.md"), `---
schema_version: 1
date: 2025-06-10
payee: Client
status: posted
lines:
  - account: 資産:普通預金
    debit: 30000
  - account: 収益:売上高
    credit: 30000
---
Sale.
`)
	return bookPath
}

const lateExpense2025 = `---
schema_version: 1
date: 2025-12-20
payee: LateExpense
status: posted
lines:
  - account: 費用:消耗品費
    debit: 5000
  - account: 資産:普通預金
    credit: 5000
---
Found in January.
`

// nextBook is where yearendTestBook's FY2026 book lands by default.
func nextBook(bookPath string) string {
	return filepath.Join(filepath.Dir(bookPath), "acme-2026")
}

func readOpeningEntry(t *testing.T, bookPath string) (book.Journal, []byte) {
	t.Helper()
	rel := "journals/2026-01/0000-opening-balances.md"
	raw, err := os.ReadFile(filepath.Join(bookPath, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("opening entry not written: %v", err)
	}
	units, err := book.LoadUnits(bookPath)
	if err != nil {
		t.Fatal(err)
	}
	j, err := book.ParseJournalBytes(rel, raw, 0, units)
	if err != nil {
		t.Fatalf("parse opening entry: %v", err)
	}
	return j, raw
}

func runYearend(t *testing.T, args ...string) int {
	t.Helper()
	return silence(t, func(e *env) int { return cmdYearend(e, args) })
}

func TestYearend_CreatesNextBook(t *testing.T) {
	bookPath := yearendTestBook(t)
	contract := "# Owner contract\nKeep my handoff instructions.\n"
	if err := os.WriteFile(filepath.Join(bookPath, book.FileAgents), []byte(contract), 0644); err != nil {
		t.Fatal(err)
	}
	if err := recordTrustedOverlay(bookPath, "layer-sha"); err != nil {
		t.Fatal(err)
	}
	if code := runYearend(t, bookPath); code != 0 {
		t.Fatalf("yearend: exit %d", code)
	}
	next := nextBook(bookPath)
	if body, err := os.ReadFile(filepath.Join(next, book.FileAgents)); err != nil || string(body) != contract {
		t.Fatalf("year-end changed the owner contract: %v", err)
	}
	// The layer is copied unchanged, so this user's trust carries to the new
	// folder through the user record, not a file inside the book.
	if !isTrustedOverlay(next, "layer-sha") {
		t.Error("year-end dropped this user's layer trust")
	}
	if _, err := os.Stat(filepath.Join(next, ".iris", "trusted-overlays")); err == nil {
		t.Error("year-end wrote a trust file into the book")
	}

	oldCfg, err := book.ParseConfigFile(filepath.Join(bookPath, book.FileBook))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := book.ParseConfigFile(filepath.Join(next, book.FileBook))
	if err != nil {
		t.Fatalf("next book has no readable book.yaml: %v", err)
	}
	if cfg.FiscalYear != 2026 || cfg.Name != "Acme" {
		t.Errorf("next book.yaml: fiscal_year %d name %q; want 2026 / Acme", cfg.FiscalYear, cfg.Name)
	}
	if cfg.BookID == "" || cfg.BookID == oldCfg.BookID {
		t.Errorf("next book id = %q; want its own local id (old %q)", cfg.BookID, oldCfg.BookID)
	}
	for _, rel := range []string{book.FileChart, book.FileRules, book.FileAgents, book.FileClaude, book.FileDecisions, book.FileTodos} {
		if _, err := os.Stat(filepath.Join(next, filepath.FromSlash(rel))); err != nil {
			t.Errorf("%s not carried: %v", rel, err)
		}
	}

	j, _ := readOpeningEntry(t, next)
	if !j.HasTag(book.TagOpeningBalance) {
		t.Errorf("tags = %v; want %q", j.Tags, book.TagOpeningBalance)
	}
	if got := j.Date.Format("2006-01-02"); got != "2026-01-01" {
		t.Errorf("date = %s; want 2026-01-01 (FY2026 start)", got)
	}
	// The payee is in the book's language (this one's is ja), never mixed.
	if j.Payee != "期首残高（FY2025 から繰越）" {
		t.Errorf("payee = %q; want the Japanese label", j.Payee)
	}
	var bank, owner int64
	for _, l := range j.Lines {
		switch l.Account {
		case "資産:普通預金":
			bank = l.Debit
		case "資本:元入金":
			owner = l.Credit
		}
	}
	if bank != 130000 {
		t.Errorf("bank carried = %d; want 130000", bank)
	}
	// 元入金 100000 posted + 30000 net income folded into the sole equity.
	if owner != 130000 {
		t.Errorf("equity carried = %d; want 130000 (100000 + 30000 folded)", owner)
	}

	// The old book keeps its year and gets no opening entry of its own.
	if _, err := os.Stat(filepath.Join(bookPath, "journals/2025-06/j002.md")); err != nil {
		t.Errorf("FY2025 entry left the old book: %v", err)
	}
	if _, err := os.Stat(filepath.Join(bookPath, "journals/2026-01/0000-opening-balances.md")); err == nil {
		t.Error("opening entry was written into the old book")
	}
	// Earlier-year entries are not copied.
	if _, err := os.Stat(filepath.Join(next, "journals/2025-06/j002.md")); err == nil {
		t.Error("an FY2025 entry was copied into the FY2026 book")
	}
}

// Everything that can stop the run is found before either book changes: a
// preview writes nothing, and an asset that can't be carried stops the run
// before any entry has moved.
func TestYearend_ChangesNothingUnlessItCanFinish(t *testing.T) {
	bookPath := yearendTestBook(t)
	writeJournal(t, filepath.Join(bookPath, "journals/2026-01/2026-01-10-cafe-j001.md"), `---
schema_version: 1
date: 2026-01-10
payee: Cafe
status: draft
lines:
  - account: 費用:消耗品費
    debit: 800
  - account: 資産:普通預金
    credit: 800
---
`)
	before := receiptSourceSnapshot(t, bookPath)
	unchanged := func(when string) {
		t.Helper()
		if after := receiptSourceSnapshot(t, bookPath); !maps.Equal(before, after) {
			t.Fatalf("%s changed this year's book", when)
		}
		if _, err := os.Stat(nextBook(bookPath)); !os.IsNotExist(err) {
			t.Fatalf("%s made the next book: %v", when, err)
		}
	}
	if code := runYearend(t, "--dry-run", bookPath); code != 0 {
		t.Fatalf("dry run: exit %d", code)
	}
	unchanged("a preview")

	writeJournal(t, filepath.Join(bookPath, "assets/broken.md"), "---\nname: Broken\n---\n")
	before = receiptSourceSnapshot(t, bookPath)
	var stderr string
	if code := silenceCapture(t, &stderr, func(e *env) int { return cmdYearend(e, []string{bookPath}) }); code != 1 || !strings.Contains(stderr, "broken.md") {
		t.Fatalf("a broken asset: exit %d, %q", code, stderr)
	}
	unchanged("a refused run")
}

func TestYearend_MovesNewYearEntries(t *testing.T) {
	bookPath := yearendTestBook(t)
	if err := os.WriteFile(filepath.Join(bookPath, "raw", "receipt-0110.pdf"), []byte("%PDF-1.4 receipt"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeJournal(t, filepath.Join(bookPath, "journals/2026-01/2026-01-10-cafe-j001.md"), `---
schema_version: 1
date: 2026-01-10
payee: Cafe
status: draft
attachments:
  - path: raw/receipt-0110.pdf
    type: receipt
lines:
  - account: 費用:消耗品費
    debit: 800
  - account: 資産:普通預金
    credit: 800
---
Recorded before the close.
`)
	// An entry in a free-form folder moves under its month, keeping the
	// folder below it.
	writeJournal(t, filepath.Join(bookPath, "journals/vendors/2026-02-03-shop-j001.md"), `---
schema_version: 1
date: 2026-02-03
payee: Shop
status: posted
lines:
  - account: 費用:消耗品費
    debit: 1200
  - account: 資産:普通預金
    credit: 1200
---
`)
	if code := runYearend(t, bookPath); code != 0 {
		t.Fatalf("yearend: exit %d", code)
	}
	next := nextBook(bookPath)
	for _, rel := range []string{"journals/2026-01/2026-01-10-cafe-j001.md", "journals/2026-02/vendors/2026-02-03-shop-j001.md", "raw/receipt-0110.pdf"} {
		if _, err := os.Stat(filepath.Join(next, filepath.FromSlash(rel))); err != nil {
			t.Errorf("%s not in the next book: %v", rel, err)
		}
	}
	for _, rel := range []string{"journals/2026-01/2026-01-10-cafe-j001.md", "journals/vendors/2026-02-03-shop-j001.md"} {
		if _, err := os.Stat(filepath.Join(bookPath, filepath.FromSlash(rel))); err == nil {
			t.Errorf("%s still in the old book", rel)
		}
	}
	// The cited receipt stays where the old book's history has it.
	if _, err := os.Stat(filepath.Join(bookPath, "raw", "receipt-0110.pdf")); err != nil {
		t.Errorf("raw file removed from the old book: %v", err)
	}
	// Moving the new-year entries out doesn't change the carried balances.
	j, _ := readOpeningEntry(t, next)
	for _, l := range j.Lines {
		if l.Account == "資産:普通預金" && l.Debit != 130000 {
			t.Errorf("bank carried = %d; want 130000", l.Debit)
		}
	}
}

// An entry whose place the next book has already filled with a different file
// stays here, and the run says so and fails.
func TestYearend_KeepsAnEntryTheNextBookHasDifferently(t *testing.T) {
	bookPath := yearendTestBook(t)
	if code := runYearend(t, bookPath); code != 0 {
		t.Fatalf("yearend: exit %d", code)
	}
	rel := "journals/2026-01/2026-01-10-cafe-j001.md"
	entry := func(amount string) string {
		return "---\nschema_version: 1\ndate: 2026-01-10\npayee: Cafe\nstatus: posted\nlines:\n  - account: 費用:消耗品費\n    debit: " + amount +
			"\n  - account: 資産:普通預金\n    credit: " + amount + "\n---\n"
	}
	here, there := filepath.Join(bookPath, rel), filepath.Join(nextBook(bookPath), rel)
	writeJournal(t, here, entry("800"))
	writeJournal(t, there, entry("900"))
	var stderr string
	if code := silenceCapture(t, &stderr, func(e *env) int { return cmdYearend(e, []string{bookPath}) }); code != 1 || !strings.Contains(stderr, "not moved: "+rel) {
		t.Fatalf("exit %d, %q", code, stderr)
	}
	for path, want := range map[string]string{here: entry("800"), there: entry("900")} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("%s changed: %v\n%s", path, err, got)
		}
	}
}

const openingEntry2026 = `---
schema_version: 1
date: 2026-01-01
payee: Balances brought forward
status: posted
tags: [opening-balance]
lines:
  - account: 資産:普通預金
    debit: 70000
  - account: 資本:元入金
    credit: 70000
---
Typed from last year's statement.
`

// With nothing to carry no opening entry is generated, so one written by hand
// is the only record of the balances: it moves like any other entry.
func TestYearend_MovesAnOpeningEntryNothingReplaces(t *testing.T) {
	bookPath := yearendTestBook(t)
	if err := os.RemoveAll(filepath.Join(bookPath, "journals")); err != nil {
		t.Fatal(err)
	}
	rel := "journals/2026-01/opening.md"
	writeJournal(t, filepath.Join(bookPath, rel), openingEntry2026)
	if got := yearendPreviewOf(t, bookPath); got.JournalsToMove != 1 || len(got.JournalsToRemove) != 0 {
		t.Errorf("preview moves %d, removes %q; want 1 and none", got.JournalsToMove, got.JournalsToRemove)
	}
	if code := runYearend(t, bookPath); code != 0 {
		t.Fatalf("yearend: exit %d", code)
	}
	if got, err := os.ReadFile(filepath.Join(nextBook(bookPath), rel)); err != nil || string(got) != openingEntry2026 {
		t.Fatalf("the opening entry didn't reach the next book: %v\n%s", err, got)
	}
	if _, err := os.Stat(filepath.Join(bookPath, rel)); !os.IsNotExist(err) {
		t.Errorf("the opening entry is still in this book: %v", err)
	}
}

// When balances carry, the generated entry replaces a hand-written one, and
// the preview names what the run will remove.
func TestYearend_PreviewsTheOpeningEntryItRemoves(t *testing.T) {
	bookPath := yearendTestBook(t)
	rel := "journals/2026-01/opening.md"
	writeJournal(t, filepath.Join(bookPath, rel), openingEntry2026)
	if got := yearendPreviewOf(t, bookPath); got.JournalsToMove != 0 || len(got.JournalsToRemove) != 1 || got.JournalsToRemove[0] != rel {
		t.Errorf("preview moves %d, removes %q; want 0 and %s", got.JournalsToMove, got.JournalsToRemove, rel)
	}
	if code := runYearend(t, bookPath); code != 0 {
		t.Fatalf("yearend: exit %d", code)
	}
	for _, root := range []string{bookPath, nextBook(bookPath)} {
		if _, err := os.Stat(filepath.Join(root, rel)); !os.IsNotExist(err) {
			t.Errorf("%s still holds %s: %v", root, rel, err)
		}
	}
	readOpeningEntry(t, nextBook(bookPath))
}

func yearendPreviewOf(t *testing.T, bookPath string) yearendPreview {
	t.Helper()
	out := captureStdout(t, func(e *env) int { return cmdYearend(e, []string{"--dry-run", "--json", bookPath}) })
	var got yearendPreview
	if err := jsonv2.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return got
}

// A year-end moves files between two books, so it runs beside no sync of
// either; a preview writes nothing and needs neither lock.
func TestYearend_TakesBothSyncLocks(t *testing.T) {
	bookPath := yearendTestBook(t)
	if code := runYearend(t, bookPath); code != 0 {
		t.Fatalf("yearend: exit %d", code)
	}
	writeJournal(t, filepath.Join(bookPath, "journals/2025-12/late.md"), lateExpense2025)
	next := nextBook(bookPath)
	for _, root := range []string{bookPath, next} {
		unlock, err := booksync.Lock(root)
		if err != nil {
			t.Fatal(err)
		}
		before := []map[string]string{receiptSourceSnapshot(t, bookPath), receiptSourceSnapshot(t, next)}
		if code := runYearend(t, bookPath); code != 1 {
			t.Errorf("with %s locked: exit %d; want 1", root, code)
		}
		if after := []map[string]string{receiptSourceSnapshot(t, bookPath), receiptSourceSnapshot(t, next)}; !reflect.DeepEqual(before, after) {
			t.Errorf("with %s locked: the run wrote", root)
		}
		if code := runYearend(t, "--dry-run", bookPath); code != 0 {
			t.Errorf("with %s locked: preview exit %d", root, code)
		}
		unlock()
	}
	if code := runYearend(t, bookPath); code != 0 {
		t.Fatalf("the locks were released, yet yearend: exit %d", code)
	}
}

// What a run writes is planned from the files as they are under the locks, not
// as they were when it was first worked out.
func TestYearend_PlansAgainUnderTheLocks(t *testing.T) {
	bookPath := yearendTestBook(t)
	cfg := readBookConfig(t, bookPath)
	journals, chart, entry, ok, err := yearendClosing(bookPath, cfg, 2025)
	if err != nil {
		t.Fatal(err)
	}
	planned, err := planYearend(bookPath, cfg, journals, chart, 2025, entry, ok, nextBookOptions{})
	if err != nil {
		t.Fatal(err)
	}
	writeJournal(t, filepath.Join(bookPath, "journals/2025-12/late.md"), lateExpense2025)
	if _, _, err := applyYearend(captured(io.Discard, io.Discard), planned, nextBookOptions{}); err != nil {
		t.Fatal(err)
	}
	opening, _ := readOpeningEntry(t, nextBook(bookPath))
	for _, l := range opening.Lines {
		if l.Account == "資産:普通預金" && l.Debit != 125000 {
			t.Errorf("bank carried = %d; want 125000, with the late expense", l.Debit)
		}
	}
}

func TestYearend_RerunRefreshesNextBook(t *testing.T) {
	bookPath := yearendTestBook(t)
	if code := runYearend(t, bookPath); code != 0 {
		t.Fatalf("yearend: exit %d", code)
	}
	next := nextBook(bookPath)
	_, first := readOpeningEntry(t, next)

	// Identical rerun: byte-identical, exit 0.
	if code := runYearend(t, "--to", next, bookPath); code != 0 {
		t.Fatalf("rerun: exit %d", code)
	}
	if _, second := readOpeningEntry(t, next); string(first) != string(second) {
		t.Error("no-op rerun rewrote the entry")
	}

	// The new book owns its config now: a rerun must not overwrite it.
	chart := filepath.Join(next, book.FileChart)
	edited := []byte("schema_version: 1\naccounts: []\n# edited in the FY2026 book\n")
	if err := os.WriteFile(chart, edited, 0o644); err != nil {
		t.Fatal(err)
	}

	// Amend FY2025 while FY2026 is still open: the rerun updates the
	// entry — late corrections flow into the not-yet-filed next year.
	writeJournal(t, filepath.Join(bookPath, "journals/2025-12/j003.md"), lateExpense2025)
	if code := runYearend(t, "--to", next, bookPath); code != 0 {
		t.Fatalf("rerun after amendment: exit %d", code)
	}
	j, _ := readOpeningEntry(t, next)
	for _, l := range j.Lines {
		if l.Account == "資産:普通預金" && l.Debit != 125000 {
			t.Errorf("bank carried = %d; want 125000 after the late expense", l.Debit)
		}
	}
	if got, _ := os.ReadFile(chart); string(got) != string(edited) {
		t.Error("rerun overwrote the next book's chart")
	}
}

func TestYearend_CarriesHeldAssetsOnly(t *testing.T) {
	bookPath := yearendTestBook(t)
	asset := func(name, extra string) string {
		return `---
schema_version: 1
name: "` + name + `"
acquisition_date: 2025-04-15
acquisition_cost: 480000
salvage_value: 1
useful_life_months: 48
method: straight_line
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
acquisition_journal: "[[2025-04-15-apple-j001]]"
` + extra + `---
Bought for the studio.
`
	}
	writeJournal(t, filepath.Join(bookPath, "assets/2025/macbook.md"), asset("MacBook", ""))
	writeJournal(t, filepath.Join(bookPath, "assets/2025/camera.md"), asset("Camera", "disposal:\n  date: 2025-11-30\n  proceeds: 100000\n"))
	if code := runYearend(t, bookPath); code != 0 {
		t.Fatalf("yearend: exit %d", code)
	}
	next := nextBook(bookPath)
	body, err := os.ReadFile(filepath.Join(next, "assets/2025/macbook.md"))
	if err != nil {
		t.Fatalf("held asset not carried: %v", err)
	}
	if strings.Contains(string(body), "acquisition_journal") {
		t.Errorf("carried asset still points at the old book's journal:\n%s", body)
	}
	if !strings.Contains(string(body), "useful_life_months: 48") || !strings.Contains(string(body), "Bought for the studio.") {
		t.Errorf("carried asset lost content:\n%s", body)
	}
	if _, err := os.Stat(filepath.Join(next, "assets/2025/camera.md")); err == nil {
		t.Error("an asset disposed of in FY2025 was carried")
	}
}

func TestYearend_CarriesUnitQuantities(t *testing.T) {
	bookPath := yearendTestBook(t)
	// Declare the denomination this book uses; new books have no starter units.
	cfgFile, err := os.OpenFile(filepath.Join(bookPath, book.FileBook), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := cfgFile.WriteString("\nunits:\n  - symbol: USD\n    scale: 2\n")
	closeErr := cfgFile.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("declare USD: write=%v close=%v", writeErr, closeErr)
	}
	writeJournal(t, filepath.Join(bookPath, "journals/2025-03/j004.md"), `---
schema_version: 1
date: 2025-03-01
payee: Owner
status: posted
lines:
  - account: 資産:普通預金
    debit: 15000
    quantity: 100.00
    unit: USD
  - account: 資本:元入金
    credit: 15000
---
Dollars.
`)
	if code := runYearend(t, bookPath); code != 0 {
		t.Fatalf("yearend: exit %d", code)
	}
	j, _ := readOpeningEntry(t, nextBook(bookPath))
	var usd, jpy *book.JournalLine
	for i := range j.Lines {
		if j.Lines[i].Account != "資産:普通預金" {
			continue
		}
		if j.Lines[i].Unit == "USD" {
			usd = &j.Lines[i]
		} else {
			jpy = &j.Lines[i]
		}
	}
	if usd == nil || usd.Quantity != 10000 || usd.Debit != 15000 {
		t.Fatalf("USD line = %+v; want quantity 100.00 (10000 scaled) carrying 15000", usd)
	}
	if jpy == nil || jpy.Debit != 130000 {
		t.Fatalf("residual line = %+v; want 130000 without a unit", jpy)
	}
	// The next year must value identically alone and with its predecessor,
	// including cash and foreign units under this same account.
	previous, err := analytics.ReadBook(bookPath)
	if err != nil {
		t.Fatal(err)
	}
	next, err := analytics.ReadBook(nextBook(bookPath))
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Config.OpeningInventory) != 1 || next.Config.OpeningInventory[0].CarryingValueMinor == nil || *next.Config.OpeningInventory[0].CarryingValueMinor != 15000 {
		t.Fatalf("%+v", next.Config)
	}
	opening := next.Config.OpeningInventory[0]
	if opening.AcquisitionCostMinor == nil || *opening.AcquisitionCostMinor != 15000 || len(opening.Lots) != 1 || opening.Lots[0].Quantity != 10000 || opening.Lots[0].CostMinor != 15000 || opening.Lots[0].Date.Format("2006-01-02") != "2025-03-01" || opening.Lots[0].ID == "" {
		t.Fatalf("incomplete acquisition opening: %+v", opening)
	}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, books := range [][]analytics.Book{{next}, {previous, next}} {
		data, e := analytics.Compile(analytics.Input{Books: books, Currency: "JPY", GeneratedAt: at})
		if e != nil {
			t.Fatal(e)
		}
		if st := data.StatementAt(at); st.Total != 145000 {
			t.Fatalf("mixed opening changed total: %+v", st)
		}
	}
	// A new book remains usable after the previous folder is unavailable.
	if err := os.Rename(bookPath, bookPath+"-offline"); err != nil {
		t.Fatal(err)
	}
	independent, err := analytics.ReadBook(nextBook(bookPath))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := analytics.Compile(analytics.Input{Books: []analytics.Book{independent}, Currency: "JPY", GeneratedAt: at}); err != nil {
		t.Fatal(err)
	}
}

// A sale credited at its proceeds on the holding's own line leaves units
// with no money on their side. An opening entry can't carry them (validate
// refuses a unit line without money), so the close stops and names them.
func TestYearend_RefusesUnitsWithoutTheirCost(t *testing.T) {
	bookPath := yearendTestBook(t)
	cfgFile, err := os.OpenFile(filepath.Join(bookPath, book.FileBook), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := cfgFile.WriteString("\nunits:\n  - symbol: USD\n    scale: 2\n")
	closeErr := cfgFile.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("declare USD: write=%v close=%v", writeErr, closeErr)
	}
	writeJournal(t, filepath.Join(bookPath, "journals/2025-03/j004.md"), `---
schema_version: 1
date: 2025-03-01
payee: Exchange
status: posted
lines:
  - account: 資産:普通預金
    debit: 15000
    quantity: 100.00
    unit: USD
  - account: 資本:元入金
    credit: 15000
---
`)
	writeJournal(t, filepath.Join(bookPath, "journals/2025-09/j005.md"), `---
schema_version: 1
date: 2025-09-01
payee: Exchange
status: posted
lines:
  - account: 資産:普通預金
    debit: 20000
  - account: 資産:普通預金
    credit: 20000
    quantity: 50.00
    unit: USD
---
`)
	var stderr string
	if code := silenceCapture(t, &stderr, func(e *env) int { return cmdYearend(e, []string{bookPath}) }); code != 1 {
		t.Fatalf("yearend: exit %d; want 1\n%s", code, stderr)
	}
	if want := "資産:普通預金 holds 50.00 USD on the debit side, but its lines with that unit carry a credit of 5000"; !strings.Contains(stderr, want) {
		t.Fatalf("stderr = %q; want it to contain %q", stderr, want)
	}
	if _, err := os.Stat(nextBook(bookPath)); !os.IsNotExist(err) {
		t.Fatalf("the refused close made the next book: %v", err)
	}
}

func TestYearend_RequiresFiscalYear(t *testing.T) {
	bookPath := yearendTestBook(t)
	cfgPath := filepath.Join(bookPath, book.FileBook)
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	// A book without fiscal_year predates one book per year and is no
	// longer supported.
	if err := os.WriteFile(cfgPath, []byte(strings.Replace(string(raw), "fiscal_year: 2025\n", "", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := runYearend(t, bookPath); code != 2 {
		t.Errorf("yearend on a book without fiscal_year: exit %d; want 2", code)
	}
	if _, err := os.Stat(nextBook(bookPath)); err == nil {
		t.Error("a refused run created the next book")
	}
}

func TestYearend_RefusesWrongTarget(t *testing.T) {
	bookPath := yearendTestBook(t)
	other := filepath.Join(t.TempDir(), "other")
	if code := silence(t, func(e *env) int {
		return cmdInit(e, []string{"--region", "JP", "--fiscal-year", "2024", other})
	}); code != 0 {
		t.Fatalf("init other: %d", code)
	}
	if code := runYearend(t, "--to", other, bookPath); code != 2 {
		t.Errorf("yearend into an FY2024 book: exit %d; want 2", code)
	}
	// yearend takes no year: a book covers one. A year argument is refused.
	if code := runYearend(t, "2024", bookPath); code != 2 {
		t.Errorf("yearend 2024 on the FY2025 book: exit %d; want 2", code)
	}
}

func TestYearend_RefusesEntriesPastTheNextYear(t *testing.T) {
	bookPath := yearendTestBook(t)
	// A misdated FY2027 entry can't go to the FY2026 book, and moving it
	// there would put it in a book that doesn't cover it.
	writeJournal(t, filepath.Join(bookPath, "journals/2027-02/j100.md"), "---\nschema_version: 1\ndate: 2027-02-01\nstatus: draft\nlines: []\n---\n")
	if code := runYearend(t, bookPath); code != 2 {
		t.Fatalf("yearend with an FY2027 entry: exit %d; want 2", code)
	}
	if _, err := os.Stat(nextBook(bookPath)); err == nil {
		t.Error("a refused run created the next book")
	}
}

// Year-end writes last year's figures into the next book, whose P/L and
// B/S then compare with them on their own (copied, never linked).
func TestYearend_WritesPriorYearForComparisons(t *testing.T) {
	bookPath := yearendTestBook(t)
	if code := runYearend(t, bookPath); code != 0 {
		t.Fatalf("yearend: exit %d", code)
	}
	next := nextBook(bookPath)
	prior, err := book.ParsePriorYearFile(filepath.Join(next, book.FilePriorYear), 0)
	if err != nil || prior.FiscalYear != 2025 || prior.From.Format("2006-01-02") != "2025-01-01" || prior.To.Format("2006-01-02") != "2025-12-31" {
		t.Fatalf("prior-year file: %v %+v", err, prior)
	}
	writeJournal(t, filepath.Join(next, "journals/2026-06/j100.md"), `---
schema_version: 1
date: 2026-06-15
payee: Client
status: posted
lines:
  - account: 資産:普通預金
    debit: 45000
  - account: 収益:売上高
    credit: 45000
---
Sale.
`)
	var code int
	out := captureStdout(t, func(e *env) int {
		code = cmdReport(e, []string{"pl", "--json", "--from", "2026-01-01", "--to", "2026-12-31", "--compare", "prior-year", next})
		return code
	})
	var pl map[string]any
	if err := jsonv2.Unmarshal([]byte(out), &pl); err != nil || code != 0 {
		t.Fatalf("exit %d, %v: %s", code, err, out)
	}
	row := pl["income"].([]any)[0].(map[string]any)
	priorTotals := pl["prior"].(map[string]any)
	if row["net"] != "45000" || row["prior"] != "30000" || priorTotals["totalIncome"] != "30000" || priorTotals["from"] != "2025-01-01" {
		t.Fatalf("comparison: %s", out)
	}
	out = captureStdout(t, func(e *env) int {
		code = cmdReport(e, []string{"bs", "--json", "--as-of", "2026-12-31", "--compare", "prior-year", next})
		return code
	})
	var bs map[string]any
	if err := jsonv2.Unmarshal([]byte(out), &bs); err != nil || code != 0 {
		t.Fatalf("exit %d, %v: %s", code, err, out)
	}
	if asset := bs["assets"].([]any)[0].(map[string]any); asset["net"] != "175000" || asset["prior"] != "130000" {
		t.Fatalf("balance sheet comparison: %s", out)
	}
}

// iris validate ties the next book's prior-year file to its opening entry:
// as yearend wrote them they agree; an opening entry edited afterwards is
// reported against the file, without blocking the book.
func TestYearend_PriorYearTiesToOpeningEntry(t *testing.T) {
	bookPath := yearendTestBook(t)
	if code := runYearend(t, bookPath); code != 0 {
		t.Fatalf("yearend: exit %d", code)
	}
	next := nextBook(bookPath)
	priorIssues := func() []string { return validatePriorYear(t, next) }
	if got := priorIssues(); len(got) != 0 {
		t.Fatalf("as written: %q", got)
	}
	rel := "journals/2026-01/0000-opening-balances.md"
	raw, err := os.ReadFile(filepath.Join(next, rel))
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.ReplaceAll(string(raw), "130000", "120000")
	if edited == string(raw) {
		t.Fatalf("opening entry has no 130000:\n%s", raw)
	}
	writeJournal(t, filepath.Join(next, rel), edited)
	got := priorIssues()
	if len(got) != 2 || !strings.HasPrefix(got[0], "prior-year.opening-mismatch warning 資産:普通預金: 前期末の残高 ¥130,000 と期首残高の仕訳の ¥120,000") ||
		!strings.HasPrefix(got[1], "prior-year.opening-equity-mismatch warning") {
		t.Fatalf("edited entry: %q", got)
	}
}

// validatePriorYear is what iris validate reports about a book's
// config/prior-year.yaml: code, severity and message.
func validatePriorYear(t *testing.T, bookPath string) []string {
	t.Helper()
	output := captureStdout(t, func(e *env) int { cmdValidate(e, []string{"--json", bookPath}); return 0 })
	var validation validateBody
	if err := jsonv2.Unmarshal([]byte(output), &validation); err != nil {
		t.Fatal(err, output)
	}
	var got []string
	for _, issue := range validation.Issues {
		if issue.File == book.FilePriorYear {
			got = append(got, string(issue.Code)+" "+issue.Severity+" "+issue.Message)
		}
	}
	return got
}

// The owner's draws and contributions start each year at zero: yearend
// folds their balances into the owner's capital, as on paper, and the
// prior-year file ties to that opening entry, and to one an older release
// wrote that carried them.
func TestYearend_FoldsOwnerAccountsIntoCapital(t *testing.T) {
	bookPath := yearendTestBook(t)
	chartPath := filepath.Join(bookPath, book.FileChart)
	chart, err := os.ReadFile(chartPath)
	if err != nil {
		t.Fatal(err)
	}
	chart = append(chart, []byte(`
  - path: 資産:事業主貸
    type: asset
    owner: true
  - path: 負債:事業主借
    type: liability
    owner: true
`)...)
	if err := os.WriteFile(chartPath, chart, 0o644); err != nil {
		t.Fatal(err)
	}
	writeJournal(t, filepath.Join(bookPath, "journals/2025-07/j003.md"), `---
schema_version: 1
date: 2025-07-25
payee: Owner
status: posted
lines:
  - account: 資産:事業主貸
    debit: 20000
  - account: 資産:普通預金
    credit: 20000
---
Living expenses.
`)
	writeJournal(t, filepath.Join(bookPath, "journals/2025-08/j004.md"), `---
schema_version: 1
date: 2025-08-03
payee: Owner
status: posted
lines:
  - account: 資産:普通預金
    debit: 5000
  - account: 負債:事業主借
    credit: 5000
---
Paid from the owner's own account.
`)
	if code := runYearend(t, bookPath); code != 0 {
		t.Fatalf("yearend: exit %d", code)
	}
	next := nextBook(bookPath)
	j, raw := readOpeningEntry(t, next)
	got := map[string]int64{}
	for _, l := range j.Lines {
		got[l.Account] += l.Debit - l.Credit
	}
	// Bank 100000 + 30000 − 20000 + 5000; capital 100000 + profit 30000 −
	// draws 20000 + contributions 5000.
	want := map[string]int64{"資産:普通預金": 115000, "資本:元入金": -115000}
	if len(got) != len(want) || got["資産:普通預金"] != want["資産:普通預金"] || got["資本:元入金"] != want["資本:元入金"] {
		t.Fatalf("opening entry lines = %v; want %v\n%s", got, want, raw)
	}
	if issues := validatePriorYear(t, next); len(issues) != 0 {
		t.Fatalf("prior-year file against the folded opening: %q", issues)
	}

	// An opening entry that carried the owner's accounts still ties: they
	// count in the equity total on both sides.
	carried := `---
schema_version: 1
date: 2026-01-01
payee: Opening balances
status: posted
tags: [opening-balance]
lines:
  - account: 資産:普通預金
    debit: 115000
  - account: 資産:事業主貸
    debit: 20000
  - account: 負債:事業主借
    credit: 5000
  - account: 資本:元入金
    credit: 130000
---
`
	writeJournal(t, filepath.Join(next, "journals/2026-01/0000-opening-balances.md"), carried)
	if issues := validatePriorYear(t, next); len(issues) != 0 {
		t.Fatalf("prior-year file against a carried opening: %q", issues)
	}
}

// scaffoldNextBook makes the FY fiscalYear book of the book at source, as
// `iris yearend --local` does.
func scaffoldNextBook(source, target string, fiscalYear int, o nextBookOptions) error {
	cfg, err := book.ParseConfigFile(filepath.Join(source, book.FileBook))
	if err != nil {
		return err
	}
	journals, chart, entry, ok, err := yearendClosing(source, cfg, fiscalYear-1)
	if err != nil {
		return err
	}
	o.to, o.offline = target, true
	p, err := planYearend(source, cfg, journals, chart, fiscalYear-1, entry, ok, o)
	if err != nil {
		return err
	}
	_, err = p.Apply()
	return err
}
