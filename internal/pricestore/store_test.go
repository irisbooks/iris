package pricestore

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/irisbooks/iris/money"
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
	if err := s.Append(Observation{Unit: "BTC", Currency: "JPY", Date: "2026-06-07", Price: money.NewDecimal(9_850_000_000_000, 6), Source: "coingecko"}); err != nil {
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
	if o.Price != money.NewDecimal(9_850_000_000_000, 6) {
		t.Errorf("Price = %s", o.Price)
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
		{Unit: "BTC", Currency: "JPY", Date: "2026-06-07", Price: money.NewDecimal(100, 6), RecordedAt: base},
		{Unit: "BTC", Currency: "JPY", Date: "2026-06-07", Price: money.NewDecimal(200, 6), RecordedAt: base.Add(time.Hour)},
		{Unit: "ETH", Currency: "JPY", Date: "2026-06-07", Price: money.NewDecimal(50, 6), RecordedAt: base},
	}
	folded := Fold(obs)
	if len(folded) != 2 {
		t.Fatalf("want 2 cells, got %d", len(folded))
	}
	btc := folded["BTC\x00JPY\x002026-06-07"]
	if btc.Price != money.NewDecimal(200, 6) {
		t.Errorf("BTC latest = %s, want 0.0002", btc.Price)
	}
}

func TestFoldDistinguishesCurrencyAndDate(t *testing.T) {
	base := time.Date(2026, 6, 7, 0, 0, 0, 0, time.UTC)
	obs := []Observation{
		{Unit: "BTC", Currency: "JPY", Date: "2026-06-07", Price: money.NewDecimal(1, 6), RecordedAt: base},
		{Unit: "BTC", Currency: "USD", Date: "2026-06-07", Price: money.NewDecimal(2, 6), RecordedAt: base},
		{Unit: "BTC", Currency: "JPY", Date: "2026-06-06", Price: money.NewDecimal(3, 6), RecordedAt: base},
	}
	if got := len(Fold(obs)); got != 3 {
		t.Fatalf("want 3 distinct cells, got %d", got)
	}
}

func TestLatestSorted(t *testing.T) {
	s := tstore(t)
	base := time.Date(2026, 6, 7, 0, 0, 0, 0, time.UTC)
	_ = s.Append(Observation{Unit: "ETH", Currency: "JPY", Date: "2026-06-07", Price: money.NewDecimal(1, 6), RecordedAt: base})
	_ = s.Append(Observation{Unit: "BTC", Currency: "JPY", Date: "2026-06-07", Price: money.NewDecimal(2, 6), RecordedAt: base})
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
	if err := s.Append(Observation{Unit: "BTC", Currency: "JPY", Date: "2026-06-07", Price: money.NewDecimal(1, 6)}); err != nil {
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
	if err := s.Append(Observation{Unit: "BTC", Currency: "JPY", Date: "2024-12-31", Price: money.NewDecimal(100, 6)}); err != nil {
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
			results <- s.Append(Observation{Unit: "BTC", Currency: "JPY", Date: "2026-10-07", Price: money.NewDecimal(120, 6)})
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

// A write that never finished leaves a line cut short. Wherever it stopped,
// the prices before it still read, reading changes nothing, and the next
// price starts a line of its own.
func TestAnUnfinishedWriteLosesOnlyItself(t *testing.T) {
	price := func(unit string) Observation {
		return Observation{Unit: unit, Currency: "JPY", Date: "2026-06-07", Price: money.NewDecimal(5, 1), Source: "取引所\n"}
	}
	s := tstore(t)
	for _, unit := range []string{"BTC", "ETH"} {
		if err := s.Append(price(unit)); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(s.path, "2026.jsonl")
	whole, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	first := bytes.IndexByte(whole, '\n') + 1
	for cut := first; cut < len(whole); cut++ {
		torn := whole[:cut]
		if err := os.WriteFile(file, torn, fileMode); err != nil {
			t.Fatal(err)
		}
		// Only the newline missing: the event is whole and counts.
		want := 1
		if cut == len(whole)-1 {
			want = 2
		}
		if got, err := s.Load(); err != nil || len(got) != want {
			t.Fatalf("cut at %d: %d prices, %v; want %d", cut, len(got), err, want)
		}
		if after, _ := os.ReadFile(file); !bytes.Equal(after, torn) {
			t.Fatalf("cut at %d: reading changed the log", cut)
		}
		if err := s.Append(price("SOL")); err != nil {
			t.Fatalf("cut at %d: %v", cut, err)
		}
		if err := s.Apply([]Observation{{Unit: "XRP", Currency: "JPY", Date: "2026-06-07", Price: money.NewDecimal(1, 0), Revision: 1}}, ""); err != nil {
			t.Fatalf("cut at %d: %v", cut, err)
		}
		if got, err := s.Load(); err != nil || len(got) != want+2 || got[0].Unit != "BTC" {
			t.Fatalf("cut at %d, then appended: %+v, %v", cut, got, err)
		}
	}
}

// Synced prices are appended by another path, which mends the end too.
func TestApplyMendsAnUnfinishedWrite(t *testing.T) {
	s := tstore(t)
	row := Observation{Unit: "BTC", Currency: "JPY", Date: "2026-06-07", Price: money.NewDecimal(1, 0), Revision: 1}
	if err := s.Apply([]Observation{row}, ""); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(s.path, "2026.jsonl")
	whole, _ := os.ReadFile(file)
	if err := os.WriteFile(file, append(whole, `{"unit":"ET`...), fileMode); err != nil {
		t.Fatal(err)
	}
	row.Unit = "ETH"
	if err := s.Apply([]Observation{row}, ""); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Load(); err != nil || len(got) != 2 {
		t.Fatalf("%+v, %v", got, err)
	}
}

// Only the end of a log can be an unfinished write. A cut line with others
// after it, or a last line that is no price at all, is damage to report.
func TestLoadStillRejectsDamage(t *testing.T) {
	s := tstore(t)
	if err := s.Append(Observation{Unit: "BTC", Currency: "JPY", Date: "2026-06-07", Price: money.NewDecimal(1, 0)}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(s.path, "2026.jsonl")
	whole, _ := os.ReadFile(file)
	for name, log := range map[string]string{
		"cut in the middle":      `{"unit":"ET` + "\n" + string(whole),
		"cut but terminated":     string(whole) + `{"unit":"ET` + "\n",
		"no price, unterminated": string(whole) + "not json",
	} {
		if err := os.WriteFile(file, []byte(log), fileMode); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Load(); err == nil {
			t.Errorf("%s: read without an error", name)
		}
	}
}
