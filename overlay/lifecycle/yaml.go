package lifecycle

import (
	"fmt"
	"sort"

	"gopkg.in/yaml.v3"
)

// Edits of config/book.yaml that keep its comments and other settings. A
// caller checks that the edited file parses to the config it intended.

// setTopLevelPins sets key to the sorted list pins.
func setTopLevelPins(raw []byte, key string, pins []string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("config must be a mapping")
	}
	pins = append([]string(nil), pins...)
	sort.Strings(pins)
	seq := yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, pin := range pins {
		seq.Content = append(seq.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: pin})
	}
	root := doc.Content[0]
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			seq.HeadComment = root.Content[i+1].HeadComment
			seq.LineComment = root.Content[i+1].LineComment
			seq.FootComment = root.Content[i+1].FootComment
			root.Content[i+1] = &seq
			return yaml.Marshal(&doc)
		}
	}
	root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &seq)
	return yaml.Marshal(&doc)
}

// removeTopLevelKey removes key, if present.
func removeTopLevelKey(raw []byte, key string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("config must be a mapping")
	}
	root := doc.Content[0]
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			root.Content = append(root.Content[:i], root.Content[i+2:]...)
			break
		}
	}
	return yaml.Marshal(&doc)
}

// setTopLevelString sets key to the string value.
func setTopLevelString(raw []byte, key, value string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("config must be a mapping")
	}
	root := doc.Content[0]
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			old := root.Content[i+1]
			root.Content[i+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value, HeadComment: old.HeadComment, LineComment: old.LineComment, FootComment: old.FootComment}
			return yaml.Marshal(&doc)
		}
	}
	root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})
	return yaml.Marshal(&doc)
}
