package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
)

// inventoryOrderBook makes a book that holds FUND in Assets:Brokerage,
// bought on 2026-04-01.
func inventoryOrderBook(t *testing.T) string {
	t.Helper()
	bookPath := filepath.Join(t.TempDir(), "book")
	if code := silence(t, func(e *env) int {
		return cmdInit(e, []string{"--region", "US", "--fiscal-year", "2026", bookPath})
	}); code != 0 {
		t.Fatalf("init: %d", code)
	}
	cfg, err := os.OpenFile(filepath.Join(bookPath, book.FileBook), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := cfg.WriteString("\nunits:\n  - symbol: FUND\n    scale: 0\n")
	if closeErr := cfg.Close(); writeErr != nil || closeErr != nil {
		t.Fatalf("declare FUND: write=%v close=%v", writeErr, closeErr)
	}
	chartPath := filepath.Join(bookPath, "config", "chart-of-accounts.yaml")
	chart, err := os.ReadFile(chartPath)
	if err != nil {
		t.Fatal(err)
	}
	chart = []byte(strings.Replace(string(chart), "accounts:\n", "accounts:\n  - path: Assets:Brokerage\n    type: asset\n\n", 1))
	if err := os.WriteFile(chartPath, chart, 0o644); err != nil {
		t.Fatal(err)
	}
	writeJournal(t, filepath.Join(bookPath, "journals/2026-04/2026-04-01-broker-01.md"), trade("2026-04-01", "posted", "debit", 10, "1000", "credit"))
	return bookPath
}

// trade is a journal moving qty FUND on the brokerage line's side and the
// money on the bank's.
func trade(date, status, side string, qty int, amount, bankSide string) string {
	return "---\nschema_version: 1\ndate: " + date + "\nstatus: " + status + "\nlines:\n  - account: Assets:Brokerage\n    " + side + ": " + amount + "\n    quantity: " + strconv.Itoa(qty) + "\n    unit: FUND\n  - account: Assets:Bank\n    " + bankSide + ": " + amount + "\n---\n"
}

func TestValidate_SameDayOrderByName(t *testing.T) {
	const warning = "goes in and out that day"
	sale := trade("2026-04-02", "posted", "credit", 5, "500", "debit")
	buy := trade("2026-04-02", "posted", "debit", 5, "600", "credit")
	for _, tc := range []struct {
		name     string
		journals map[string]string
		want     string // the warning's file and list of names; empty for none
	}{
		{
			name:     "payees decide",
			journals: map[string]string{"2026-04-02-sbi-01.md": sale, "2026-04-02-rakuten-01.md": buy},
			want:     "journals/2026-04/2026-04-02-rakuten-01.md: 2026-04-02: FUND goes in and out that day (2026-04-02-rakuten-01.md, 2026-04-02-sbi-01.md)",
		},
		{
			name:     "numbered",
			journals: map[string]string{"2026-04-02-01-sbi.md": sale, "2026-04-02-02-rakuten.md": buy},
		},
		{
			name:     "numbered with the payees' numbers kept",
			journals: map[string]string{"2026-04-02-01-sbi-01.md": sale, "2026-04-02-02-sbi-02.md": buy},
		},
		{
			// 10 sorts before 2, so the purchase comes first.
			name:     "numbers of two widths",
			journals: map[string]string{"2026-04-02-2-sbi.md": sale, "2026-04-02-10-sbi.md": buy},
			want:     "journals/2026-04/2026-04-02-2-sbi.md: 2026-04-02: FUND goes in and out that day (2026-04-02-10-sbi.md, 2026-04-02-2-sbi.md)",
		},
		{
			name:     "one numbered",
			journals: map[string]string{"2026-04-02-01-sbi.md": sale, "2026-04-02-rakuten-01.md": buy},
			want:     "journals/2026-04/2026-04-02-rakuten-01.md: 2026-04-02: FUND goes in and out that day (2026-04-02-01-sbi.md, 2026-04-02-rakuten-01.md)",
		},
		{
			name:     "one number twice",
			journals: map[string]string{"2026-04-02-1-sbi.md": sale, "2026-04-02-01-rakuten.md": buy},
			want:     "journals/2026-04/2026-04-02-1-sbi.md: 2026-04-02: FUND goes in and out",
		},
		{
			name: "bought twice",
			journals: map[string]string{
				"2026-04-02-sbi-01.md":     buy,
				"2026-04-02-rakuten-01.md": trade("2026-04-02", "posted", "debit", 5, "700", "credit"),
			},
		},
		{
			name: "a draft sale",
			journals: map[string]string{
				"2026-04-02-sbi-01.md":     trade("2026-04-02", "draft", "credit", 5, "500", "debit"),
				"2026-04-02-rakuten-01.md": buy,
			},
			want: "2026-04-02: FUND goes in and out that day (2026-04-02-rakuten-01.md, 2026-04-02-sbi-01.md)",
		},
		{
			name: "an opening",
			journals: map[string]string{
				"2026-04-02-sbi-01.md": sale,
				"2026-04-02-opening-balances-01.md": strings.Replace(trade("2026-04-02", "posted", "debit", 5, "600", "credit"),
					"status: posted\n", "status: posted\ntags: ["+book.TagOpeningBalance+"]\n", 1),
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bookPath := inventoryOrderBook(t)
			for name, text := range tc.journals {
				writeJournal(t, filepath.Join(bookPath, "journals/2026-04", name), text)
			}
			out, code := captureBoth(t, func(e *env) int { return cmdValidate(e, []string{bookPath}) })
			if code != 0 {
				t.Errorf("exit %d, want 0:\n%s", code, out)
			}
			switch {
			case tc.want == "" && strings.Contains(out, warning):
				t.Errorf("unexpected warning in:\n%s", out)
			case tc.want != "" && !strings.Contains(out, tc.want):
				t.Errorf("want %q in:\n%s", tc.want, out)
			case strings.Count(out, warning) > 1:
				t.Errorf("want one warning in:\n%s", out)
			}
		})
	}
}
