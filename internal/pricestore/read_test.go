package pricestore

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/internal/filelock"
	"github.com/irisbooks/iris/money"
)

// readAll is every call that only reads.
func readAll(t *testing.T, s *Store) {
	t.Helper()
	for name, read := range map[string]func() error{
		"Load":             func() error { _, err := s.Load(); return err },
		"Latest":           func() error { _, err := s.Latest(); return err },
		"Pending":          func() error { _, err := s.Pending(); return err },
		"Conflicts":        func() error { _, err := s.Conflicts(); return err },
		"ReportPrices":     func() error { _, _, err := s.ReportPrices(); return err },
		"ReportPricesYear": func() error { _, _, err := s.ReportPricesYear(2026); return err },
		"State":            func() error { _, err := s.State(); return err },
	} {
		if err := read(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func filesUnder(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	if err := filepath.WalkDir(root, func(path string, _ fs.DirEntry, err error) error { out = append(out, path); return err }); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestReadingCreatesNothing(t *testing.T) {
	root := t.TempDir()
	readAll(t, OpenAt(filepath.Join(root, "iris", fileName)))
	if got := filesUnder(t, root); len(got) != 1 {
		t.Errorf("reading a store that doesn't exist left %v", got)
	}

	// Nor does it split a legacy file into years.
	s := OpenAt(filepath.Join(root, fileName))
	legacy := `{"unit":"BTC","currency":"JPY","date":"2025-12-31","valueMicro":9000000000000,"origin":"local","recordedAt":"2025-12-31T00:00:00Z"}
{"unit":"BTC","currency":"JPY","date":"2026-01-01","valueMicro":155500000,"origin":"local","recordedAt":"2026-01-01T00:00:00Z"}
`
	if err := os.WriteFile(s.legacy, []byte(legacy), fileMode); err != nil {
		t.Fatal(err)
	}
	readAll(t, s)
	if got := filesUnder(t, root); !slices.Equal(got, []string{root, s.legacy}) {
		t.Errorf("reading a legacy log left %v", got)
	}

	// The next write splits it, and what was read before still names the
	// same edits.
	before, err := s.Pending()
	if err != nil || len(before) != 2 || before[0].Price != money.NewDecimal(9_000_000, 0) || before[1].Price != money.NewDecimal(1555, 1) {
		t.Fatalf("legacy prices read as %+v, %v", before, err)
	}
	if one, _, err := s.ReportPricesYear(2025); err != nil || len(one) != 1 || one[0].Date != "2025-12-31" {
		t.Errorf("one year of a legacy log = %+v, %v", one, err)
	}
	if err := s.Append(Observation{Unit: "ETH", Currency: "JPY", Date: "2026-01-02", Price: money.NewDecimal(1, 0)}); err != nil {
		t.Fatal(err)
	}
	after, err := s.Pending()
	if err != nil || len(after) != 3 || !slices.Equal(after[:2], before) {
		t.Errorf("after the split:\n%+v\nbefore:\n%+v\n%v", after, before, err)
	}
}

func TestAPriceKeepsItsPlaces(t *testing.T) {
	s := tstore(t)
	want, err := money.ParseDecimal("0.0000123456")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Append(Observation{Unit: "COIN", Currency: "USD", Date: "2026-06-07", Price: want}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Latest(); err != nil || len(got) != 1 || got[0].Price != want {
		t.Errorf("read back %+v, %v", got, err)
	}
	raw, err := os.ReadFile(filepath.Join(s.path, "2026.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"price":"0.0000123456"`) {
		t.Errorf("the log holds %s", raw)
	}
}

// Readers don't wait for each other, and wait for a writer.
func TestReadersWaitOnlyForAWriter(t *testing.T) {
	s := tstore(t)
	if err := s.Append(Observation{Unit: "BTC", Currency: "JPY", Date: "2026-06-07", Price: money.NewDecimal(1, 0)}); err != nil {
		t.Fatal(err)
	}
	read := func() chan error {
		done := make(chan error, 1)
		go func() { _, err := s.Load(); done <- err }()
		return done
	}
	unlock, err := filelock.RLock(t.Context(), s.path+".lock")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-read():
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("a reader waited for another")
	}
	unlock()

	unlock, err = filelock.Lock(t.Context(), s.path+".lock")
	if err != nil {
		t.Fatal(err)
	}
	waiting := read()
	select {
	case <-waiting:
		t.Error("a reader didn't wait for the writer")
	case <-time.After(100 * time.Millisecond):
	}
	unlock()
	if err := <-waiting; err != nil {
		t.Error(err)
	}
}
