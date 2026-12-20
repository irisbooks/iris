package creation

import (
	"fmt"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
)

const PresetVersion = "2026.11.1"

// Specification is a resolved creation choice, not a policy inherited by a Book.
// Only static definitions are copied. No package is compiled or evaluated.
type Specification struct {
	Config       book.Config
	Preset       string
	ChartVariant string
	Notes        []string
	copies       []book.SeedFile
}

// Plan receives the host's resolved config and assembles static preset choices.
// It does not infer legal facts or supply a runtime inheritance relationship.
func Plan(cfg book.Config, preset, chart string) (Specification, error) {
	if preset == "" {
		preset = "business"
	}
	if chart == "" {
		chart = "general"
	}
	switch preset {
	case "personal":
		if chart != "general" && chart != "household" {
			return Specification{}, fmt.Errorf("personal preset uses the household chart; business chart variant %q is incompatible", chart)
		}
		chart = "household"
	case "business":
		if chart == "household" {
			return Specification{}, fmt.Errorf("use the personal preset for the household chart")
		}
		valid := false
		for _, variant := range book.ChartVariants(cfg.Region) {
			valid = valid || chart == variant
		}
		if !valid {
			return Specification{}, fmt.Errorf("unknown business chart variant %q for region %s", chart, cfg.Region)
		}
	default:
		return Specification{}, fmt.Errorf("unknown creation preset %q; use personal or business", preset)
	}
	if cfg.Overlay == "" && cfg.Overlays == nil {
		// Every region starts with the same carried packages; a business
		// Book's region packages are added afterwards (RegionPins).
		cfg.Overlays = CommonPins()
	}
	extra := make(map[string]any, len(cfg.Extra)+1)
	for key, value := range cfg.Extra {
		extra[key] = value
	}
	extra["creation"] = map[string]any{"preset": preset, "version": PresetVersion}
	cfg.Extra = extra
	pins := cfg.Overlays
	if pins == nil && cfg.Overlay != "" {
		pins = []string{cfg.Overlay}
	}
	copies, err := overlay.EmbeddedSeedFiles(pins)
	if err != nil {
		return Specification{}, err
	}
	return Specification{Config: cfg, Preset: preset, ChartVariant: chart, copies: copies, Notes: SetupNotes()}, nil
}

func SetupNotes() []string {
	return []string{
		"Review the fiscal year, currency and accounts before entering records.",
		"Personal/business describes setup intent. Legal entity and tax applicability remain independent facts; no tax exemption or corporation status is inferred.",
		"Configure account mappings and commodity gain accounts when those operations are needed. Use iris status for the selected Book definitions and unresolved inputs.",
	}
}

func (s Specification) SeedFiles() ([]book.SeedFile, error) {
	seeds, err := book.SeedFiles(s.Config, s.ChartVariant)
	if err != nil {
		return nil, err
	}
	out := append([]book.SeedFile(nil), s.copies...)
	return append(out, seeds...), nil
}

// Resolve region before selecting static chart/package defaults. It performs no
// I/O, clock reads or ID generation; those stay with the host creation path.
func planInit(opts book.InitOptions) (book.InitOptions, error) {
	region, _, err := book.ResolveRegionCurrency(opts.Region, opts.Currency)
	if err != nil {
		return opts, fmt.Errorf("init: %w", err)
	}
	spec, err := Plan(book.Config{Region: region, Overlay: opts.Overlay, Overlays: opts.Overlays, Extra: opts.Extra}, strings.TrimSpace(opts.Preset), opts.ChartVariant)
	if err != nil {
		return opts, err
	}
	opts.Overlay, opts.Overlays, opts.Extra = spec.Config.Overlay, spec.Config.Overlays, spec.Config.Extra
	opts.ChartVariant = spec.ChartVariant
	opts.SnapshotFiles = spec.copies
	return opts, nil
}
