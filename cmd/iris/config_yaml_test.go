package main

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// Test edits of a book.yaml's top-level keys that keep its comments.

func setTopLevelString(raw []byte, key, value string) ([]byte, error) {
	root, doc, err := configMapping(raw)
	if err != nil {
		return nil, err
	}
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			old := root.Content[i+1]
			root.Content[i+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value, HeadComment: old.HeadComment, LineComment: old.LineComment, FootComment: old.FootComment}
			return yaml.Marshal(doc)
		}
	}
	root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})
	return yaml.Marshal(doc)
}

func removeTopLevelKey(raw []byte, key string) ([]byte, error) {
	root, doc, err := configMapping(raw)
	if err != nil {
		return nil, err
	}
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			root.Content = append(root.Content[:i], root.Content[i+2:]...)
			break
		}
	}
	return yaml.Marshal(doc)
}

func configMapping(raw []byte) (*yaml.Node, *yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, nil, err
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, nil, fmt.Errorf("config must be a mapping")
	}
	return doc.Content[0], &doc, nil
}
