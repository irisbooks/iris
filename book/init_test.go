package book

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// readGuide returns the rendered AGENTS.md of a freshly-initialized book.
func readGuide(t *testing.T, root string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
	if err != nil {
		t.Fatalf("read AGENTS.md: %v", err)
	}
	return string(b)
}

// TestInitAgentGuide pins what a new book's AGENTS.md says in every book
// language: it is the English template, pointing to the bundled manual
// chapter, with no posting policy of its own.
func TestInitAgentGuide(t *testing.T) {
	template, err := AgentGuide()
	if err != nil {
		t.Fatal(err)
	}
	for _, language := range []string{"en", "ja"} {
		t.Run(language, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "book")
			if _, err := InitBook(InitOptions{Path: root, Name: "guide-test", Region: "JP", Language: language}); err != nil {
				t.Fatalf("InitBook: %v", err)
			}
			guide := readGuide(t, root)
			if guide != string(template) || !strings.Contains(guide, "working-in-a-book") {
				t.Errorf("AGENTS.md is not the shared template:\n%s", guide)
			}
			if strings.Contains(strings.ToLower(guide), "posting policy") {
				t.Errorf("AGENTS.md carries a posting policy:\n%s", guide)
			}
		})
	}
}

// TestInstallGuides pins what a clone adds: the three local guides, the
// shared AGENTS.md, nothing overwritten, and no synced notes/ starters.
func TestInstallGuides(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wrote, err := InstallGuides(root, "ja")
	if err != nil {
		t.Fatalf("InstallGuides: %v", err)
	}
	if got := strings.Join(wrote, ","); got != "AGENTS.md,README.md" {
		t.Errorf("wrote %q, want AGENTS.md,README.md (CLAUDE.md already existed)", got)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "CLAUDE.md")); string(b) != "mine\n" {
		t.Errorf("existing CLAUDE.md was overwritten: %q", b)
	}
	if template, err := AgentGuide(); err != nil || readGuide(t, root) != string(template) {
		t.Errorf("AGENTS.md is not the shared template (err %v)", err)
	}
	if _, err := os.Stat(filepath.Join(root, "notes")); !os.IsNotExist(err) {
		t.Errorf("notes/ should not be created by InstallGuides (it syncs)")
	}
	again, err := InstallGuides(root, "ja")
	if err != nil || len(again) != 0 {
		t.Errorf("second run wrote %v (err %v), want nothing", again, err)
	}
}

func TestInitUnitTemplate(t *testing.T) {
	for _, tc := range []struct {
		name, region, currency string
		scale                  int
		units                  []UnitDef
	}{
		{name: "JP defaults", region: "JP", currency: "JPY", scale: 0},
		{name: "US defaults", region: "US", currency: "USD", scale: 2},
		{name: "caller units", region: "JP", currency: "JPY", scale: 0,
			units: []UnitDef{{Symbol: "USD", Scale: 2, Name: "US Dollar"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "book")
			if _, err := InitBook(InitOptions{Path: root, Region: tc.region, Units: tc.units}); err != nil {
				t.Fatal(err)
			}
			cfg, err := ParseConfigFile(filepath.Join(root, FileBook))
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Currency != tc.currency || cfg.Scale != tc.scale {
				t.Fatalf("currency/scale = %s/%d, want %s/%d", cfg.Currency, cfg.Scale, tc.currency, tc.scale)
			}
			if !reflect.DeepEqual(cfg.Units, tc.units) {
				t.Fatalf("persisted units = %+v, want %+v", cfg.Units, tc.units)
			}
		})
	}
}

func TestAgentGuideSharedByLocalAndCloudStarters(t *testing.T) {
	for _, language := range []string{"en", "ja", "fr"} {
		t.Run(language, func(t *testing.T) {
			root := t.TempDir()
			cfg, err := InitBook(InitOptions{Path: root, Language: language, Region: "JP"})
			if err != nil {
				t.Fatal(err)
			}
			seeds, err := SeedFiles(cfg, "")
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, seed := range seeds {
				if seed.Path == FileAgents {
					found = true
					if string(seed.Content) != readGuide(t, root) || !IsSyncable(seed.Path) {
						t.Fatal("local and cloud starter contracts differ or do not sync")
					}
				}
			}
			if !found {
				t.Fatal("cloud starter has no AGENTS.md")
			}
			if _, err := os.Stat(filepath.Join(root, FileLLMGuide)); !os.IsNotExist(err) {
				t.Fatal("new book still ships a second legacy contract")
			}
		})
	}
}

func TestInstallGuidesPreservesExistingAndLegacyPolicies(t *testing.T) {
	for _, existing := range []string{FileAgents, FileLLMGuide} {
		t.Run(existing, func(t *testing.T) {
			root := t.TempDir()
			custom := "# My policy\nPost only when I ask; keep this custom exception.\n"
			if err := os.WriteFile(filepath.Join(root, existing), []byte(custom), 0644); err != nil {
				t.Fatal(err)
			}
			if _, err := InstallGuides(root, "ja"); err != nil {
				t.Fatal(err)
			}
			if got := readGuide(t, root); got != custom {
				t.Fatalf("custom policy replaced: %s", got)
			}
			if body, err := os.ReadFile(filepath.Join(root, existing)); err != nil || string(body) != custom {
				t.Fatal("existing guide was changed", err)
			}
		})
	}
}

func TestInstallGuidesDoesNotCreatePolicyInLockedArchive(t *testing.T) {
	root := writeBook(t, true)
	if _, err := InstallGuides(root, "en"); !errors.Is(err, ErrArchiveReadOnly) {
		t.Fatalf("locked archive accepted a new policy file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, FileAgents)); !os.IsNotExist(err) {
		t.Fatal("archive was modified")
	}
}
