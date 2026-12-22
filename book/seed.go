package book

import (
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/irisbooks/iris/book/booktext"
)

// SeedFile is one starter file for a newly created book. Content is
// canonical (Canonicalize(Content) == Content), so callers can hash or
// upload the bytes without re-normalizing.
type SeedFile struct {
	Path    string // book-relative, e.g. "config/book.yaml"
	Content []byte
}

// SeedFiles renders the minimal files a book needs to be valid and
// cloneable: config/book.yaml from cfg, and the region+variant+language
// default chart as config/chart-of-accounts.yaml, plus the rendered AGENTS.md.
//
// cfg must be fully resolved — SeedFiles applies no defaulting. InitBook
// owns the CLI-side defaulting; the sync server assembles its Config from
// the create-book input via the exported Default* helpers. Both callers
// render through this one function so a server-born book and a locally
// initialized one start from identical bytes.
func SeedFiles(cfg Config, chartVariant string) ([]SeedFile, error) {
	y, err := marshalYAMLCanonical(cfg)
	if err != nil {
		return nil, fmt.Errorf("seed: encode book.yaml: %w", err)
	}
	chart, err := ChartTemplate(cfg.Region, chartVariant, cfg.Language)
	if err != nil {
		return nil, fmt.Errorf("seed: %w", err)
	}
	agents, err := AgentGuide()
	if err != nil {
		return nil, err
	}
	return []SeedFile{
		{Path: FileBook, Content: y},
		{Path: FileChart, Content: booktext.Canonicalize(chart)},
		{Path: FileAgents, Content: agents},
	}, nil
}

// ChartTemplate returns the embedded starter chart for a region+variant+
// language combination. Lookup order: variant-specific → the region's
// chart in the book's language → the region's chart in English → the
// region-neutral default (book language, then English). A region with no
// chart of its own gets the neutral one, never another region's: the
// region-shaped charts (JP-*: 青色申告 categories) mean nothing elsewhere.
func ChartTemplate(region, variant, language string) ([]byte, error) {
	var candidates []string
	if variant == "household" {
		for _, lang := range []string{language, "en"} {
			if raw, err := TemplatesFS.ReadFile("templates/charts/household-" + lang + ".yaml"); err == nil {
				return raw, nil
			}
		}
		return nil, fmt.Errorf("no household chart template for language %s", language)
	}
	if variant != "" && variant != "general" {
		candidates = append(candidates, fmt.Sprintf("templates/charts/%s-%s-%s.yaml", region, variant, language))
	}
	candidates = append(candidates,
		fmt.Sprintf("templates/charts/%s-%s.yaml", region, language),
		fmt.Sprintf("templates/charts/%s-en.yaml", region),
		fmt.Sprintf("templates/charts/default-%s.yaml", language),
		"templates/charts/default-en.yaml",
	)
	for _, key := range candidates {
		if b, err := TemplatesFS.ReadFile(key); err == nil {
			return b, nil
		}
	}
	return nil, fmt.Errorf("no chart template found for region=%s variant=%s language=%s", region, variant, language)
}

// ChartVariants lists the starter-chart variants a region offers:
// "general" plus every <region>-<variant>-<lang>.yaml template embedded.
// A region with no variant templates (or no chart at all, which falls
// back to the neutral default) offers "general" only.
func ChartVariants(region string) []string {
	seen := map[string]bool{}
	entries, _ := fs.ReadDir(TemplatesFS, "templates/charts")
	for _, e := range entries {
		parts := strings.Split(strings.TrimSuffix(e.Name(), ".yaml"), "-")
		if len(parts) == 3 && parts[0] == region {
			seen[parts[1]] = true
		}
	}
	variants := make([]string, 0, len(seen)+1)
	for v := range seen {
		variants = append(variants, v)
	}
	sort.Strings(variants)
	return append([]string{"general"}, variants...)
}
