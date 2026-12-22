package booktext

import (
	"bytes"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Every file iris writes from a record (journals, assets, book.yaml, filings,
// the prior-year file, opening inventory) writes each string so that it
// reads back as itself, whichever field, key or value iris doesn't name holds
// it.
//
// yaml.v3 writes every string holding a line break as a literal block, and
// some blocks don't survive: a first line that starts with a tab (yaml.v3's
// own reader refuses the file), a tab before a line break (the canonical
// form trims it), leading line breaks (one is lost), a leading space in a
// list (the block doesn't parse at yaml.v3's default indent). Rather than list the
// cases, each string with a line break is tried, and one whose block doesn't
// read back unchanged through the canonical form is written double-quoted,
// where every character is escaped.
//
// A node tree can't be fixed after yaml.v3 builds it: building one writes the
// text and parses it back, and the first case fails that parse. So such a
// string is swapped for a placeholder in a copy of the record, the copy is
// encoded with yaml.v3's own field order, tags and key sorting, and each
// placeholder's node gets its string back, double-quoted.

// textPlaceholder starts every placeholder. It holds a NUL, which a book
// file's text never has; a record holding a string equal to a placeholder
// is refused rather than written wrong.
const textPlaceholder = "\x00iris-text "

var yamlNodePointer = reflect.TypeFor[*yaml.Node]()

// ReadableYAML encodes v as a node tree in which every string reads back as
// itself.
func ReadableYAML(v any) (*yaml.Node, error) {
	s := swapper{swapped: map[string]string{}, seen: map[string]bool{}}
	copied := s.copy(reflect.ValueOf(v))
	for placeholder := range s.swapped {
		if s.seen[placeholder] {
			return nil, fmt.Errorf("a string can't be written: it equals iris's placeholder for another")
		}
	}
	var node yaml.Node
	if err := node.Encode(copied.Interface()); err != nil {
		return nil, err
	}
	if len(s.swapped) > 0 {
		restoreText(&node, s.swapped)
	}
	return &node, nil
}

// EncodeYAML writes v with a two-space indent, every string reading back as
// itself.
func EncodeYAML(buf *bytes.Buffer, v any) error {
	node, err := ReadableYAML(v)
	if err != nil {
		return err
	}
	enc := yaml.NewEncoder(buf)
	enc.SetIndent(2)
	if err := enc.Encode(node); err != nil {
		return err
	}
	return enc.Close()
}

// WriteBody appends a markdown body after the closing frontmatter
// delimiter. One blank line separates the two. A parsed body keeps the blank
// line it came with, so the separator is added only when it is missing:
// otherwise every rewrite would grow the body by a line and show as a change
// in the history.
func WriteBody(buf *bytes.Buffer, body string) {
	if body == "" {
		return
	}
	if !strings.HasPrefix(body, "\n") {
		buf.WriteString("\n")
	}
	buf.WriteString(body)
}

type swapper struct {
	swapped map[string]string // placeholder → the string it stands for
	seen    map[string]bool   // every string in the record
}

func (s *swapper) text(v string) string {
	s.seen[v] = true
	if !strings.Contains(v, "\n") || blockReadsBack(v) {
		return v
	}
	placeholder := textPlaceholder + strconv.Quote(v)
	s.swapped[placeholder] = v
	return placeholder
}

// copy returns v with every string passed through text. Values are copied,
// never changed in place; prebuilt nodes (amounts) and unexported fields are
// kept as they are.
func (s *swapper) copy(v reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.String:
		out := reflect.New(v.Type()).Elem()
		out.SetString(s.text(v.String()))
		return out
	case reflect.Pointer:
		if v.IsNil() || v.Type() == yamlNodePointer {
			return v
		}
		out := reflect.New(v.Type().Elem())
		out.Elem().Set(s.copy(v.Elem()))
		return out
	case reflect.Interface:
		if v.IsNil() {
			return v
		}
		out := reflect.New(v.Type()).Elem()
		out.Set(s.copy(v.Elem()))
		return out
	case reflect.Struct:
		out := reflect.New(v.Type()).Elem()
		out.Set(v)
		for i := range v.NumField() {
			if out.Field(i).CanSet() {
				out.Field(i).Set(s.copy(v.Field(i)))
			}
		}
		return out
	case reflect.Slice:
		if v.IsNil() {
			return v
		}
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := range v.Len() {
			out.Index(i).Set(s.copy(v.Index(i)))
		}
		return out
	case reflect.Array:
		out := reflect.New(v.Type()).Elem()
		for i := range v.Len() {
			out.Index(i).Set(s.copy(v.Index(i)))
		}
		return out
	case reflect.Map:
		if v.IsNil() {
			return v
		}
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		for it := v.MapRange(); it.Next(); {
			out.SetMapIndex(s.copy(it.Key()), s.copy(it.Value()))
		}
		return out
	}
	return v
}

// restoreText gives each placeholder's node its string back, double-quoted.
func restoreText(n *yaml.Node, swapped map[string]string) {
	if n.Kind == yaml.ScalarNode {
		if v, ok := swapped[n.Value]; ok {
			n.Value, n.Tag, n.Style = v, "!!str", yaml.DoubleQuotedStyle
		}
	}
	for _, child := range n.Content {
		restoreText(child, swapped)
	}
}

// quoteUnreadableText double-quotes, in a parsed and edited file, every
// block string that wouldn't read back after the file is written again.
func quoteUnreadableText(n *yaml.Node) {
	if n.Kind == yaml.ScalarNode && n.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) == 0 && strings.Contains(n.Value, "\n") && !blockReadsBack(n.Value) {
		n.Style = yaml.DoubleQuotedStyle
	}
	for _, child := range n.Content {
		quoteUnreadableText(child)
	}
}

// blockReadsBack tries s as a mapping value and as a list item, at
// yaml.v3's default indent, which building a node tree uses. In a list, a
// block that needs an indentation indicator (a leading space, leading line
// breaks) is written so it doesn't parse at that indent.
func blockReadsBack(s string) bool {
	type trial struct {
		Value string   `yaml:"value"`
		List  []string `yaml:"list"`
	}
	b, err := yaml.Marshal(trial{s, []string{s}})
	if err != nil {
		return false
	}
	var back trial
	return yaml.Unmarshal(Canonicalize(b), &back) == nil && back.Value == s && len(back.List) == 1 && back.List[0] == s
}
