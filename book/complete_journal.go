package book

import (
	"fmt"
	"slices"

	"gopkg.in/yaml.v3"
)

// hasSharedStatus reports whether the journal records one known status for all
// of its views. Completion and preparation accept a posted entry too: posting
// permissions and seals decide whether it may change.
func (d *Document) hasSharedStatus() bool {
	status := mappingValue(d.root, "status")
	return status != nil && status.Tag == "!!str" && slices.Contains(ValidStatuses(), NormalizeStatus(JournalStatus(status.Value)))
}

// CompleteJournalLines edits amounts and appends proposed lines while retaining
// source comments, opaque fields, headers and Markdown. It never posts a result.
func (d *Document) CompleteJournalLines(view string, lines []JournalLine, scale int, units Units, expectedHash string) (*Document, error) {
	if d.hash != expectedHash {
		return nil, fmt.Errorf("%s: source changed", d.Path)
	}
	if !d.hasSharedStatus() {
		return nil, fmt.Errorf("%s: completion requires a shared status", d.Path)
	}
	base := d.root
	if view != "" {
		entries, err := d.entries()
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.name == view && mappingValue(e.payload, "lines") != nil {
				base = e.payload
			}
		}
	}
	old := mappingValue(base, "lines")
	if old == nil || old.Kind != yaml.SequenceNode || len(lines) < len(old.Content) {
		return nil, fmt.Errorf("%s: completion must retain the original lines", d.Path)
	}
	shadow := journalForWrite(Journal{Lines: lines}, scale, units)
	var generated yaml.Node
	if err := generated.Encode(shadow.Lines); err != nil {
		return nil, err
	}
	for i, source := range old.Content {
		line := cloneNode(source)
		result := generated.Content[i]
		content := []*yaml.Node{}
		for n := 0; n < len(line.Content); n += 2 {
			key, value := line.Content[n], line.Content[n+1]
			if key.Value == "debit" || key.Value == "credit" {
				newValue := mappingValue(result, key.Value)
				if newValue != nil {
					replacement := cloneNode(newValue)
					replacement.HeadComment, replacement.LineComment, replacement.FootComment = value.HeadComment, value.LineComment, value.FootComment
					content = append(content, key, replacement)
				}
				continue
			}
			content = append(content, key, value)
		}
		line.Content = content
		for _, key := range []string{"debit", "credit"} {
			if value := mappingValue(result, key); value != nil && mappingValue(line, key) == nil {
				line.Content = append(line.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, cloneNode(value))
			}
		}
		generated.Content[i] = line
	}
	patch := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "lines"}, &generated,
	}}
	raw, err := yaml.Marshal(patch)
	if err != nil {
		return nil, err
	}
	return d.Edit(view, raw, expectedHash)
}
