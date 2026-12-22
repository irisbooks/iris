package pricestore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/money"
)

// A shared folder can hold links its author chose. No link in its store is
// followed: nothing is written outside it, and a user's own log is not copied
// into it.
func TestAFoldersStoreFollowsNoLinks(t *testing.T) {
	price := Observation{Unit: "XYZ", Currency: "USD", Date: "2026-01-05", Price: money.NewDecimal(5, 0)}
	for _, link := range []string{".irisbooks", ".irisbooks/prices", ".irisbooks/prices.jsonl", ".irisbooks/prices.lock", ".irisbooks/prices/2026.jsonl"} {
		for _, target := range []string{"existing", "missing"} {
			t.Run(link+" to "+target, func(t *testing.T) {
				parent, outside := t.TempDir(), t.TempDir()
				path := filepath.Join(parent, filepath.FromSlash(link))
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				const own = `{"unit":"OWN","currency":"USD","date":"2026-01-01","price":"5","origin":"local","recordedAt":"2026-01-01T00:00:00Z"}` + "\n"
				existing := filepath.Join(outside, "existing")
				if err := os.WriteFile(existing, []byte(own), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(outside, target), path); err != nil {
					t.Skip(err)
				}
				s := OpenFolder(parent)
				if err := s.Append(price); err == nil || !strings.Contains(err.Error(), path) {
					t.Errorf("Append: %v; want %s refused", err, link)
				}
				if _, err := s.Latest(); err == nil || !strings.Contains(err.Error(), path) {
					t.Errorf("Latest: %v; want %s refused", err, link)
				}
				entries, _ := os.ReadDir(outside)
				if raw, _ := os.ReadFile(existing); string(raw) != own || len(entries) != 1 {
					t.Errorf("outside now holds %v, %q", entries, raw)
				}
			})
		}
	}

	// The user's own store may be a link: people keep dotfiles that way.
	dir, real := t.TempDir(), t.TempDir()
	if err := os.Symlink(real, filepath.Join(dir, "prices")); err != nil {
		t.Skip(err)
	}
	if err := OpenAt(filepath.Join(dir, "prices.jsonl")).Append(price); err != nil {
		t.Errorf("the user's own linked store: %v", err)
	}
}
