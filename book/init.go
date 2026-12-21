package book

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/irisbooks/iris/clock"
	"github.com/irisbooks/iris/idgen"
)

// InitOptions captures everything needed to scaffold a new book.
//
// Region is required. Other zero-valued fields fall back to a default
// (Currency and Language to the region's primary ones, Name to
// filepath.Base of Path, FiscalStart to January, etc.) so callers from different
// contexts don't each re-implement the same defaulting logic.
type InitOptions struct {
	Path             string         // book root (required)
	Name             string         // display name (defaults to base of Path)
	Region           string         // ISO 3166-1 alpha-2 (required: JP | US)
	Language         string         // ISO 639-1 (default: region primary)
	FiscalStartMonth int            // 1-12 (default: 1)
	FiscalYear       int            // the year the book covers (default: the one holding today)
	Currency         string         // ISO 4217 (default: region primary)
	Scale            int            // minor-unit exponent; default: DefaultScale(Currency)
	ChartVariant     string         // "general" | "it" | "food" (default: "general")
	Preset           string         // creation intent, resolved by iris/creation; no runtime inheritance
	Extra            map[string]any // ordinary config extension data supplied by the creation planner
	// Overlay is one exact function pin to record in book.yaml. Creation
	// presets supply their complete selection through Overlays instead.
	// This package never infers a selection from region; empty means off.
	Overlay  string
	Overlays []string
	// SnapshotFiles are frozen package copies supplied by the creation planner.
	// They are written before the config selecting them.
	SnapshotFiles []SeedFile
	// Units, when non-nil, is the unit table to seed into book.yaml; nil
	// seeds the region's starter table. InitBook never reaches the network.
	Units []UnitDef
}

// InitBook scaffolds a new IrisBooks book at opts.Path. Returns the
// resolved Config (after defaulting) so callers can surface it back to
// the user. It refuses to run if Path is already a book.
//
// This is the single authoritative init implementation — the iris CLI and
// the desktop first-run wizard both call it; resolving defaulting rules in
// one place keeps the two surfaces from drifting apart.
// seedUnits picks the unit table to write into a new book.yaml: the
// caller's table when given, else the region's starter table (empty today;
// a book adds units to book.yaml as it needs them).
func seedUnits(opts InitOptions) []UnitDef {
	if opts.Units != nil {
		return opts.Units
	}
	return DefaultUnits(opts.Region)
}

func InitBook(opts InitOptions) (Config, error) {
	if opts.Path == "" {
		return Config{}, fmt.Errorf("init: path is required")
	}
	if IsBook(opts.Path) {
		return Config{}, fmt.Errorf("init: %s is already a book", opts.Path)
	}

	region, currency, err := ResolveRegionCurrency(opts.Region, opts.Currency)
	if err != nil {
		return Config{}, fmt.Errorf("init: %w", err)
	}
	opts.Region, opts.Currency = region, currency
	if opts.Language == "" {
		opts.Language = RegionLanguage(opts.Region)
	}
	if opts.FiscalStartMonth == 0 {
		opts.FiscalStartMonth = 1
	}
	if opts.FiscalYear == 0 {
		opts.FiscalYear = FiscalYearForDate(Today(opts.Region), opts.FiscalStartMonth)
	}
	if opts.Scale == 0 {
		// Fall through to scale=0 silently for unknown currencies; the
		// validator stays quiet there too. Known currencies get their
		// conventional scale.
		opts.Scale, _ = DefaultScale(opts.Currency)
	}
	if err := CheckCurrencyScale(opts.Scale); err != nil {
		return Config{}, fmt.Errorf("init: %w", err)
	}
	if opts.Name == "" {
		opts.Name = filepath.Base(opts.Path)
	}
	switch opts.ChartVariant {
	case "", "general", "it", "food", "household":
		if opts.ChartVariant == "" {
			opts.ChartVariant = "general"
		}
	default:
		return Config{}, fmt.Errorf("init: chart variant %q not recognized (use: general | it | food | household)", opts.ChartVariant)
	}

	if err := EnsureStandardDirs(opts.Path); err != nil {
		return Config{}, fmt.Errorf("init: create dirs: %w", err)
	}

	// Mint the local id and write `.iris/local-id` before book.yaml so a
	// crash between the two leaves the book recoverable (book.yaml is
	// the user-facing primary; we'd rather miss `.iris/local-id` than
	// the reverse).
	localID := string(idgen.NewLocalBookID())
	if err := writeLocalIDFile(opts.Path, localID); err != nil {
		return Config{}, fmt.Errorf("init: write local-id: %w", err)
	}

	cfg := Config{
		SchemaVersion:    SchemaVersion,
		BookID:           localID,
		Name:             opts.Name,
		Region:           opts.Region,
		Overlay:          opts.Overlay,
		Overlays:         opts.Overlays,
		Language:         opts.Language,
		Currency:         opts.Currency,
		Scale:            opts.Scale,
		FiscalStartMonth: opts.FiscalStartMonth,
		FiscalYear:       opts.FiscalYear,
		Units:            seedUnits(opts),
		CreatedAt:        clock.Now().Round(time.Second),
		Extra:            opts.Extra,
	}
	// book.yaml + chart render through SeedFiles — the same code the sync
	// server uses to seed a wizard-created cloud book — so a server-born
	// book and a locally-initialized one start from identical bytes.
	seeds, err := SeedFiles(cfg, opts.ChartVariant)
	if err != nil {
		return Config{}, fmt.Errorf("init: %w", err)
	}
	for _, sf := range append(opts.SnapshotFiles, seeds...) {
		if err := writeFileAtomic(filepath.Join(opts.Path, sf.Path), sf.Content); err != nil {
			return Config{}, fmt.Errorf("init: write %s: %w", sf.Path, err)
		}
	}

	if err := copyUniversalTemplates(opts.Path); err != nil {
		return Config{}, fmt.Errorf("init: copy templates: %w", err)
	}
	if err := copyLangTemplates(opts.Path, opts.Language); err != nil {
		return Config{}, fmt.Errorf("init: copy language templates: %w", err)
	}
	if err := writeAgentGuide(opts.Path); err != nil {
		return Config{}, fmt.Errorf("init: write %s: %w", FileAgents, err)
	}

	return cfg, nil
}

// copyUniversalTemplates walks the embedded templates directory and copies
// every file that isn't under charts/ or lang/ (those are handled by
// SeedFiles and copyLangTemplates respectively), or AGENTS.md
// (writeAgentGuide).
func copyUniversalTemplates(dst string) error {
	return fs.WalkDir(TemplatesFS, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(path, "templates/")
		if rel == "templates" || rel == "" {
			return nil
		}
		if strings.HasPrefix(rel, "charts/") || rel == "charts" {
			return nil
		}
		if strings.HasPrefix(rel, "lang/") || rel == "lang" {
			return nil
		}
		if rel == FileAgents {
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := TemplatesFS.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}

// writeAgentGuide writes the same AGENTS.md bytes SeedFiles gives a book
// created in the cloud.
func writeAgentGuide(dst string) error {
	guide, err := AgentGuide()
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dst, FileAgents), guide, 0o644)
}

// copyLangTemplates copies language-specific templates (CLAUDE.md,
// README.md, notes/*.md) from templates/lang/<language>/ into dst. Falls
// back to lang/en when the requested language isn't shipped.
func copyLangTemplates(dst, language string) error {
	root := fmt.Sprintf("templates/lang/%s", language)
	if _, err := fs.Stat(TemplatesFS, root); err != nil {
		root = "templates/lang/en"
		if _, err := fs.Stat(TemplatesFS, root); err != nil {
			return fmt.Errorf("no language templates available (neither %s nor en)", language)
		}
	}
	return fs.WalkDir(TemplatesFS, root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(path, root+"/")
		if rel == root || rel == "" || path == root {
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := TemplatesFS.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}

// InstallGuides fills missing agent and human entry files without replacing
// user content. AGENTS.md syncs; README.md and tool forwards stay local.
// A book that already has an AGENTS.md keeps it, and an older local book's
// LLM-GUIDE.md becomes its AGENTS.md, so instructions the owner wrote are
// never replaced.
func InstallGuides(dst, language string) ([]string, error) {
	var wrote []string
	for _, name := range []string{FileAgents, FileClaude, "README.md"} {
		target := filepath.Join(dst, name)
		if info, err := os.Lstat(target); err == nil {
			if name == FileAgents && !info.Mode().IsRegular() {
				return wrote, fmt.Errorf("agent guide %s is not a regular file", target)
			}
			continue
		} else if !os.IsNotExist(err) {
			return wrote, err
		}
		var body []byte
		var err error
		if name == FileAgents {
			if err := EnsureWritable(dst); err != nil {
				return wrote, err
			}
			legacy := filepath.Join(dst, FileLLMGuide)
			if info, statErr := os.Lstat(legacy); statErr == nil {
				if !info.Mode().IsRegular() {
					return wrote, fmt.Errorf("legacy guide %s is not a regular file", legacy)
				}
				body, err = os.ReadFile(legacy)
			} else if !os.IsNotExist(statErr) {
				return wrote, statErr
			} else {
				body, err = AgentGuide()
			}
		} else {
			body, err = readLangFile(language, name)
		}
		if err != nil {
			return wrote, err
		}
		file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return wrote, err
		}
		_, writeErr := file.Write(body)
		closeErr := file.Close()
		if writeErr != nil {
			return wrote, writeErr
		}
		if closeErr != nil {
			return wrote, closeErr
		}
		wrote = append(wrote, name)
	}
	return wrote, nil
}
