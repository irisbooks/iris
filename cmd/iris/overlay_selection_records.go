package main

import (
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
	"gopkg.in/yaml.v3"
)

// Inventory recorded provenance only. In particular, do not replay a recipe,
// resolve prices, infer an accounting view or interpret arbitrary extension data.
func selectionRecordReferences(path string, raw []byte) ([]selectionRecordReference, error) {
	doc, err := book.ParseDocument(path, raw)
	if err != nil {
		return nil, err
	}
	if _, err := doc.ReferencedViews(); err != nil {
		return nil, err
	}
	fm, _, err := book.SplitFrontmatter(book.Canonicalize(raw))
	if err != nil {
		return nil, err
	}
	var root map[string]any
	if err := yaml.Unmarshal(fm, &root); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var out []selectionRecordReference
	add := func(view string, line int, field string, identities ...string) error {
		set := map[string]bool{}
		for _, identity := range identities {
			if identity == "" || len(identity) > 160 {
				return fmt.Errorf("%s: invalid recorded provider at %s", path, field)
			}
			set[identity] = true
		}
		sources := make([]string, 0, len(set))
		for source := range set {
			sources = append(sources, source)
		}
		sort.Strings(sources)
		out = append(out, selectionRecordReference{path, view, field, line, sources})
		if len(out) > 2048 {
			return fmt.Errorf("%s: retained-result inventory exceeds 2,048 references", path)
		}
		return nil
	}
	var prepared func(string, int, string, any, int) error
	prepared = func(view string, line int, field string, value any, depth int) error {
		node, ok := value.(map[string]any)
		if !ok || len(node) == 0 || depth > 16 || len(field) > 512 {
			return fmt.Errorf("%s: invalid preparation provenance at %s", path, field)
		}
		if _, leaf := node["point"]; leaf {
			provider, _ := node["overlay"].(string)
			owner, _ := node["owner_overlay"].(string)
			return add(view, line, field, provider, owner)
		}
		keys := make([]string, 0, len(node))
		for key := range node {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if key == "" || strings.Contains(key, ".") {
				return fmt.Errorf("%s: invalid preparation provenance path", path)
			}
			if err := prepared(view, line, field+"."+key, node[key], depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	visit := func(node map[string]any, view string) error {
		if strings.HasPrefix(path, book.DirAssets+"/") || strings.HasPrefix(path, book.DirFilings+"/") {
			field := "schedule_source"
			if strings.HasPrefix(path, book.DirFilings+"/") {
				field = "source"
			}
			if value, present := node[field]; present {
				source, ok := value.(map[string]any)
				if !ok {
					return fmt.Errorf("%s: invalid %s", path, field)
				}
				identity, _ := source["overlay"].(string)
				if err := add(view, -1, field, identity); err != nil {
					return err
				}
			}
		}
		if strings.HasPrefix(path, book.DirJournals+"/") {
			if value, present := node["lines"]; present {
				lines, ok := value.([]any)
				if !ok || len(lines) > 999 {
					return fmt.Errorf("%s: invalid journal line inventory", path)
				}
				for index, value := range lines {
					line, ok := value.(map[string]any)
					if !ok {
						return fmt.Errorf("%s: invalid journal line %d", path, index)
					}
					if provenance, exists := line[book.PreparationSourceField]; exists {
						if err := prepared(view, index, book.PreparationSourceField, provenance, 0); err != nil {
							return err
						}
					}
				}
			}
		}
		return nil
	}
	if err := visit(root, ""); err != nil {
		return nil, err
	}
	if value, present := root["views"]; present {
		entries, ok := value.([]any)
		if !ok {
			entries = []any{value}
		}
		for _, value := range entries {
			entry, ok := value.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s: invalid source view", path)
			}
			view, _ := entry["view"].(string)
			if err := visit(entry, view); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func (s *overlaySelectionSnapshot) selectionAffectedResults(out *overlaySelectionPreview) error {
	before, after := map[string]bool{}, map[string]bool{}
	for _, pin := range out.Before {
		before[pin] = true
	}
	for _, pin := range out.After {
		after[pin] = true
	}
	if out.LocalEnabledBefore {
		before[out.LocalSource] = true
	}
	if out.LocalEnabledAfter {
		after[out.LocalSourceAfter] = true
	}
	availability := map[string]selectionRecordedSource{}
	verified := map[string]bool{}
	for _, ref := range s.references {
		out.RetainedResults++
		affected := false
		for _, identity := range ref.Sources {
			affected = affected || before[identity] && !after[identity]
		}
		if !affected {
			continue
		}
		item := selectionRetained{Path: ref.Path, View: ref.View, Line: ref.Line, Field: ref.Field, Sources: []selectionRecordedSource{}}
		for _, identity := range ref.Sources {
			state, exists := availability[identity]
			if !exists {
				if len(availability) >= 64 {
					return fmt.Errorf("selection preview exceeds 64 affected recorded provider identities")
				}
				state = s.recordedSelectionSource(identity, out.LocalSource, verified)
				availability[identity] = state
				if state.State == "unavailable" {
					out.Diagnostics = append(out.Diagnostics, selectionDiagnostic{"warning", "selection.recorded-source-unavailable", identity + " or its original parents are unavailable; activation does not repair historical sources"})
				}
			}
			item.Sources = append(item.Sources, state)
		}
		out.AffectedResults = append(out.AffectedResults, item)
	}
	return nil
}

// Inspect exact source bytes and original parents without compiling historical
// expressions. Availability is deliberately separate from trust and replay.
func (s *overlaySelectionSnapshot) recordedSelectionSource(identity, currentLocal string, verified map[string]bool) selectionRecordedSource {
	out := selectionRecordedSource{Identity: identity, State: "unavailable"}
	source := s.source()
	verify := func(pin string) bool {
		if ok, checked := verified[pin]; checked {
			return ok
		}
		_, err := source.Read(pin)
		verified[pin] = err == nil
		return err == nil
	}
	if overlay.ValidPin(identity) {
		if verify(identity) {
			out.State = "retained"
		}
		return out
	}
	sha, local := strings.CutPrefix(identity, "book:")
	if !local || !overlay.ValidStoredSource(identity) {
		return out
	}
	trusted := s.trusted(sha)
	out.Trusted = &trusted
	var layer fs.FS
	retained, err := fs.Sub(s.tree, book.DirOverlayPackages+"/local/"+sha)
	if err == nil {
		actual, _, err := overlay.RetainBookLayer(retained, nil)
		if err == nil && actual == sha {
			layer, out.State = retained, "retained"
		}
	}
	if layer == nil && identity == currentLocal {
		layer, out.State = s.tree, "will-retain"
	}
	if layer == nil {
		return out
	}
	raw, err := fs.ReadFile(layer, book.DirOverlays+"/overlay.yaml")
	var manifest struct {
		Extends yaml.Node `yaml:"extends"`
	}
	if err != nil || yaml.Unmarshal(raw, &manifest) != nil {
		out.State = "unavailable"
		return out
	}
	var pins []string
	if manifest.Extends.Kind == yaml.ScalarNode {
		pins = []string{manifest.Extends.Value}
	} else if manifest.Extends.Decode(&pins) != nil {
		out.State = "unavailable"
		return out
	}
	if len(pins) == 0 || len(pins) > 16 {
		out.State = "unavailable"
		return out
	}
	sort.Strings(pins)
	for _, pin := range pins {
		parent := selectionRecordedSource{Identity: pin, State: "unavailable"}
		if overlay.ValidPin(pin) {
			if verify(pin) {
				parent.State = "retained"
			}
		}
		if parent.State == "unavailable" {
			out.State = "unavailable"
		}
		out.Parents = append(out.Parents, parent)
	}
	return out
}
