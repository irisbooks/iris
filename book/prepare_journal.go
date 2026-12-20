package book

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// PreparationSourceField contains host-recorded per-field calculation inputs.
const PreparationSourceField = "preparation_source"

type JournalFieldEdit struct {
	Line  int
	Field string
	Value any
}

// PrepareJournalFields adds checked concern fields while retaining source
// facts, comments, unknown data and Markdown. It cannot replace a recorded
// field or target a core/lifecycle field; view edits remain in that view.
func (d *Document) PrepareJournalFields(view string, edits []JournalFieldEdit, expectedHash string) (*Document, error) {
	if d.hash != expectedHash {
		return nil, fmt.Errorf("%s: source changed", d.Path)
	}
	if !d.hasSharedStatus() {
		return nil, fmt.Errorf("%s: preparation requires a shared status", d.Path)
	}
	base := d.root
	if view != "" {
		entries, err := d.entries()
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.name == view && mappingValue(entry.payload, "lines") != nil {
				base = entry.payload
			}
		}
	}
	lines := mappingValue(base, "lines")
	if lines == nil || lines.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("%s: preparation requires recorded lines", d.Path)
	}
	lines = cloneNode(lines)
	for _, edit := range edits {
		parts := strings.Split(edit.Field, ".")
		parentKey := ""
		for _, key := range parts {
			if IsWorkflowField(key, parentKey) {
				return nil, fmt.Errorf("preparation cannot target lifecycle field %s", edit.Field)
			}
			parentKey = key
		}
		if edit.Line < 0 || edit.Line >= len(lines.Content) || edit.Field == "" {
			return nil, fmt.Errorf("invalid preparation line/field")
		}
		if isCoreLineField(parts[0]) {
			return nil, fmt.Errorf("preparation cannot target core/lifecycle field %s", edit.Field)
		}
		parent := lines.Content[edit.Line]
		for _, key := range parts[:len(parts)-1] {
			if key == "" || parent.Kind != yaml.MappingNode {
				return nil, fmt.Errorf("invalid preparation path %s", edit.Field)
			}
			next := mappingValue(parent, key)
			if next == nil {
				next = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
				parent.Content = append(parent.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, next)
			}
			parent = next
		}
		key := parts[len(parts)-1]
		if key == "" || parent.Kind != yaml.MappingNode || mappingValue(parent, key) != nil {
			return nil, fmt.Errorf("preparation refuses to replace recorded field %s", edit.Field)
		}
		var value yaml.Node
		if err := value.Encode(edit.Value); err != nil {
			return nil, err
		}
		parent.Content = append(parent.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &value)
	}
	patch := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!str", Value: "lines"}, lines}}
	raw, err := yaml.Marshal(patch)
	if err != nil {
		return nil, err
	}
	return d.Edit(view, raw, expectedHash)
}
