package validate

import (
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookedit"
	"github.com/irisbooks/iris/book/booktext"
	"github.com/irisbooks/iris/jsonx"
)

const MaxSourceViews = book.MaxSourceViews
const maxResolvedSourceBytes = 16 << 20

type JournalViewPayload struct {
	View    string
	Journal book.Journal
}

type JournalSourceViews struct {
	Names   []string `json:"names"`
	Default string   `json:"default"`
	Dates   []string `json:"dates"`
}

func ParseJournalViewMetadata(raw string) (JournalSourceViews, error) {
	var metadata JournalSourceViews
	if raw == "" || raw == "{}" {
		return metadata, nil
	}
	if len(raw) > 4096 {
		return metadata, fmt.Errorf("journal view metadata exceeds limits")
	}
	if err := jsonv2.Unmarshal([]byte(raw), &metadata); err != nil {
		return metadata, err
	}
	if len(metadata.Names) == 0 || len(metadata.Names) > MaxSourceViews || len(metadata.Dates) == 0 || len(metadata.Dates) > MaxSourceViews {
		return metadata, fmt.Errorf("invalid journal view metadata")
	}
	return metadata, nil
}

func (p *ParsedPayload) JournalViewMetadata() (string, error) {
	if len(p.JournalViews) == 0 {
		return "{}", nil
	}
	metadata := JournalSourceViews{Names: p.SourceViewNames, Default: p.SourceViews.Default, Dates: []string{}}
	seen := map[string]bool{}
	for _, view := range p.JournalViews {
		date := view.Journal.Date.Format("2006-01-02")
		if !seen[date] {
			metadata.Dates = append(metadata.Dates, date)
			seen[date] = true
		}
	}
	sort.Strings(metadata.Dates)
	raw, err := jsonx.Marshal(metadata)
	return string(raw), err
}

// SourceViewSet reads only the host-owned declaration metadata in the fixed
// config projection. It contains no package definitions or evaluated policy.
func SourceViewSet(extra map[string]any) (booktext.ViewSet, error) {
	value, named := extra["views"]
	if !named {
		return booktext.ViewSet{Names: []string{""}}, nil
	}
	raw, err := jsonx.Marshal(value)
	if err != nil || len(raw) > 4096 {
		return booktext.ViewSet{}, fmt.Errorf("invalid stored view declarations")
	}
	var metadata struct {
		Names   []string `json:"names"`
		Default string   `json:"default"`
	}
	if err := jsonv2.Unmarshal(raw, &metadata); err != nil {
		return booktext.ViewSet{}, err
	}
	if len(metadata.Names) == 0 || len(metadata.Names) > MaxSourceViews {
		return booktext.ViewSet{}, fmt.Errorf("stored view declarations exceed limits")
	}
	set := booktext.ViewSet{Names: metadata.Names, Default: metadata.Default}
	seen := map[string]bool{}
	for _, name := range set.Names {
		if name == "" || seen[name] {
			return booktext.ViewSet{}, fmt.Errorf("invalid stored view identity")
		}
		seen[name] = true
	}
	if _, err := set.Select(set.Default); err != nil {
		return booktext.ViewSet{}, err
	}
	return set, nil
}

// ValidateSourcePathWithUnits preserves the unresolved source while checking
// each declared config/journal variant with ordinary native parsing. It never
// compiles or evaluates Overlay expressions. scale, units and region are
// the book's, as ValidatePathWithUnits takes them.
func ValidateSourcePathWithUnits(path string, body []byte, contentType string, scale int, units book.Units, region string, set booktext.ViewSet) (*ParsedPayload, error) {
	if path != book.FileBook && !strings.HasPrefix(path, book.DirJournals+"/") && !strings.HasPrefix(path, book.DirAssets+"/") {
		return ValidatePathWithUnits(path, body, contentType, scale, units, region)
	}
	hasViews, err := book.HasAccountingViews(path, body)
	if err != nil {
		return nil, err
	}
	if !hasViews {
		return ValidatePathWithUnits(path, body, contentType, scale, units, region)
	}
	doc, err := booktext.ParseDocument(path, body)
	if err != nil {
		return nil, err
	}
	if path == book.FileBook {
		set, err = doc.BookViews()
		if err != nil {
			return nil, err
		}
	}
	if len(set.Names) == 0 || len(set.Names) > MaxSourceViews || set.Default == "" {
		return nil, fmt.Errorf("view-bearing sources require 1–%d declared Book views", MaxSourceViews)
	}
	if _, err := set.Select(set.Default); err != nil {
		return nil, err
	}
	if strings.HasPrefix(path, book.DirJournals+"/") {
		if _, err := bookedit.JournalWorkflowStatus(doc); err != nil {
			return nil, err
		}
	}
	var selected *ParsedPayload
	var first *book.Config
	var rootConfig book.Config
	if path == book.FileBook {
		raw, err := doc.BaseBytes()
		if err != nil {
			return nil, err
		}
		rootConfig, err = book.ParseConfigBytes(raw)
		if err != nil {
			return nil, err
		}
	}
	journalViews := []JournalViewPayload{}
	assetViews := []book.Asset{}
	resolvedBytes := 0
	for _, name := range set.Names {
		raw, err := doc.Resolve(set, name)
		if err != nil {
			return nil, err
		}
		resolvedBytes += len(raw)
		if resolvedBytes > maxResolvedSourceBytes {
			return nil, fmt.Errorf("resolved view data exceeds 16 MiB")
		}
		parsed, err := ValidatePathWithUnits(path, raw, contentType, scale, units, region)
		if err != nil {
			var failure *Error
			if errors.As(err, &failure) {
				copy := *failure
				copy.Issues = append([]Issue(nil), failure.Issues...)
				for i := range copy.Issues {
					copy.Issues[i].Field = fmt.Sprintf("views[%q].%s", name, copy.Issues[i].Field)
				}
				return nil, &copy
			}
			return nil, fmt.Errorf("view %q: %w", name, err)
		}
		if parsed.Book != nil {
			cfg := *parsed.Book
			seen := map[string]bool{}
			for _, unit := range cfg.Units {
				if seen[unit.Symbol] {
					return nil, fmt.Errorf("duplicate unit declaration %q", unit.Symbol)
				}
				seen[unit.Symbol] = true
			}
			if rootConfig.BookID != "" && cfg.BookID != rootConfig.BookID || rootConfig.FiscalYear != 0 && cfg.FiscalYear != rootConfig.FiscalYear || rootConfig.FiscalStartMonth != 0 && cfg.FiscalStartMonth != rootConfig.FiscalStartMonth || rootConfig.Currency != "" && (cfg.Currency != rootConfig.Currency || cfg.Scale != rootConfig.Scale) {
				return nil, fmt.Errorf("a view cannot change the source Book's identity, fiscal bounds or monetary unit")
			}
			if rootConfig.SchemaVersion != 0 && cfg.SchemaVersion != rootConfig.SchemaVersion || rootConfig.Region != "" && cfg.Region != rootConfig.Region || rootConfig.StrictAccounts != nil && cfg.StrictAccountsEnabled() != rootConfig.StrictAccountsEnabled() || rootConfig.Archive != nil && !reflect.DeepEqual(cfg.Archive, rootConfig.Archive) {
				return nil, fmt.Errorf("views must preserve source host integrity settings")
			}
			if len(rootConfig.Units) > 0 && !reflect.DeepEqual(unitPrecisions(rootConfig.Units), unitPrecisions(cfg.Units)) {
				return nil, fmt.Errorf("views must preserve source unit precision")
			}
			if first == nil {
				first = parsed.Book
			} else if !sameHostConfig(*first, *parsed.Book) {
				return nil, fmt.Errorf("Book views must share identity, fiscal bounds, currency, unit precision and host integrity settings")
			}
		} else if parsed.Journal != nil {
			journalViews = append(journalViews, JournalViewPayload{View: name, Journal: *parsed.Journal})
		} else if parsed.Asset != nil {
			assetViews = append(assetViews, *parsed.Asset)
		}
		if name == set.Default {
			selected = parsed
		}
	}
	if selected == nil {
		return nil, fmt.Errorf("declared default view is unavailable")
	}
	selected.SourceViews, selected.Size, selected.JournalViews = &set, len(body), journalViews
	selected.AssetViews = assetViews
	selected.SourceViewNames, err = doc.ReferencedViews()
	if err != nil {
		return nil, err
	}
	if selected.Book != nil {
		if selected.Book.Extra == nil {
			selected.Book.Extra = map[string]any{}
		}
		selected.Book.Extra["views"] = map[string]any{"names": set.Names, "default": set.Default}
	}
	return selected, nil
}

func sameHostConfig(a, b book.Config) bool {
	return a.SchemaVersion == b.SchemaVersion && a.BookID == b.BookID && a.FiscalYear == b.FiscalYear && a.FiscalStartMonth == b.FiscalStartMonth && a.Region == b.Region && a.Currency == b.Currency && a.Scale == b.Scale && a.StrictAccountsEnabled() == b.StrictAccountsEnabled() && reflect.DeepEqual(a.Archive, b.Archive) && reflect.DeepEqual(unitPrecisions(a.Units), unitPrecisions(b.Units))
}

func unitPrecisions(values []book.UnitDef) map[string]int {
	out := map[string]int{}
	for _, unit := range values {
		out[unit.Symbol] = unit.Scale
	}
	return out
}
