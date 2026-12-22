package bookedit

import (
	"fmt"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
)

// hasSharedStatus reports whether the journal records one known status for all
// of its views. Completion and preparation accept a posted entry too: posting
// permissions and seals decide whether it may change.
func hasSharedStatus(d *booktext.Document) bool {
	status := booktext.MappingValue(d.Root(), "status")
	return status != nil && status.Tag == "!!str" && slices.Contains(book.ValidStatuses(), book.NormalizeStatus(book.JournalStatus(status.Value)))
}

// recordedLines returns the lines view records: its own when its payload has
// them, the shared ones otherwise. It is nil when there are none.
func recordedLines(d *booktext.Document, view string) (*yaml.Node, error) {
	if view != "" {
		views, err := d.Views()
		if err != nil {
			return nil, err
		}
		for _, v := range views {
			if v.Name == view {
				if lines := booktext.MappingValue(v.Payload, "lines"); lines != nil {
					return lines, nil
				}
			}
		}
	}
	return booktext.MappingValue(d.Root(), "lines"), nil
}

// CompleteJournalLines edits amounts and appends proposed lines while retaining
// source comments, opaque fields, headers and Markdown. It never posts a result.
func CompleteJournalLines(d *booktext.Document, view string, lines []book.JournalLine, scale int, units book.Units, expectedHash string) (*booktext.Document, error) {
	if d.Hash() != expectedHash {
		return nil, fmt.Errorf("%s: source changed", d.Path)
	}
	if !hasSharedStatus(d) {
		return nil, fmt.Errorf("%s: completion requires a shared status", d.Path)
	}
	old, err := recordedLines(d, view)
	if err != nil {
		return nil, err
	}
	if old == nil || old.Kind != yaml.SequenceNode || len(lines) < len(old.Content) {
		return nil, fmt.Errorf("%s: completion must retain the original lines", d.Path)
	}
	generated, err := book.JournalLinesNode(lines, scale, units)
	if err != nil {
		return nil, err
	}
	for i, source := range old.Content {
		line := booktext.CloneNode(source)
		result := generated.Content[i]
		content := []*yaml.Node{}
		for n := 0; n < len(line.Content); n += 2 {
			key, value := line.Content[n], line.Content[n+1]
			if key.Value == "debit" || key.Value == "credit" {
				newValue := booktext.MappingValue(result, key.Value)
				if newValue != nil {
					replacement := booktext.CloneNode(newValue)
					replacement.HeadComment, replacement.LineComment, replacement.FootComment = value.HeadComment, value.LineComment, value.FootComment
					content = append(content, key, replacement)
				}
				continue
			}
			content = append(content, key, value)
		}
		line.Content = content
		for _, key := range []string{"debit", "credit"} {
			if value := booktext.MappingValue(result, key); value != nil && booktext.MappingValue(line, key) == nil {
				line.Content = append(line.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, booktext.CloneNode(value))
			}
		}
		generated.Content[i] = line
	}
	patch := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "lines"}, generated,
	}}
	raw, err := yaml.Marshal(patch)
	if err != nil {
		return nil, err
	}
	return d.Edit(view, raw, expectedHash)
}
