package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

// listTestAccounts adds accounts to a test book's chart: posting refuses an
// entry on an account the chart doesn't list.
func listTestAccounts(t *testing.T, root string, accounts ...string) {
	t.Helper()
	chart := filepath.Join(root, book.FileChart)
	listed, err := os.ReadFile(chart)
	if err != nil {
		t.Fatal(err)
	}
	// Match the list's own indentation, or the file stops being YAML.
	item := "\n- "
	if strings.Contains(string(listed), "\n  - ") {
		item = "\n  - "
	}
	for _, account := range accounts {
		listed = append(listed, item+account+"\n"...)
	}
	if err := os.WriteFile(chart, listed, 0o644); err != nil {
		t.Fatal(err)
	}
}

// newPostTestBook scaffolds an unlinked book with one draft, one
// posted journal, and one unparseable file, then chdirs into it so
// commands resolve it from cwd.
func newPostTestBook(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "book")
	if _, err := book.InitBook(book.InitOptions{Path: root, Name: "sweep-test", Region: "JP", Language: "en"}); err != nil {
		t.Fatalf("InitBook: %v", err)
	}
	listTestAccounts(t, root, "{path: '費用:会議費', type: expense}", "{path: '費用:旅費交通費', type: expense}", "{path: '資産:現金', type: asset}")
	writeJournal(t, filepath.Join(root, "journals/2026/04/2026-04-01-coffee-j001.md"), `---
schema_version: 1
date: 2026-04-01
payee: Coffee
status: draft
lines:
  - account: "費用:会議費"
    debit: 500
  - account: "資産:現金"
    credit: 500
---
draft
`)
	writeJournal(t, filepath.Join(root, "journals/2026/04/2026-04-02-train-j001.md"), `---
schema_version: 1
date: 2026-04-02
payee: Train
status: posted
lines:
  - account: "費用:旅費交通費"
    debit: 300
  - account: "資産:現金"
    credit: 300
---
posted
`)
	writeJournal(t, filepath.Join(root, "journals/2026/04/broken.md"), "not: [valid\n")
	t.Chdir(root)
	return root
}

// postJournalFile posts a draft the way an assistant does: it sets
// `status: posted` in the file and keeps the rest of the source as written.
func postJournalFile(t *testing.T, root, rel string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writePostedJournal(root, rel, source); err != nil {
		t.Fatalf("post %s: %v", rel, err)
	}
}

// singleReading parses a journal source into its one reading.
func singleReading(scale int, units book.Units) journalVariants {
	return func(rel string, source []byte) ([]book.Journal, error) {
		j, err := book.ParseJournalBytes(rel, source, scale, units)
		return []book.Journal{j}, err
	}
}

// promoteInBook runs promoteJournal on rel with root's own configuration,
// no known seals and no reviewed source.
func promoteInBook(t *testing.T, root, rel string) (bool, *promoteFailure) {
	t.Helper()
	cfg := readBookConfig(t, root)
	units, err := book.LoadUnits(root)
	if err != nil {
		t.Fatal(err)
	}
	return promoteJournal(root, rel, "", singleReading(cfg.Scale, units), nil, cfg.FiscalYear, cfg.FiscalStartMonth, cfg.Scale, cfg.StrictAccountsEnabled(), cfg.Language)
}

// TestListDraftJournals pins the drafts enumeration: drafts only,
// sorted, unparseable reported separately.
func TestListDraftJournals(t *testing.T) {
	root := newPostTestBook(t)
	units, err := book.LoadUnits(root)
	if err != nil {
		t.Fatal(err)
	}
	drafts, unparseable, err := listDraftJournals(root, 0, units)
	if err != nil {
		t.Fatal(err)
	}
	if len(drafts) != 1 || drafts[0] != "journals/2026/04/2026-04-01-coffee-j001.md" {
		t.Errorf("drafts = %v, want the coffee draft only", drafts)
	}
	if len(unparseable) != 1 || unparseable[0] != "journals/2026/04/broken.md" {
		t.Errorf("unparseable = %v, want broken.md", unparseable)
	}
}

// TestStatusCountsDrafts — smoke: `iris status` on a book with a draft
// exits 0 (the drafts line is best-effort and must never break status).
func TestStatusCountsDrafts(t *testing.T) {
	newPostTestBook(t)
	if code := silence(t, func(e *env) int { return cmdStatus(e, nil) }); code != 0 {
		t.Fatalf("status: want exit 0, got %d", code)
	}
}

// A draft on an account that isn't in the chart stays a draft: validate
// reports it and a sync would refuse the posted file.
func TestPromoteRefusesAccountOutsideChart(t *testing.T) {
	root := newPostTestBook(t)
	rel := "journals/2026/04/2026-04-03-unknown.md"
	writeJournal(t, filepath.Join(root, rel), `---
schema_version: 1
date: 2026-04-03
status: draft
lines:
  - account: "費用:存在しない"
    debit: 500
  - account: "資産:現金"
    credit: 500
---
`)
	changed, failure := promoteInBook(t, root, rel)
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	if changed || failure == nil || failure.kind != promoteRefused || !strings.Contains(string(b), "status: draft") || !strings.Contains(failure.message, "lines[0].account") || !strings.Contains(failure.message, "not found in chart") {
		t.Fatalf("changed=%v failure=%+v, file:\n%s", changed, failure, b)
	}
}

// lenientTestBook is newPostTestBook with strict_accounts: false, and two
// drafts on accounts its chart doesn't list: one under a recognized prefix,
// one with none.
func lenientTestBook(t *testing.T) (root, prefixed, unprefixed string) {
	t.Helper()
	root = newPostTestBook(t)
	cfg := filepath.Join(root, book.FileBook)
	b, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, append(b, "strict_accounts: false\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	prefixed, unprefixed = "journals/2026/04/2026-04-03-crypto.md", "journals/2026/04/2026-04-04-misc.md"
	for rel, account := range map[string]string{prefixed: "資産:暗号資産:BTC", unprefixed: "雑:不明"} {
		writeJournal(t, filepath.Join(root, rel), `---
schema_version: 1
date: 2026-04-03
status: draft
lines:
  - account: "`+account+`"
    debit: 500
  - account: "資産:現金"
    credit: 500
---
`)
	}
	return root, prefixed, unprefixed
}

// With strict_accounts: false a line may use an account the chart doesn't
// list, as the cloud accepts it: validate hints at it once for the book,
// however many entries use it, and posting goes ahead. An account with no
// recognized prefix is still refused, by both.
func TestLenientBook_AcceptsUnlistedPrefixedAccount(t *testing.T) {
	root, prefixed, unprefixed := lenientTestBook(t)
	again := "journals/2026/04/2026-04-05-crypto.md"
	writeJournal(t, filepath.Join(root, again), `---
schema_version: 1
date: 2026-04-05
status: draft
lines:
  - account: "資産:暗号資産:BTC"
    debit: 200
  - account: "資産:現金"
    credit: 200
---
`)
	cfg, err := book.ParseConfigFile(filepath.Join(root, book.FileBook))
	if err != nil {
		t.Fatal(err)
	}
	run, err := validateBookAt(discard(), root, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	var hints []book.Issue
	found := map[string]book.Issue{}
	for _, issue := range run.report.Issues {
		switch issue.FilePath {
		case prefixed, again:
			t.Errorf("%s: a finding on an entry using a prefixed unlisted account: %+v", issue.FilePath, issue)
		case unprefixed:
			if prior, dup := found[issue.FilePath]; dup {
				t.Fatalf("%s: two account findings: %v and %v", issue.FilePath, prior, issue)
			}
			found[issue.FilePath] = issue
		case book.FileChart:
			if issue.Args["account"] == "資産:暗号資産:BTC" {
				hints = append(hints, issue)
			}
		}
	}
	// The chart sets sections and no listed parent has one, so the one hint
	// is the section hint for an unlisted account.
	if len(hints) != 1 || hints[0].Severity != "hint" || hints[0].MsgCode != bookmsg.AccountNoSectionUnlisted {
		t.Errorf("chart findings for the unlisted account: %+v, want one section hint", hints)
	}
	if got := found[unprefixed]; got.Severity != "error" || got.MsgCode != bookmsg.UnknownAccountNoPrefix {
		t.Errorf("unprefixed unlisted account: %+v, want the no-prefix error", got)
	}
	for _, hold := range run.checked(run.report.Issues).Holds {
		if hold.ID == "accounts" || hold.ID == "accountsPrefixed" && hold.Failing != 1 {
			t.Errorf("accounts hold: %+v, want accountsPrefixed with the unprefixed line failing", hold)
		}
	}

	if changed, failure := promoteInBook(t, root, prefixed); !changed || failure != nil {
		t.Fatalf("prefixed unlisted account: changed=%v failure=%+v", changed, failure)
	}
	_, refused := promoteInBook(t, root, unprefixed)
	posted, err := os.ReadFile(filepath.Join(root, prefixed))
	if err != nil {
		t.Fatal(err)
	}
	kept, err := os.ReadFile(filepath.Join(root, unprefixed))
	if err != nil {
		t.Fatal(err)
	}
	if refused == nil || !strings.Contains(string(posted), "status: posted") || !strings.Contains(string(kept), "status: draft") || !strings.Contains(refused.message, "recognized prefix") {
		t.Fatalf("refusal %+v\nprefixed:\n%s\nunprefixed:\n%s", refused, posted, kept)
	}
}

const commodityDraft = `---
schema_version: 1
date: 2025-01-13
payee: Fund
status: draft
# Evidence checked against the original statement.
audit_note: {reviewer: Ren, row: 1}
attachments:
  - path: raw/bank/fund.csv
    type: bank_statement
    locator: "L2"
lines:
  - account: Assets:Investments
    debit: 10000
    quantity: 12345 # Original statement quantity.
    unit: ORUKAN
    custom: {reference: acquisition-1}
  - account: Assets:Bank
    credit: 10000
---

Original statement preserved here.
`

// promoteCommodity runs promoteJournal on rel in a bare folder: no chart, so
// no chart refusal.
func promoteCommodity(root, rel string, units book.Units, closedFYs map[int]bool, bookFY int) (bool, *promoteFailure) {
	return promoteJournal(root, rel, "", singleReading(0, units), closedFYs, bookFY, 1, 0, true, "en")
}

var orukan = book.Units{Units: []book.UnitDef{{Symbol: "ORUKAN", Scale: 0}}}

func TestPostPreservesSourceDocument(t *testing.T) {
	root := t.TempDir()
	rel := "journals/2025-01/2025-01-13-fund-01.md"
	path := filepath.Join(root, rel)
	writeJournal(t, path, commodityDraft)
	if changed, failure := promoteCommodity(root, rel, orukan, nil, 0); !changed || failure != nil {
		t.Fatalf("changed=%v failure=%+v", changed, failure)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, retained := range []string{"audit_note:", "reviewer: Ren", "Evidence checked", "Original statement quantity", "reference: acquisition-1", `locator: "L2"`, "Original statement preserved here."} {
		if !strings.Contains(string(content), retained) {
			t.Errorf("posting lost %q:\n%s", retained, content)
		}
	}
	j, err := book.ParseJournalBytes(rel, content, 0, orukan)
	if err != nil || j.Status != book.StatusPosted || j.Lines[0].Quantity != 12345 || j.Lines[0].Unit != "ORUKAN" || len(j.Attachments) != 1 {
		t.Fatalf("posted journal changed: %+v, %v", j, err)
	}
	changed, failure := promoteCommodity(root, rel, orukan, nil, 0)
	again, _ := os.ReadFile(path)
	if changed || failure != nil || !bytes.Equal(content, again) {
		t.Fatal("posting again must be a byte-preserving no-op")
	}
}

func TestPostRefusesUnsupportedSourceAndUnknownUnitWithoutWriting(t *testing.T) {
	for _, bad := range []string{"legacy source", "unknown unit"} {
		t.Run(bad, func(t *testing.T) {
			root := t.TempDir()
			rel := "journals/2025-01/2025-01-13-fund-01.md"
			path := filepath.Join(root, rel)
			content := commodityDraft
			units := orukan
			if bad == "legacy source" {
				content = strings.Replace(content, "attachments:", "source:\n  ref: raw/bank/fund.csv#L1\nattachments:", 1)
			} else {
				units = book.Units{}
			}
			writeJournal(t, path, content)
			changed, failure := promoteCommodity(root, rel, units, nil, 0)
			after, _ := os.ReadFile(path)
			if changed || failure == nil || string(after) != content {
				t.Fatalf("invalid journal was changed: changed=%v failure=%+v", changed, failure)
			}
		})
	}
}

func TestPostRefusesChangedSource(t *testing.T) {
	root := t.TempDir()
	rel := "journals/2025-01/2025-01-13-fund-01.md"
	path := filepath.Join(root, rel)
	changed := strings.Replace(commodityDraft, "12345", "98765", 1)
	writeJournal(t, path, changed)
	if err := writePostedJournal(root, rel, []byte(commodityDraft)); err == nil || !strings.Contains(err.Error(), "source changed") {
		t.Fatalf("err=%v", err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != changed {
		t.Fatal("posting overwrote an intervening edit")
	}
}

// A draft dated before a sealed book's year feeds the closed balance sheet,
// so posting refuses it before rewriting the file, as the server would.
func TestPostRefusesDateBeforeSealedBookYear(t *testing.T) {
	root := t.TempDir()
	rel := "journals/2024-12/2024-12-31-fund-01.md"
	path := filepath.Join(root, rel)
	draft := strings.Replace(commodityDraft, "2025-01-13", "2024-12-31", 1)
	writeJournal(t, path, draft)
	before, _ := os.ReadFile(path)
	changed, failure := promoteCommodity(root, rel, orukan, map[int]bool{2025: true}, 2025)
	after, _ := os.ReadFile(path)
	if changed || failure == nil || failure.kind != promoteSealed || !bytes.Equal(before, after) || !strings.Contains(failure.message, "FY 2025 is sealed") {
		t.Fatalf("changed=%v failure=%+v", changed, failure)
	}
}

// A sealed book is frozen whole, so a draft dated after its year is refused
// too, as the server would: it belongs in the next year's book.
func TestPostRefusesDateAfterSealedBookYear(t *testing.T) {
	root := t.TempDir()
	rel := "journals/2026-01/2026-01-05-fund-01.md"
	path := filepath.Join(root, rel)
	draft := strings.Replace(commodityDraft, "2025-01-13", "2026-01-05", 1)
	writeJournal(t, path, draft)
	before, _ := os.ReadFile(path)
	changed, failure := promoteCommodity(root, rel, orukan, map[int]bool{2025: true}, 2025)
	after, _ := os.ReadFile(path)
	if changed || failure == nil || failure.kind != promoteSealed || !bytes.Equal(before, after) || !strings.Contains(failure.message, "FY 2025 is sealed") {
		t.Fatalf("changed=%v failure=%+v", changed, failure)
	}
}
