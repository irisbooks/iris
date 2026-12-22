package reconciliation

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
	"gopkg.in/yaml.v3"
)

type receiptBook struct {
	root       string
	config     book.Config
	chart      *accounting.Chart
	accounts   []book.Account
	entries    []book.Journal
	assertions book.BalanceAssertions
	evidence   map[string]string
}

func loadReceiptBook(t *testing.T, name string) receiptBook {
	t.Helper()
	root := filepath.Join("testdata/receipt-detail", name)
	cfg, err := book.ParseConfigFile(filepath.Join(root, book.FileBook))
	if err != nil {
		t.Fatal(err)
	}
	source, err := book.ParseChartFile(filepath.Join(root, book.FileChart))
	if err != nil || len(accounting.ValidateChart(source)) != 0 {
		t.Fatal("invalid chart", err)
	}
	chart, err := accounting.NewChart(source)
	if err != nil {
		t.Fatal(err)
	}
	data := receiptBook{root: root, config: cfg, chart: chart, accounts: source.Accounts, evidence: map[string]string{}}
	report, err := book.ValidateBook(root, book.WithJournalValidator(func(j book.Journal, rel string) []book.Issue {
		var issues []book.Issue
		for _, issue := range accounting.ValidateJournal(j, chart) {
			issues = append(issues, issue.In(rel))
		}
		return issues
	}))
	if err != nil || report.Err() {
		t.Fatal("complete Book failed native validation", report, err)
	}
	err = filepath.WalkDir(filepath.Join(root, book.DirJournals), func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		j, err := book.ParseJournalFile(path, cfg.Scale, cfg.UnitTable())
		if err != nil {
			return err
		}
		j.FilePath, _ = filepath.Rel(root, path)
		j.FilePath = filepath.ToSlash(j.FilePath)
		data.entries = append(data.entries, j)
		return nil
	})
	if err != nil || len(data.entries) != 7 {
		t.Fatal("incomplete receipt scenario", len(data.entries), err)
	}
	data.assertions, err = book.ParseBalanceAssertionsFile(filepath.Join(root, book.FileBalanceAssertions))
	if err != nil {
		t.Fatal(err)
	}
	for _, observation := range data.assertions.Assertions {
		raw, err := os.ReadFile(filepath.Join(root, observation.Evidence.Path))
		if err != nil {
			t.Fatal(err)
		}
		data.evidence[observation.Evidence.Path] = book.ContentSha(observation.Evidence.Path, raw)
		// These balance observations use single-line records; the bank's earlier
		// sofa record deliberately spans two lines and is checked separately.
		line, err := strconv.Atoi(strings.TrimPrefix(observation.Evidence.Locator, "L"))
		physical := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
		if err != nil || line < 2 || line > len(physical) || !strings.HasSuffix(physical[line-1], ","+observation.Expected) {
			t.Fatal("observation differs from physical original", observation, err)
		}
	}
	return data
}

func receiptFailures(data receiptBook) []string {
	personal := strings.HasSuffix(data.config.BookID, "personal")
	bank, cash, expense, card, settledBank := int64(95000), int64(12580), int64(7920), int64(5500), int64(89500)
	if personal {
		bank, cash, expense, card, settledBank = 190000, 10970, 89030, 80000, 110000
	}
	end := time.Date(2026, time.January, 31, 0, 0, 0, 0, time.UTC)
	var failures []string
	for _, check := range []struct {
		path string
		want int64
	}{{"Assets:Bank", bank}, {"Assets:Cash", cash}} {
		if got := accounting.AccountBalance(data.entries, check.path, time.Time{}, end).Signed(); got != check.want {
			failures = append(failures, fmt.Sprintf("%s %d != %d", check.path, got, check.want))
		}
	}
	pl := accounting.ProfitAndLoss(data.entries, data.accounts, time.Time{}, end)
	bs := accounting.BalanceSheet(data.entries, data.accounts, end)
	if pl.TotalIncome != 0 || pl.TotalExpense != expense || pl.Net != -expense || !bs.Balanced || bs.TotalAssets != bank+cash || bs.TotalLiabilities != card {
		failures = append(failures, "income/expense/net assets differ from original facts")
	}
	settled := time.Date(2026, time.February, 28, 0, 0, 0, 0, time.UTC)
	if accounting.AccountBalance(data.entries, "Assets:Bank", time.Time{}, settled).Signed() != settledBank || accounting.AccountBalance(data.entries, "Liabilities:Card", time.Time{}, settled).Signed() != 0 {
		failures = append(failures, "bank payment did not clear the card liability")
	}
	feb := accounting.ProfitAndLoss(data.entries, data.accounts, time.Date(2026, time.February, 1, 0, 0, 0, 0, time.UTC), settled)
	if feb.TotalIncome != 0 || feb.TotalExpense != 0 {
		failures = append(failures, "card deduction created new income/expense")
	}
	if personal {
		if accounting.AccountBalance(data.entries, "Expenses:Furniture", time.Time{}, end).Signed() != 60000 || accounting.AccountBalance(data.entries, "Expenses:Groceries", time.Time{}, end).Signed() != 20000 || accounting.AccountBalance(data.entries, "Expenses:Transport", time.Time{}, end).Signed() != 9000 || accounting.AccountBalance(data.entries, "Expenses:Copies", time.Time{}, end).Signed() != 30 {
			failures = append(failures, "large purchase/summary/backfill detail lost")
		}
	}
	return failures
}

func TestCompleteReceiptDetailAndPersonalSummary(t *testing.T) {
	for _, name := range []string{"business", "personal"} {
		t.Run(name, func(t *testing.T) {
			data := loadReceiptBook(t, name)
			if failures := receiptFailures(data); len(failures) != 0 {
				t.Fatal(failures)
			}
			if name == "personal" {
				policy, err := os.ReadFile(filepath.Join(data.root, "notes/workflow.md"))
				if err != nil || !strings.Contains(string(policy), "individual purchases >= JPY 50000") {
					t.Fatal("individual purchase threshold is not an explicit owner policy", err)
				}
			}
			observed, err := ReadBook(data.root)
			wantCount := 6
			if name == "personal" {
				wantCount = 5
			}
			if err != nil || !observed.OK || len(observed.Results) != wantCount {
				t.Fatal("bank/counted cash did not reconcile", observed, err)
			}
			for _, j := range data.entries {
				var receiptAmount int64
				for _, a := range j.Attachments {
					if a.Type != book.AttachmentReceipt {
						continue
					}
					raw, err := os.ReadFile(filepath.Join(data.root, a.Path))
					if err != nil {
						t.Fatal(err)
					}
					rows, err := csv.NewReader(strings.NewReader(string(raw))).ReadAll()
					if err != nil || len(rows) < 2 {
						t.Fatal(rows, err)
					}
					for _, row := range rows[1:] {
						value, err := strconv.ParseInt(row[3], 10, 64)
						if err != nil || row[0] != j.Date.Format("2006-01-02") || row[4] != data.config.Currency {
							t.Fatal("receipt date/amount/unit differs from entry", row, err)
						}
						receiptAmount += value
					}
				}
				if receiptAmount != 0 {
					var debit int64
					for _, line := range j.Lines {
						debit += line.Debit
					}
					if debit != receiptAmount {
						t.Fatal("full original receipt lost or counted twice", j.FilePath, debit, receiptAmount)
					}
				}
				if strings.HasSuffix(j.FilePath, "-backfill.md") && (!strings.Contains(j.Body, "2026-10-24") || j.Date.Month() != time.January) {
					t.Fatal("discovery time replaced the actual transaction date", j)
				}
				if strings.HasSuffix(j.FilePath, "-backfill.md") {
					note, err := os.ReadFile(filepath.Join(data.root, "notes/backfill.md"))
					source, sourceErr := os.ReadFile(filepath.Join(data.root, "raw/receipts/backfill.csv"))
					if err != nil || sourceErr != nil || !strings.Contains(string(note), book.ContentSha("raw/receipts/backfill.csv", source)) {
						t.Fatal("backfill note lost original receipt identity", err, sourceErr)
					}
				}
				if strings.HasSuffix(j.FilePath, "-category-summary.md") && (!strings.Contains(j.Body, "inferred") || !strings.Contains(j.Body, "9000") || j.Attachments[0].Type != "") {
					t.Fatal("personal estimates became receipt-level evidence", j)
				}
				if strings.HasSuffix(j.FilePath, "-category-summary.md") {
					source, err := os.ReadFile(filepath.Join(data.root, "raw/interview.csv"))
					if err != nil || !strings.HasSuffix(string(source), "2026-01-01,2026-01-31,9000,8000,1000,JPY\n") || strings.Count(string(source), "\n") != 2 {
						t.Fatal("confirmed total/inferred category source changed", err)
					}
				}
				if strings.HasSuffix(j.FilePath, "-no-receipt.md") {
					purpose, err := os.ReadFile(filepath.Join(data.root, "raw/statement-review.csv"))
					question, questionErr := os.ReadFile(filepath.Join(data.root, "notes/open-questions.md"))
					if err != nil || questionErr != nil || !j.HasTag("no-receipt") || !strings.Contains(string(purpose), "2026-01-18,Synthetic Rail,2200,Owner confirms client meeting travel,missing\n") || !strings.Contains(string(question), "missing") || j.Attachments[0].Type != book.AttachmentBankStatement {
						t.Fatal("statement-backed missing receipt lost facts/uncertainty", err, questionErr)
					}
				}
				if strings.HasSuffix(j.FilePath, "-card-summary.md") {
					var total int64
					for _, line := range j.Lines {
						total += line.Debit
					}
					if total != 20000 || !strings.Contains(j.Body, "20000 + individual 60000") {
						t.Fatal("personal summary did not exclude the individual purchase", j)
					}
					for _, a := range j.Attachments {
						if a.Path != "raw/cards/2026-01.csv" || (a.Locator != "L3" && a.Locator != "L6") {
							t.Fatal("summary includes a large-purchase row", a)
						}
					}
				}
			}
			cardSource, err := os.ReadFile(filepath.Join(data.root, "raw/cards/2026-01.csv"))
			if err != nil {
				t.Fatal(err)
			}
			rows, err := csv.NewReader(strings.NewReader(string(cardSource))).ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			var gross int64
			for _, row := range rows[1:] {
				charge, err := strconv.ParseInt(row[2], 10, 64)
				if err != nil {
					t.Fatal(err)
				}
				gross += charge
			}
			want := int64(5500)
			if name == "personal" {
				want = 80000
			}
			if gross != want {
				t.Fatal("recorded card liability differs from full statement charges", gross, want)
			}
		})
	}
}

func TestReceiptParseNotesBindExactSourceAndPhysicalCSVRecords(t *testing.T) {
	for _, name := range []string{"business", "personal"} {
		for _, sourcePath := range []string{"bank/2026-01.csv", "cards/2026-01.csv", "bank/2026-02.csv"} {
			data := loadReceiptBook(t, name)
			notePath := "notes/raw/" + sourcePath + ".md"
			raw, err := os.ReadFile(filepath.Join(data.root, notePath))
			if err != nil {
				t.Fatal(err)
			}
			fm, body, err := booktext.SplitFrontmatter(booktext.Canonicalize(raw))
			if err != nil {
				t.Fatal(err)
			}
			var cache struct {
				Source    string         `yaml:"source"`
				SourceSha string         `yaml:"source_sha"`
				Counts    map[string]int `yaml:"counts"`
			}
			if err := yaml.Unmarshal(fm, &cache); err != nil || notePath != "notes/"+cache.Source+".md" {
				t.Fatal("parse note does not mirror exact original path", cache, err)
			}
			source, err := os.ReadFile(filepath.Join(data.root, cache.Source))
			if err != nil || book.ContentSha(cache.Source, source) != cache.SourceSha {
				t.Fatal("stale parse source identity", err)
			}
			reader := csv.NewReader(strings.NewReader(string(source)))
			if _, err := reader.Read(); err != nil {
				t.Fatal(err)
			}
			var records [][]string
			var locators []string
			for {
				row, err := reader.Read()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				start, _ := reader.FieldPos(0)
				end := strings.Count(string(source[:reader.InputOffset()]), "\n")
				locator := fmt.Sprintf("L%d", start)
				if end > start {
					locator += fmt.Sprintf("-L%d", end)
				}
				records, locators = append(records, row), append(locators, locator)
			}
			counts := map[string]int{"total": 0, "journaled": 0, "ignored": 0, "deferred": 0}
			for _, line := range strings.Split(string(body), "\n") {
				if !strings.HasPrefix(line, "| ") {
					continue
				}
				cells := strings.Split(line, "|")
				cells = cells[1 : len(cells)-1]
				for i := range cells {
					cells[i] = strings.TrimSpace(cells[i])
				}
				id, err := strconv.Atoi(cells[0])
				if err != nil {
					continue // Header/separator rows are not source data.
				}
				if len(cells) != 7 || id != counts["total"]+1 || id > len(records) || cells[1] != records[id-1][0] || cells[6] != locators[id-1] {
					t.Fatal("data-record ID confused with a physical line", name, cells, locators)
				}
				outflow, outErr := strconv.ParseInt(records[id-1][2], 10, 64)
				inflow, inErr := strconv.ParseInt(records[id-1][3], 10, 64)
				if outErr != nil || inErr != nil || cells[3] != fmt.Sprint(inflow-outflow) {
					t.Fatal("parse note lost original movement", cells)
				}
				if cells[4] == "journaled" {
					found := false
					for _, entry := range data.entries {
						if entry.FilePath != cells[5] {
							continue
						}
						for _, a := range entry.Attachments {
							found = found || (a.Path == cache.Source && a.Locator == cells[6])
						}
					}
					if !found {
						t.Fatal("completed source row has no matching journal reference", cells)
					}
				} else if cells[4] != "ignored" || outflow != 0 || inflow != 0 || cells[5] == "" {
					t.Fatal("expense row skipped without an explicit reason", cells)
				}
				counts[cells[4]]++
				counts["total"]++
			}
			for key, want := range counts {
				if cache.Counts[key] != want || counts["total"] != len(records) {
					t.Fatal("advisory progress does not match source rows", cache.Counts, counts)
				}
			}
			if name == "personal" && sourcePath == "cards/2026-01.csv" && (locators[2] != "L4-L5" || locators[3] != "L6") {
				t.Fatal("quoted source line was lost", locators)
			}
		}
	}
}

func TestReceiptControlsCatchDuplicateTransferAndBackfillErrors(t *testing.T) {
	for _, control := range []string{"duplicate software", "withdrawal as expense", "hidden large purchase", "large purchase in summary again", "card deduction as expense", "backfill on discovery date", "missing recovered receipt"} {
		t.Run(control, func(t *testing.T) {
			name := "business"
			if control == "hidden large purchase" || control == "large purchase in summary again" || control == "missing recovered receipt" {
				name = "personal"
			}
			data := loadReceiptBook(t, name)
			for i := range data.entries {
				j := &data.entries[i]
				if control == "duplicate software" && strings.HasSuffix(j.FilePath, "-software.md") {
					duplicate := *j
					duplicate.FilePath = "journals/2026-01/2026-01-12-bank-import.md"
					data.entries = append(data.entries, duplicate)
				}
				if control == "withdrawal as expense" && strings.HasSuffix(j.FilePath, "-withdrawal.md") {
					j.Lines[0].Account = "Expenses:Supplies"
				}
				if control == "hidden large purchase" && strings.HasSuffix(j.FilePath, "-sofa.md") {
					j.Lines[0].Account = "Expenses:Groceries"
				}
				if control == "large purchase in summary again" && strings.HasSuffix(j.FilePath, "-card-summary.md") {
					j.Lines[0].Debit += 60000
					j.Lines[2].Credit += 60000
				}
				if control == "card deduction as expense" && strings.HasSuffix(j.FilePath, "-card-payment.md") {
					j.Lines[0].Account = "Expenses:Software"
				}
				if control == "backfill on discovery date" && strings.HasSuffix(j.FilePath, "-backfill.md") {
					j.Date = book.NewDate(2026, time.October, 24)
					j.FilePath = "journals/2026-10/2026-10-24-backfill.md"
				}
				if control == "missing recovered receipt" && strings.HasSuffix(j.FilePath, "-backfill.md") {
					j.Status = book.StatusDraft
				}
			}
			for _, entry := range data.entries {
				if issues := accounting.ValidateJournal(entry, data.chart); len(issues) != 0 {
					t.Fatal("control must retain native double entry", issues)
				}
			}
			results, err := CheckBalanceAssertions(data.config, data.chart, data.entries, data.assertions, data.evidence)
			if err != nil {
				t.Fatal(err)
			}
			mismatch := false
			for _, result := range results {
				mismatch = mismatch || !result.OK
				if control == "hidden large purchase" && !result.OK {
					t.Fatal("detail control must preserve bank/cash reconciliation", result)
				}
				if control == "missing recovered receipt" && result.Account == "Assets:Cash" && (result.Actual != "11000" || result.Expected != "10970" || result.Difference != "30" || result.OK) {
					t.Fatal("unexplained cash difference hidden", result)
				}
			}
			if control != "hidden large purchase" && !mismatch {
				t.Fatal("balanced source error escaped cash checks")
			}
			if failures := receiptFailures(data); len(failures) == 0 {
				t.Fatal("source/detail acceptance missed incorrect records")
			}
		})
	}
}
