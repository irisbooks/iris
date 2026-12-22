package main

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/overlay"
)

// writeFixtureAssetBook builds a minimal book on disk: book.yaml with
// JPY/scale=0, a chart with the three accounts the asset references,
// and a single MacBook asset acquired 2026-04-15 with 48 months
// straight-line depreciation.
func writeFixtureAssetBook(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	bookPath := filepath.Join(tmp, "book")
	mustMkdir(t, filepath.Join(bookPath, "config"))
	mustMkdir(t, filepath.Join(bookPath, "assets", "2026"))

	mustWrite(t, filepath.Join(bookPath, "config", "book.yaml"), `schema_version: 1
book_id: lb_01arz3ndektsv4rrffq69g5fav
name: AssetTest
region: JP
language: ja
currency: JPY
scale: 0
fiscal_start_month: 1
created_at: 2026-04-01T00:00:00Z
`)
	mustWrite(t, filepath.Join(bookPath, "config", "chart-of-accounts.yaml"), `schema_version: 1
accounts:
  - path: "資産:工具器具備品"
    type: asset
  - path: "資産:減価償却累計額"
    type: asset
  - path: "費用:減価償却費"
    type: expense
`)
	mustWrite(t, filepath.Join(bookPath, "assets", "2026", "macbook.md"), `---
schema_version: 1
name: "MacBook Pro 16"
acquisition_date: 2026-04-15
acquisition_cost: 480000
salvage_value: 1
useful_life_months: 48
method: straight_line
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
---
`)
	return bookPath
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestAssetDepreciate_WritesWorkingJournal(t *testing.T) {
	bookPath := writeFixtureAssetBook(t)

	if code := silence(t, func(e *env) int {
		return cmdAsset(e, []string{"depreciate", "--apply", "--month", "2026-04", bookPath})
	}); code != 0 {
		t.Fatalf("depreciate exit code = %d, want 0", code)
	}

	journalPath := filepath.Join(bookPath, "journals", "2026-04", "auto", "dep-macbook.md")
	body, err := os.ReadFile(journalPath)
	if err != nil {
		t.Fatalf("expected journal at %s: %v", journalPath, err)
	}
	s := string(body)
	if !strings.Contains(s, "status: draft") {
		t.Errorf("journal missing status: draft\n%s", s)
	}
	if !strings.Contains(s, "auto-depreciation") {
		t.Errorf("journal missing auto-depreciation tag\n%s", s)
	}
	if !strings.Contains(s, "[[macbook]]") {
		t.Errorf("journal body missing asset wikilink\n%s", s)
	}
	// 480000 - 1 = 479999 / 48 = 9999 base; first month = 9999.
	if !strings.Contains(s, "debit: 9999") {
		t.Errorf("journal missing expected debit 9999\n%s", s)
	}
	if !strings.Contains(s, "credit: 9999") {
		t.Errorf("journal missing expected credit 9999\n%s", s)
	}
	if !strings.Contains(s, "費用:減価償却費") {
		t.Errorf("journal missing expense account reference\n%s", s)
	}
	if !strings.Contains(s, "資産:減価償却累計額") {
		t.Errorf("journal missing accumulated account reference\n%s", s)
	}
}

func TestAssetDepreciate_SkipsExistingFile(t *testing.T) {
	bookPath := writeFixtureAssetBook(t)
	if code := silence(t, func(e *env) int {
		return cmdAsset(e, []string{"depreciate", "--apply", "--month", "2026-04", bookPath})
	}); code != 0 {
		t.Fatalf("first run failed: %d", code)
	}
	journalPath := filepath.Join(bookPath, "journals", "2026-04", "auto", "dep-macbook.md")
	stat1, _ := os.Stat(journalPath)
	// Second invocation must not overwrite.
	if code := silence(t, func(e *env) int {
		return cmdAsset(e, []string{"depreciate", "--apply", "--month", "2026-04", bookPath})
	}); code != 0 {
		t.Fatalf("second run failed: %d", code)
	}
	stat2, _ := os.Stat(journalPath)
	if stat1.ModTime() != stat2.ModTime() {
		t.Errorf("second run overwrote existing journal (mtime changed)")
	}
}

// TestAssetDepreciate_AprilStartFilesUnderCalendarMonth confirms canonical
// placement on a 4月始まり book: --month 2027-02 files under its own
// calendar month, journals/2027-02/, with no fiscal-year folder.
func TestAssetDepreciate_AprilStartFilesUnderCalendarMonth(t *testing.T) {
	bookPath := writeFixtureAssetBook(t)
	yaml, err := os.ReadFile(filepath.Join(bookPath, "config", "book.yaml"))
	if err != nil {
		t.Fatalf("read book.yaml: %v", err)
	}
	mustWrite(t, filepath.Join(bookPath, "config", "book.yaml"),
		strings.Replace(string(yaml), "fiscal_start_month: 1", "fiscal_start_month: 4", 1))

	if code := silence(t, func(e *env) int {
		return cmdAsset(e, []string{"depreciate", "--apply", "--month", "2027-02", bookPath})
	}); code != 0 {
		t.Fatalf("depreciate exit code = %d, want 0", code)
	}
	want := filepath.Join(bookPath, "journals", "2027-02", "auto", "dep-macbook.md")
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("expected journal at %s: %v", want, err)
	}
	legacy := filepath.Join(bookPath, "journals", "2026", "02", "auto", "dep-macbook.md")
	if _, err := os.Stat(legacy); err == nil {
		t.Fatalf("journal filed under the fiscal-year folder %s; want journals/2027-02/", legacy)
	}
}

// A book covers one fiscal year, so --year is gone: notes written for
// earlier releases get a one-line hint and nothing is written.
func TestAssetDepreciate_YearFlagGetsHint(t *testing.T) {
	bookPath := writeFixtureAssetBook(t)
	out, stderr, code := captureCLI(t, []string{"asset", "depreciate", "--apply", "--year", "2026", bookPath})
	if code != 2 || out != "" || !strings.Contains(stderr, "--year is not needed: a book covers one fiscal year") {
		t.Fatalf("exit=%d out=%q stderr=%q", code, out, stderr)
	}
	if files, _ := filepath.Glob(filepath.Join(bookPath, "journals/*/auto/*.md")); len(files) != 0 {
		t.Fatalf("refused run wrote %v", files)
	}
}

// Annual cadence: one FY-total proposal per asset, dated the fiscal
// year's last day. Calendar-year book, asset acquired 2026-04-15 →
// FY2026 covers Apr–Dec = 9 months × 9999 = 89991.
func TestAssetDepreciate_AnnualWritesFYTotalJournal(t *testing.T) {
	bookPath := writeFixtureAssetBook(t)

	if code := silence(t, func(e *env) int {
		return cmdAsset(e, []string{"depreciate", "--apply", bookPath})
	}); code != 0 {
		t.Fatalf("depreciate --year exit code = %d, want 0", code)
	}

	journalPath := filepath.Join(bookPath, "journals", "2026-12", "auto", "dep-annual-macbook.md")
	body, err := os.ReadFile(journalPath)
	if err != nil {
		t.Fatalf("expected journal at %s: %v", journalPath, err)
	}
	s := string(body)
	if !strings.Contains(s, `date: "2026-12-31"`) {
		t.Errorf("journal not dated at FY last day\n%s", s)
	}
	if !strings.Contains(s, "status: draft") {
		t.Errorf("journal missing status: draft\n%s", s)
	}
	if !strings.Contains(s, "auto-depreciation") {
		t.Errorf("journal missing auto-depreciation tag\n%s", s)
	}
	if !strings.Contains(s, "[[macbook]]") {
		t.Errorf("journal body missing asset wikilink\n%s", s)
	}
	if !strings.Contains(s, "debit: 89991") {
		t.Errorf("journal missing expected FY-total debit 89991\n%s", s)
	}
	if !strings.Contains(s, "credit: 89991") {
		t.Errorf("journal missing expected FY-total credit 89991\n%s", s)
	}
	if !strings.Contains(s, "FY2026") {
		t.Errorf("journal missing FY label\n%s", s)
	}
}

// An expensed asset (here the JP 少額減価償却 special) is written off by
// depreciate in its acquisition year, and the export reports that write-off
// as period_dep — the figure the 決算書 depreciation table and 別表16(7) list.
// Before, the engine had no row for it: depreciate proposed nothing and
// period_dep read 0 while accumulated showed the full cost.
func TestAssetDepreciate_ExpensedWrittenOffInAcquisitionYear(t *testing.T) {
	bookPath := writeFixtureAssetBook(t)
	mustWrite(t, filepath.Join(bookPath, "assets", "2026", "monitor.md"), `---
schema_version: 1
name: "Monitor"
acquisition_date: 2026-06-10
acquisition_cost: 250000
salvage_value: 0
method: expensed
toku_rei: shoutoku_300k
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
---
`)
	if code := silence(t, func(e *env) int {
		return cmdAsset(e, []string{"depreciate", "--apply", bookPath})
	}); code != 0 {
		t.Fatalf("depreciate --year exit code = %d, want 0", code)
	}
	body, err := os.ReadFile(filepath.Join(bookPath, "journals", "2026-12", "auto", "dep-annual-monitor.md"))
	if err != nil {
		t.Fatalf("no write-off proposal for the expensed asset: %v", err)
	}
	if s := string(body); !strings.Contains(s, "debit: 250000") || !strings.Contains(s, "credit: 250000") {
		t.Errorf("write-off proposal should carry the full cost 250000\n%s", s)
	}

	out := filepath.Join(t.TempDir(), "assets.csv")
	if code := silence(t, func(e *env) int {
		return cmdExport(e, []string{"assets", "--out", out, bookPath})
	}); code != 0 {
		t.Fatalf("export assets exit code = %d", code)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(raw), "\ufeff")))
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	header := recs[1]
	for _, rec := range recs[2:] {
		if rec[0] != "Monitor" {
			continue
		}
		for i, h := range header {
			if h == "period_dep" && rec[i] != "250000" {
				t.Errorf("period_dep = %q, want 250000", rec[i])
			}
		}
		return
	}
	t.Fatal("Monitor row missing from the asset CSV")
}

func TestAssetDepreciate_AnnualIdempotent(t *testing.T) {
	bookPath := writeFixtureAssetBook(t)
	if code := silence(t, func(e *env) int {
		return cmdAsset(e, []string{"depreciate", "--apply", bookPath})
	}); code != 0 {
		t.Fatalf("first run failed: %d", code)
	}
	journalPath := filepath.Join(bookPath, "journals", "2026-12", "auto", "dep-annual-macbook.md")
	stat1, _ := os.Stat(journalPath)
	if code := silence(t, func(e *env) int {
		return cmdAsset(e, []string{"depreciate", "--apply", bookPath})
	}); code != 0 {
		t.Fatalf("second run failed: %d", code)
	}
	stat2, _ := os.Stat(journalPath)
	if stat1.ModTime() != stat2.ModTime() {
		t.Errorf("second run overwrote existing annual journal (mtime changed)")
	}
}

// April-start book: FY2026 = 2026-04-01..2027-03-31, so the annual
// entry lands under journals/2027-03/ dated 2027-03-31, covering all
// 12 months (12 × 9999 = 119988).
func TestAssetDepreciate_AprilStartAnnualPlacement(t *testing.T) {
	bookPath := writeFixtureAssetBook(t)
	yaml, err := os.ReadFile(filepath.Join(bookPath, "config", "book.yaml"))
	if err != nil {
		t.Fatalf("read book.yaml: %v", err)
	}
	mustWrite(t, filepath.Join(bookPath, "config", "book.yaml"),
		strings.Replace(string(yaml), "fiscal_start_month: 1", "fiscal_start_month: 4", 1))

	if code := silence(t, func(e *env) int {
		return cmdAsset(e, []string{"depreciate", "--apply", bookPath})
	}); code != 0 {
		t.Fatalf("depreciate --year exit code = %d, want 0", code)
	}
	want := filepath.Join(bookPath, "journals", "2027-03", "auto", "dep-annual-macbook.md")
	body, err := os.ReadFile(want)
	if err != nil {
		t.Fatalf("expected journal at %s: %v", want, err)
	}
	s := string(body)
	if !strings.Contains(s, `date: "2027-03-31"`) {
		t.Errorf("journal not dated at April-start FY last day\n%s", s)
	}
	if !strings.Contains(s, "debit: 119988") {
		t.Errorf("journal missing expected 12-month total 119988\n%s", s)
	}
}

// Mixed-cadence guard, annual side: a monthly proposal anywhere in the
// FY refuses the whole annual run and writes nothing.
func TestAssetDepreciate_AnnualRefusesWhenMonthlyExists(t *testing.T) {
	bookPath := writeFixtureAssetBook(t)
	if code := silence(t, func(e *env) int {
		return cmdAsset(e, []string{"depreciate", "--apply", "--month", "2026-04", bookPath})
	}); code != 0 {
		t.Fatalf("monthly run failed: %d", code)
	}
	if code := silence(t, func(e *env) int {
		return cmdAsset(e, []string{"depreciate", "--apply", bookPath})
	}); code == 0 {
		t.Error("annual run should refuse when a monthly proposal exists in the FY")
	}
	annualPath := filepath.Join(bookPath, "journals", "2026-12", "auto", "dep-annual-macbook.md")
	if _, err := os.Stat(annualPath); err == nil {
		t.Errorf("annual journal should not have been written: %s", annualPath)
	}
}

// Mixed-cadence guard, monthly side: an annual proposal for the FY
// refuses a monthly run for any month of that FY.
func TestAssetDepreciate_MonthlyRefusesWhenAnnualExists(t *testing.T) {
	bookPath := writeFixtureAssetBook(t)
	if code := silence(t, func(e *env) int {
		return cmdAsset(e, []string{"depreciate", "--apply", bookPath})
	}); code != 0 {
		t.Fatalf("annual run failed: %d", code)
	}
	if code := silence(t, func(e *env) int {
		return cmdAsset(e, []string{"depreciate", "--apply", "--month", "2026-06", bookPath})
	}); code == 0 {
		t.Error("monthly run should refuse when an annual proposal exists for the FY")
	}
	monthlyPath := filepath.Join(bookPath, "journals", "2026-06", "auto", "dep-macbook.md")
	if _, err := os.Stat(monthlyPath); err == nil {
		t.Errorf("monthly journal should not have been written: %s", monthlyPath)
	}
	// A different FY is a different cadence scope — monthly there is fine.
	if code := silence(t, func(e *env) int {
		return cmdAsset(e, []string{"depreciate", "--apply", "--month", "2027-01", bookPath})
	}); code != 0 {
		t.Errorf("monthly run in a different FY should succeed, got %d", code)
	}
}

func TestAssetSchedule_PrintsRow(t *testing.T) {
	bookPath := writeFixtureAssetBook(t)
	out := captureStdout(t, func(e *env) int {
		return cmdAsset(e, []string{"schedule", bookPath})
	})
	if !strings.Contains(out, "MacBook Pro 16") {
		t.Errorf("schedule output missing asset name:\n%s", out)
	}
	if !strings.Contains(out, "straight_line") {
		t.Errorf("schedule output missing method:\n%s", out)
	}
}

func TestExportAssets_CSVStructure(t *testing.T) {
	bookPath := writeFixtureAssetBook(t)
	tmp := t.TempDir()
	outPath := filepath.Join(tmp, "assets.csv")
	if code := silence(t, func(e *env) int {
		return cmdExport(e, []string{"assets", "--out", outPath, bookPath})
	}); code != 0 {
		t.Fatalf("export assets exit code = %d", code)
	}
	body, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read %s: %v", outPath, err)
	}
	if len(body) >= 3 && body[0] == 0xEF && body[1] == 0xBB && body[2] == 0xBF {
		body = body[3:]
	}
	r := csv.NewReader(strings.NewReader(string(body)))
	r.FieldsPerRecord = -1
	records, err := r.ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	if len(records) < 3 {
		t.Fatalf("expected ≥3 rows (scope + header + 1 data), got %d", len(records))
	}
	// records[0] = "# scope, ..." marker; records[1] = header; records[2] = data
	header := records[1]
	wantCols := []string{"name", "acquired", "method", "cost", "closing_nbv", "accumulated"}
	for _, c := range wantCols {
		if !contains(header, c) {
			t.Errorf("header missing column %q: %v", c, header)
		}
	}
	data := records[2]
	if data[0] != "MacBook Pro 16" {
		t.Errorf("data row name = %q, want MacBook Pro 16", data[0])
	}
}

func contains(slice []string, target string) bool {
	for _, s := range slice {
		if s == target {
			return true
		}
	}
	return false
}

// writeJPAssetBook builds a book whose asset declares toku_rei =
// ikkatsu_3yr but with frontmatter that violates the regime
// constraints (declining_balance method with a recorded table, life=60,
// salvage=1). The
// asset is otherwise structurally valid — the JP overlay is the only
// thing that should reject it.
func writeBadJPRegimeBook(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	bookPath := filepath.Join(tmp, "book")
	mustMkdir(t, filepath.Join(bookPath, "config"))
	mustMkdir(t, filepath.Join(bookPath, "assets", "2026"))

	mustWrite(t, filepath.Join(bookPath, "config", "book.yaml"), `schema_version: 1
book_id: lb_01arz3ndektsv4rrffq69g5fav
name: JPRegimeTest
region: JP
language: ja
currency: JPY
scale: 0
fiscal_start_month: 1
created_at: 2026-04-01T00:00:00Z
`)
	mustWrite(t, filepath.Join(bookPath, "config", "chart-of-accounts.yaml"), `schema_version: 1
accounts:
  - path: "資産:工具器具備品"
    type: asset
  - path: "資産:減価償却累計額"
    type: asset
  - path: "費用:減価償却費"
    type: expense
`)
	mustWrite(t, filepath.Join(bookPath, "assets", "2026", "laptop.md"), `---
schema_version: 1
name: "Laptop"
acquisition_date: 2026-04-15
acquisition_cost: 150000
salvage_value: 1
useful_life_months: 60
method: declining_balance
schedule:
  - period: 2027-03
    amount: 100000
  - period: 2028-03
    amount: 49999
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
toku_rei: ikkatsu_3yr
---
`)
	seedTestOverlay(t, bookPath, overlay.EmbeddedDefaultPin("jp-small-asset-deduction"))
	raw, err := os.ReadFile(filepath.Join(bookPath, book.FileBook))
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(bookPath, book.FileBook), string(mustSetTopLevelString(t, raw, "overlay", overlay.EmbeddedDefaultPin("jp-small-asset-deduction"))))

	return bookPath
}

func TestAssetDepreciate_RefusesWhenJPRegimeMisdeclared(t *testing.T) {
	bookPath := writeBadJPRegimeBook(t)
	code := silence(t, func(e *env) int {
		return cmdAsset(e, []string{"depreciate", "--apply", "--month", "2026-04", bookPath})
	})
	if code == 0 {
		t.Error("depreciate should refuse when JP regime constraints violated")
	}
	// Verify NO journal was created.
	journalPath := filepath.Join(bookPath, "journals", "2026-04", "auto", "dep-laptop.md")
	if _, err := os.Stat(journalPath); err == nil {
		t.Errorf("journal should not have been written: %s", journalPath)
	}
}

// validate judges an asset's accounts as the cloud does when it syncs: an
// unlisted one is an error in a strict book; with strict_accounts: false one
// with a recognized prefix is hinted at once for the book, and one without a
// prefix is still an error.
func TestValidate_AssetAccountsAgainstTheChart(t *testing.T) {
	bookPath := writeFixtureAssetBook(t)
	asset := filepath.Join(bookPath, "assets", "2026", "macbook.md")
	body, err := os.ReadFile(asset)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, asset, strings.Replace(string(body), `"費用:減価償却費"`, `"費用:減価償却費:器具"`, 1))
	findings := func() (onAsset, hints []book.Issue) {
		t.Helper()
		cfg, err := book.ParseConfigFile(filepath.Join(bookPath, book.FileBook))
		if err != nil {
			t.Fatal(err)
		}
		run, err := validateBookAt(discard(), bookPath, cfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, issue := range run.report.Issues {
			switch {
			case issue.FilePath == "assets/2026/macbook.md" && issue.Severity == "error":
				onAsset = append(onAsset, issue)
			case issue.FilePath == book.FileChart && issue.Args["account"] == "費用:減価償却費:器具":
				hints = append(hints, issue)
			}
		}
		return onAsset, hints
	}
	if onAsset, _ := findings(); len(onAsset) != 1 || onAsset[0].MsgCode != bookmsg.AssetUnknownAccount {
		t.Fatalf("strict book: %+v, want the unknown-account error", onAsset)
	}

	cfgPath := filepath.Join(bookPath, book.FileBook)
	cfgBody, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, cfgPath, string(cfgBody)+"strict_accounts: false\n")
	if onAsset, hints := findings(); len(onAsset) != 0 || len(hints) != 1 || hints[0].MsgCode != bookmsg.AccountUnlisted {
		t.Fatalf("lenient book: errors %+v, hints %+v", onAsset, hints)
	}

	mustWrite(t, asset, strings.Replace(string(body), `"費用:減価償却費"`, `"雑:償却"`, 1))
	if onAsset, _ := findings(); len(onAsset) != 1 || onAsset[0].MsgCode != bookmsg.UnknownAccountNoPrefix {
		t.Fatalf("lenient book, no prefix: %+v", onAsset)
	}
}
