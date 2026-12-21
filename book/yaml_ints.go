package book

import (
	"fmt"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

// yaml.v3 decodes a fractional number into an integer field by cutting off
// the fraction: `useful_life_months: 47.9` reads as 47, `scale: 2.7` as 2,
// without an error. The parsers of the book's files run rejectFractions
// over a document before decoding it, so such a number is refused instead.

var (
	yamlUnmarshaler = reflect.TypeFor[yaml.Unmarshaler]()
	yamlNodeType    = reflect.TypeFor[yaml.Node]()
)

// rejectFractions returns an error naming the first fractional number in n
// that decoding n into a value of type t would put in an integer field. A
// type that decodes itself (yaml.Unmarshaler) is left to its own decoding,
// except t itself, so such a type with whole-number fields calls
// rejectFractions in its UnmarshalYAML (Config, UnitDef).
func rejectFractions(n *yaml.Node, t reflect.Type) error {
	return fractionIn(n, t, "", true)
}

func fractionIn(n *yaml.Node, t reflect.Type, path string, top bool) error {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.DocumentNode {
		for _, c := range n.Content {
			if err := fractionIn(c, t, path, top); err != nil {
				return err
			}
		}
		return nil
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == yamlNodeType || !top && reflect.PointerTo(t).Implements(yamlUnmarshaler) {
		return nil
	}
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if n.Kind == yaml.ScalarNode && n.ShortTag() == "!!float" {
			return fmt.Errorf("line %d: %s: %s is not a whole number", n.Line, path, n.Value)
		}
	case reflect.Struct:
		if n.Kind != yaml.MappingNode {
			return nil
		}
		for i := range t.NumField() {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			name, options, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			if name == "-" {
				continue
			}
			if strings.Contains(","+options+",", ",inline,") {
				// An inline map holds the keys no field names; an inline
				// struct's fields sit in this same mapping.
				if inner := f.Type; inner.Kind() == reflect.Struct || inner.Kind() == reflect.Pointer && inner.Elem().Kind() == reflect.Struct {
					if err := fractionIn(n, inner, path, false); err != nil {
						return err
					}
				}
				continue
			}
			if name == "" {
				name = strings.ToLower(f.Name)
			}
			for j := 0; j+1 < len(n.Content); j += 2 {
				if n.Content[j].Value == name {
					if err := fractionIn(n.Content[j+1], f.Type, joinPath(path, name), false); err != nil {
						return err
					}
				}
			}
		}
	case reflect.Slice, reflect.Array:
		if n.Kind != yaml.SequenceNode {
			return nil
		}
		for i, c := range n.Content {
			if err := fractionIn(c, t.Elem(), fmt.Sprintf("%s[%d]", path, i), false); err != nil {
				return err
			}
		}
	case reflect.Map:
		if n.Kind != yaml.MappingNode {
			return nil
		}
		for j := 0; j+1 < len(n.Content); j += 2 {
			if err := fractionIn(n.Content[j+1], t.Elem(), joinPath(path, n.Content[j].Value), false); err != nil {
				return err
			}
		}
	}
	return nil
}

func joinPath(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// decodeWhole decodes content into out, refusing a fractional number in an
// integer field (rejectFractions).
func decodeWhole(content []byte, out any) error {
	var node yaml.Node
	if err := yaml.Unmarshal(content, &node); err != nil {
		return err
	}
	if node.Kind == 0 {
		return nil
	}
	if err := rejectFractions(&node, reflect.TypeOf(out).Elem()); err != nil {
		return err
	}
	return node.Decode(out)
}
