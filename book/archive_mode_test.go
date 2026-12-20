package book

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConfig_IsArchive(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
		want bool
	}{
		{"no marker", Config{}, false},
		{
			"marker locked false",
			Config{Archive: &ArchiveMarker{Locked: false}},
			false,
		},
		{
			"marker locked true",
			Config{Archive: &ArchiveMarker{Locked: true}},
			true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cfg.IsArchive(); got != tc.want {
				t.Errorf("IsArchive = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestConfig_StrictAccountsEnabled(t *testing.T) {
	tru := true
	fal := false
	cases := []struct {
		name string
		cfg  Config
		want bool
	}{
		{"unset → strict (default)", Config{}, true},
		{"explicit true → strict", Config{StrictAccounts: &tru}, true},
		{"explicit false → lenient", Config{StrictAccounts: &fal}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cfg.StrictAccountsEnabled(); got != tc.want {
				t.Errorf("StrictAccountsEnabled = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestArchiveBannerLine(t *testing.T) {
	if got := ArchiveBannerLine(Config{}); got != "" {
		t.Errorf("non-archive should return empty banner, got %q", got)
	}
	cfg := Config{Archive: &ArchiveMarker{
		ArchivedAt: time.Date(2026, 4, 30, 15, 0, 0, 0, time.UTC),
		FiscalYear: 2025,
		Locked:     true,
	}}
	got := ArchiveBannerLine(cfg)
	want := "ARCHIVE — FY2025, archived 2026-04-30 (read-only)"
	if got != want {
		t.Errorf("banner = %q, want %q", got, want)
	}
}

func TestLoadConfigForCommand_NotABook(t *testing.T) {
	dir := t.TempDir()
	_, _, err := LoadConfigForCommand(dir)
	if err == nil {
		t.Fatal("expected error for empty dir")
	}
	if !errors.Is(err, ErrNotABook) {
		t.Errorf("expected ErrNotABook, got %v", err)
	}
}

func TestLoadConfigForCommand_LiveBook(t *testing.T) {
	dir := writeBook(t, false)
	_, archived, err := LoadConfigForCommand(dir)
	if err != nil {
		t.Fatalf("LoadConfigForCommand: %v", err)
	}
	if archived {
		t.Error("live book reported as archived")
	}
}

func TestLoadConfigForCommand_ArchivedBook(t *testing.T) {
	dir := writeBook(t, true)
	cfg, archived, err := LoadConfigForCommand(dir)
	if err != nil {
		t.Fatalf("LoadConfigForCommand: %v", err)
	}
	if !archived {
		t.Error("archived book reported as live")
	}
	if cfg.Archive == nil || cfg.Archive.FiscalYear != 2025 {
		t.Errorf("archive marker not parsed: %+v", cfg.Archive)
	}
}

func TestEnsureWritable(t *testing.T) {
	t.Run("not a book → nil", func(t *testing.T) {
		dir := t.TempDir()
		if err := EnsureWritable(dir); err != nil {
			t.Errorf("non-book should not refuse: %v", err)
		}
	})
	t.Run("live book → nil", func(t *testing.T) {
		dir := writeBook(t, false)
		if err := EnsureWritable(dir); err != nil {
			t.Errorf("live book should not refuse: %v", err)
		}
	})
	t.Run("archive → ErrArchiveReadOnly", func(t *testing.T) {
		dir := writeBook(t, true)
		err := EnsureWritable(dir)
		if err == nil {
			t.Fatal("expected refusal on archive")
		}
		if !errors.Is(err, ErrArchiveReadOnly) {
			t.Errorf("expected ErrArchiveReadOnly, got %v", err)
		}
		if !strings.Contains(err.Error(), "FY2025") {
			t.Errorf("error should name FY: %v", err)
		}
	})
}

// writeBook creates a minimal book layout under a temp dir. When
// archived, the config carries the archive marker.
func writeBook(t *testing.T, archived bool) string {
	t.Helper()
	dir := t.TempDir()
	configDir := filepath.Join(dir, "config")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	body := "schema_version: 1\nbook_id: test-book\nname: Test\nregion: JP\nlanguage: en\nfiscal_start_month: 1\ncurrency: JPY\ncreated_at: 2025-01-01T00:00:00Z\n"
	if archived {
		body += "archive:\n  archived_at: 2026-04-30T15:00:00Z\n  source_book_id: BOOK#abc\n  fiscal_year: 2025\n  seal_ref: seals/yearly/2025.json\n  locked: true\n"
	}
	if err := os.WriteFile(filepath.Join(configDir, "book.yaml"), []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	return dir
}
