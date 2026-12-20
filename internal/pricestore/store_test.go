package pricestore

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func tstore(t *testing.T) *Store {
	t.Helper()
	return OpenAt(filepath.Join(t.TempDir(), fileName))
}

func TestLoadMissingLogIsEmpty(t *testing.T) {
	s := tstore(t)
	got, err := s.Load()
	if err != nil {
		t.Fatalf("Load on missing log: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("want empty, got %d", len(got))
	}
}

func TestAppendDefaultsAndRoundTrip(t *testing.T) {
	s := tstore(t)
	if err := s.Append(Observation{Unit: "BTC", Currency: "JPY", Date: "2026-06-07", ValueMicro: 9_850_000_000_000, Source: "coingecko"}); err != nil {
		t.Fatalf("Append: %v", err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("want 1 row, got %d", len(got))
	}
	o := got[0]
	if o.Origin != OriginLocal {
		t.Errorf("Origin default = %q, want %q", o.Origin, OriginLocal)
	}
	if o.RecordedAt.IsZero() {
		t.Errorf("RecordedAt should default to now, got zero")
	}
	if o.ValueMicro != 9_850_000_000_000 {
		t.Errorf("ValueMicro = %d", o.ValueMicro)
	}
}

func TestAppendRejectsIncomplete(t *testing.T) {
	s := tstore(t)
	if err := s.Append(Observation{Unit: "BTC", Currency: "JPY"}); err == nil {
		t.Fatal("expected error for missing date")
	}
}

func TestFoldLatestWins(t *testing.T) {
	base := time.Date(2026, 6, 7, 0, 0, 0, 0, time.UTC)
	obs := []Observation{
		{Unit: "BTC", Currency: "JPY", Date: "2026-06-07", ValueMicro: 100, RecordedAt: base},
		{Unit: "BTC", Currency: "JPY", Date: "2026-06-07", ValueMicro: 200, RecordedAt: base.Add(time.Hour)},
		{Unit: "ETH", Currency: "JPY", Date: "2026-06-07", ValueMicro: 50, RecordedAt: base},
	}
	folded := Fold(obs)
	if len(folded) != 2 {
		t.Fatalf("want 2 cells, got %d", len(folded))
	}
	btc := folded["BTC\x00JPY\x002026-06-07"]
	if btc.ValueMicro != 200 {
		t.Errorf("BTC latest = %d, want 200", btc.ValueMicro)
	}
}

func TestFoldDistinguishesCurrencyAndDate(t *testing.T) {
	base := time.Date(2026, 6, 7, 0, 0, 0, 0, time.UTC)
	obs := []Observation{
		{Unit: "BTC", Currency: "JPY", Date: "2026-06-07", ValueMicro: 1, RecordedAt: base},
		{Unit: "BTC", Currency: "USD", Date: "2026-06-07", ValueMicro: 2, RecordedAt: base},
		{Unit: "BTC", Currency: "JPY", Date: "2026-06-06", ValueMicro: 3, RecordedAt: base},
	}
	if got := len(Fold(obs)); got != 3 {
		t.Fatalf("want 3 distinct cells, got %d", got)
	}
}

func TestLatestSorted(t *testing.T) {
	s := tstore(t)
	base := time.Date(2026, 6, 7, 0, 0, 0, 0, time.UTC)
	_ = s.Append(Observation{Unit: "ETH", Currency: "JPY", Date: "2026-06-07", ValueMicro: 1, RecordedAt: base})
	_ = s.Append(Observation{Unit: "BTC", Currency: "JPY", Date: "2026-06-07", ValueMicro: 2, RecordedAt: base})
	got, err := s.Latest()
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	if len(got) != 2 || got[0].Unit != "BTC" || got[1].Unit != "ETH" {
		t.Fatalf("want BTC before ETH, got %+v", got)
	}
}

func TestLoadRejectsMalformedLine(t *testing.T) {
	s := tstore(t)
	if err := s.Append(Observation{Unit: "BTC", Currency: "JPY", Date: "2026-06-07", ValueMicro: 1}); err != nil {
		t.Fatal(err)
	}
	// Corrupt the log with a non-JSON line.
	f, err := os.OpenFile(filepath.Join(s.path, "2026.jsonl"), os.O_APPEND|os.O_WRONLY, fileMode)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("not json\n")
	f.Close()
	if _, err := s.Load(); err == nil {
		t.Fatal("expected error on malformed line")
	}
}

func TestYearReadSkipsOtherYearAndConcurrentCapturesPersist(t *testing.T) {
	s := tstore(t)
	if err := s.Append(Observation{Unit: "BTC", Currency: "JPY", Date: "2024-12-31", ValueMicro: 100}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.path, "2025.jsonl"), []byte("corrupt\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rows, _, err := s.ReportPricesYear(2024)
	if err != nil || len(rows) != 1 {
		t.Fatal("year read touched another year's log", rows, err)
	}
	if err := os.Remove(filepath.Join(s.path, "2025.jsonl")); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 12)
	for range 12 {
		go func() {
			results <- s.Append(Observation{Unit: "BTC", Currency: "JPY", Date: "2026-10-07", ValueMicro: 120})
		}()
	}
	for range 12 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.Load()
	if err != nil || len(all) != 13 {
		t.Fatal("lost concurrent captures", len(all), err)
	}
	ids := map[string]bool{}
	for _, o := range all {
		if o.EditID == "" || ids[o.EditID] {
			t.Fatal("duplicate edit ID")
		}
		ids[o.EditID] = true
	}
}
