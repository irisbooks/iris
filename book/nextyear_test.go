package book

import (
	"strings"
	"testing"
	"time"
)

func TestNextYearConfig(t *testing.T) {
	src := `schema_version: 1
book_id: bk_01arz3ndektsv4rrffq69g5fav
name: Acme
region: JP
# Owner's note: keep the April start.
fiscal_start_month: 4
fiscal_year: 2025
created_at: "2025-04-01T00:00:00Z"
consumption_tax:
  status: taxable
`
	got := string(NextYearConfig([]byte(src), "lb_01bx5zzkbkactav9wevgemmvrz", 2026, time.Date(2026, 4, 1, 9, 0, 0, 0, time.UTC)))
	want := `schema_version: 1
book_id: lb_01bx5zzkbkactav9wevgemmvrz
name: Acme
region: JP
# Owner's note: keep the April start.
fiscal_start_month: 4
fiscal_year: 2026
created_at: "2026-04-01T09:00:00Z"
consumption_tax:
  status: taxable
`
	if got != want {
		t.Errorf("NextYearConfig:\n%s\nwant:\n%s", got, want)
	}
}

func TestNextYearConfig_InsertsFiscalYear(t *testing.T) {
	// A key the source lacks is inserted, not dropped.
	src := "schema_version: 1\nbook_id: lb_x\nfiscal_start_month: 1\ncreated_at: \"2024-01-01T00:00:00Z\"\n"
	got := string(NextYearConfig([]byte(src), "lb_y", 2026, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)))
	if !strings.Contains(got, "fiscal_start_month: 1\nfiscal_year: 2026\ncreated_at:") {
		t.Errorf("fiscal_year not inserted after fiscal_start_month:\n%s", got)
	}
	cfg, err := ParseConfigBytes([]byte(got))
	if err != nil {
		t.Fatalf("result does not parse: %v", err)
	}
	if cfg.FiscalYear != 2026 || cfg.BookID != "lb_y" {
		t.Errorf("parsed fiscal_year %d book_id %q", cfg.FiscalYear, cfg.BookID)
	}
}
