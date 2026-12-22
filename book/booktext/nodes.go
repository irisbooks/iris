package booktext

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

func Unwrap(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.DocumentNode {
		if len(n.Content) == 0 {
			return nil
		}
		return n.Content[0]
	}
	return n
}

func checkDocumentNode(n *yaml.Node, depth int, work *int) error {
	(*work)++
	if depth > 64 || *work > 100000 {
		return fmt.Errorf("YAML structure exceeds document limits")
	}
	if n.Kind == yaml.AliasNode {
		return fmt.Errorf("line %d: YAML aliases are unsupported", n.Line)
	}
	if n.Kind == yaml.MappingNode {
		seen := map[string]bool{}
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			if key.Tag != "!!str" || key.Value == "<<" {
				return fmt.Errorf("line %d: mapping keys must be strings; merge keys are unsupported", key.Line)
			}
			if seen[key.Value] {
				return fmt.Errorf("line %d: duplicate key %q", key.Line, key.Value)
			}
			seen[key.Value] = true
		}
	}
	for _, c := range n.Content {
		if err := checkDocumentNode(c, depth+1, work); err != nil {
			return err
		}
	}
	return nil
}

// RejectReferences refuses aliases and merge keys in a parsed source
// before any struct decode. Each yaml.v3 Node.Decode starts with fresh alias
// counters, so an anchored megabyte scalar referenced thousands of times
// would otherwise be re-scanned on every reference.
func RejectReferences(source *yaml.Node) error {
	root := Unwrap(source)
	if root == nil {
		return nil
	}
	work := 0
	return checkDocumentNode(root, 0, &work)
}

// RejectAliases refuses aliases and merge keys anywhere in a journal's
// frontmatter. Each yaml.v3 Node.Decode starts with fresh alias counters and
// the extension-number pass follows every reference, so one anchored
// megabyte scalar referenced thousands of times would be re-scanned on each
// use. Journals are written by people and LLMs; repeating a value is cheap.
func RejectAliases(n *yaml.Node) error {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.AliasNode {
		return fmt.Errorf("line %d: YAML aliases (*name) are not supported; write the value out in full", n.Line)
	}
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if key := n.Content[i]; key.Kind == yaml.ScalarNode && key.Tag == "!!merge" {
				return fmt.Errorf("line %d: YAML merge keys (<<) are not supported; write the keys out in full", key.Line)
			}
		}
	}
	for _, c := range n.Content {
		if err := RejectAliases(c); err != nil {
			return err
		}
	}
	return nil
}

func MappingValue(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

func CloneNode(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	out := *n
	out.Content = make([]*yaml.Node, len(n.Content))
	for i, c := range n.Content {
		out.Content[i] = CloneNode(c)
	}
	return &out
}

func withoutKeys(n *yaml.Node, keys ...string) *yaml.Node {
	copy := *n
	out := &copy
	out.Content = nil
	for i := 0; i < len(n.Content); i += 2 {
		skip := false
		for _, key := range keys {
			if n.Content[i].Value == key {
				skip = true
			}
		}
		if !skip {
			out.Content = append(out.Content, CloneNode(n.Content[i]), CloneNode(n.Content[i+1]))
		}
	}
	return out
}

// WithoutKey returns a copy of a mapping node without key, and the value
// it held (nil when absent).
func WithoutKey(node *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
	if node.Kind != yaml.MappingNode {
		return node, nil
	}
	var value *yaml.Node
	copied := *node
	copied.Content = make([]*yaml.Node, 0, len(node.Content))
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			value = node.Content[i+1]
			continue
		}
		copied.Content = append(copied.Content, node.Content[i], node.Content[i+1])
	}
	return &copied, value
}

func StringNode(s string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
}

func StringListNode(items []string) *yaml.Node {
	list := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, item := range items {
		list.Content = append(list.Content, StringNode(item))
	}
	return list
}
