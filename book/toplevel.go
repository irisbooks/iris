package book

import (
	"bytes"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// topLevelScalar is one top-level key of a YAML mapping to set. text is the
// value as one line of YAML. A key the mapping lacks goes after the entry of
// the key named in after, or at the end when after is "" or absent too.
type topLevelScalar struct {
	key, text, after string
}

// setTopLevelScalars sets top-level scalars of a YAML mapping and keeps the
// rest of the text as written: each key's entry, from its key line to the
// line before the next key, becomes one `key: text` line, so comments, key
// order and formatting elsewhere stay. The keys are found in the parsed
// document, so a quoted key, a folded value or a value on the next line is
// replaced whole.
//
// The result is read back. If a set key doesn't read as its text, or any
// other top-level value reads differently, the document's tree is edited
// and written out instead, which keeps the values and comments but not all
// of the formatting.
func setTopLevelScalars(body []byte, sets ...topLevelScalar) ([]byte, error) {
	if _, err := topLevelMapping(body); err != nil {
		return nil, err
	}
	out := body
	var err error
	for _, s := range sets {
		if out, err = setTopLevelLines(out, s); err != nil {
			break
		}
	}
	if err == nil && setAsAsked(body, out, sets) {
		return out, nil
	}
	out, err = setTopLevelTree(body, sets)
	if err != nil {
		return nil, err
	}
	if !setAsAsked(body, out, sets) {
		return nil, fmt.Errorf("could not set %s in %s", setKeys(sets), FileBook)
	}
	return out, nil
}

// topLevelMapping parses body as one YAML document whose root is a mapping.
func topLevelMapping(body []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return nil, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s is not a mapping of keys to values", FileBook)
	}
	return doc.Content[0], nil
}

// setTopLevelLines replaces or inserts one key's entry, line by line.
func setTopLevelLines(body []byte, s topLevelScalar) ([]byte, error) {
	root, err := topLevelMapping(body)
	if err != nil {
		return nil, err
	}
	if root.Style&yaml.FlowStyle != 0 {
		return nil, fmt.Errorf("a flow mapping has no lines to replace")
	}
	lines := strings.SplitAfter(string(body), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if n := len(lines); n > 0 && !strings.HasSuffix(lines[n-1], "\n") {
		lines[n-1] += "\n"
	}
	indent := strings.Repeat(" ", root.Content[0].Column-1)
	// entry returns the lines of the i-th key's entry: from its key line to
	// the next key's, less the blank lines and comments between entries.
	entry := func(i int) (start, end int) {
		start, end = root.Content[2*i].Line-1, len(lines)
		if 2*i+2 < len(root.Content) {
			end = root.Content[2*i+2].Line - 1
		}
		for end > start+1 && betweenEntries(lines[end-1], len(indent)) {
			end--
		}
		return start, end
	}
	find := func(key string) int {
		for i := 0; 2*i < len(root.Content); i++ {
			if root.Content[2*i].Value == key {
				return i
			}
		}
		return -1
	}
	line := indent + s.key + ": " + s.text + "\n"
	var start, end int
	if i := find(s.key); i >= 0 {
		start, end = entry(i)
		if comment := root.Content[2*i+1].LineComment; comment != "" && !strings.Contains(comment, "\n") {
			line = indent + s.key + ": " + s.text + " " + comment + "\n"
		}
	} else if i := find(s.after); s.after != "" && i >= 0 {
		_, start = entry(i)
		end = start
	} else {
		start, end = len(lines), len(lines)
	}
	out := append(append(append([]string{}, lines[:start]...), line), lines[end:]...)
	return []byte(strings.Join(out, "")), nil
}

// betweenEntries reports whether line is blank or a comment no deeper than
// the top-level keys, which sits between entries rather than in a value.
func betweenEntries(line string, indent int) bool {
	trimmed := strings.TrimLeft(line, " \t")
	return strings.TrimSpace(trimmed) == "" || strings.HasPrefix(trimmed, "#") && len(line)-len(trimmed) <= indent
}

// setTopLevelTree sets the keys in the parsed document and writes it out.
func setTopLevelTree(body []byte, sets []topLevelScalar) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return nil, err
	}
	root := doc.Content[0]
	root.Style &^= yaml.FlowStyle
	for _, s := range sets {
		value, err := scalarNode(s.text)
		if err != nil {
			return nil, err
		}
		at, set := len(root.Content), false
		for i := 0; i+1 < len(root.Content); i += 2 {
			switch root.Content[i].Value {
			case s.key:
				value.LineComment = root.Content[i+1].LineComment
				root.Content[i+1], set = value, true
			case s.after:
				at = i + 2
			}
		}
		if !set {
			key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s.key}
			root.Content = append(root.Content[:at], append([]*yaml.Node{key, value}, root.Content[at:]...)...)
		}
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// scalarNode parses one line of YAML text as a mapping value, where it is
// written: on its own, `---` would start a document.
func scalarNode(text string) (*yaml.Node, error) {
	root, err := topLevelMapping([]byte("v: " + text))
	if err != nil {
		return nil, err
	}
	if len(root.Content) != 2 || root.Content[1].Kind != yaml.ScalarNode {
		return nil, fmt.Errorf("%q is not a scalar", text)
	}
	return root.Content[1], nil
}

// setAsAsked reports whether after holds before's top-level values with
// only the set keys changed: each set key once, reading as its text, and
// every other key once, reading as it did.
func setAsAsked(before, after []byte, sets []topLevelScalar) bool {
	was, err := topLevelMapping(before)
	if err != nil {
		return false
	}
	now, err := topLevelMapping(after)
	if err != nil {
		return false
	}
	want := map[string]*yaml.Node{}
	for i := 0; i+1 < len(was.Content); i += 2 {
		want[was.Content[i].Value] = was.Content[i+1]
	}
	for _, s := range sets {
		value, err := scalarNode(s.text)
		if err != nil {
			return false
		}
		want[s.key] = value
	}
	if len(now.Content) != 2*len(want) {
		return false
	}
	for i := 0; i+1 < len(now.Content); i += 2 {
		value, ok := want[now.Content[i].Value]
		if !ok || !sameValue(value, now.Content[i+1]) {
			return false
		}
		delete(want, now.Content[i].Value)
	}
	return true
}

// sameValue reports whether two nodes read as the same value, whatever their
// style, position and comments.
func sameValue(a, b *yaml.Node) bool {
	if a.Kind != b.Kind || a.ShortTag() != b.ShortTag() || a.Value != b.Value || a.Anchor != b.Anchor || len(a.Content) != len(b.Content) {
		return false
	}
	for i := range a.Content {
		if !sameValue(a.Content[i], b.Content[i]) {
			return false
		}
	}
	return true
}

func setKeys(sets []topLevelScalar) string {
	keys := make([]string, len(sets))
	for i, s := range sets {
		keys[i] = s.key
	}
	return strings.Join(keys, ", ")
}
