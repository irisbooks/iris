package booktext

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// Scalar is one top-level key of a document's YAML to set. Text is the
// value as one line of YAML (QuoteText writes a string as one). A key the
// document lacks goes after the entry of the key named in After, or at the
// end when After is "" or absent too.
type Scalar struct {
	Key, Text, After string
}

// SetScalars sets top-level scalars and, in a YAML file, keeps the rest of
// the text as written: each key's entry, from its key line to the line before
// the next key, becomes one `key: text` line, so comments, key order and
// formatting elsewhere stay. The keys are found in the parsed document, so a
// quoted key, a folded value or a value on the next line is replaced whole.
//
// When that doesn't read back as asked, the document's tree is written out
// instead, which keeps the values and comments but not all of the formatting.
func (d *Document) SetScalars(sets ...Scalar) (*Document, error) {
	want := d.revision()
	if err := setScalarsInTree(want.Root, sets); err != nil {
		return nil, err
	}
	if d.markdown {
		return d.revise(want, d.renderTree)
	}
	return d.revise(want, func(*Revision) ([]byte, error) {
		out := d.text
		var err error
		for _, s := range sets {
			if out, err = setTopLevelLines(out, s); err != nil {
				return nil, err
			}
		}
		return out, nil
	}, d.renderTree)
}

// topLevelMapping parses body as one YAML document whose root is a mapping.
func topLevelMapping(body []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return nil, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("not a mapping of keys to values")
	}
	return doc.Content[0], nil
}

// setTopLevelLines replaces or inserts one key's entry, line by line.
func setTopLevelLines(body []byte, s Scalar) ([]byte, error) {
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
	line := indent + s.Key + ": " + s.Text + "\n"
	var start, end int
	if i := find(s.Key); i >= 0 {
		start, end = entry(i)
		if comment := root.Content[2*i+1].LineComment; comment != "" && !strings.Contains(comment, "\n") {
			line = indent + s.Key + ": " + s.Text + " " + comment + "\n"
		}
	} else if i := find(s.After); s.After != "" && i >= 0 {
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

// setScalarsInTree sets the keys in a parsed mapping.
func setScalarsInTree(root *yaml.Node, sets []Scalar) error {
	root.Style &^= yaml.FlowStyle
	for _, s := range sets {
		value, err := scalarNode(s.Text)
		if err != nil {
			return err
		}
		at, set := len(root.Content), false
		for i := 0; i+1 < len(root.Content); i += 2 {
			switch root.Content[i].Value {
			case s.Key:
				value.LineComment = root.Content[i+1].LineComment
				root.Content[i+1], set = value, true
			case s.After:
				at = i + 2
			}
		}
		if !set {
			key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s.Key}
			root.Content = append(root.Content[:at:at], append([]*yaml.Node{key, value}, root.Content[at:]...)...)
		}
	}
	return nil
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

// QuoteText returns s as a YAML scalar: as it is when it reads back
// as that string (identifier-like ids: UUIDs, "bk_…", "lb_…"), double-quoted
// otherwise. Identifier characters alone aren't enough: `---`, `null` and
// `123` don't read back as text.
func QuoteText(s string) string {
	plain := s != ""
	for _, r := range s {
		if !(r == '-' || r == '_' ||
			(r >= '0' && r <= '9') ||
			(r >= 'a' && r <= 'z') ||
			(r >= 'A' && r <= 'Z')) {
			plain = false
			break
		}
	}
	if plain {
		if back, err := topLevelMapping([]byte("v: " + s)); err == nil && len(back.Content) == 2 && back.Content[1].ShortTag() == "!!str" && back.Content[1].Value == s {
			return s
		}
	}
	b, err := yamlEncodeQuoted(s)
	if err != nil {
		return `""`
	}
	return b
}

// yamlEncodeQuoted wraps s as a YAML double-quoted scalar with backslash
// escapes for control / non-printable characters. Defensive — book ids
// are alphanumeric in practice, but a hand-edited book.yaml could pass
// arbitrary input through.
func yamlEncodeQuoted(s string) (string, error) {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String(), nil
}
