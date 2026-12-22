package book

import (
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book/booktext"
	"github.com/irisbooks/iris/internal/bykey"
	"github.com/irisbooks/iris/jsonx"
)

// ExtraNumber retains a passive number which YAML's int/float64 decoder
// cannot represent. It is numeric JSON and round-trips as a plain YAML scalar;
// it never changes the engine's typed accounting amounts.
type ExtraNumber string

func (n ExtraNumber) MarshalJSON() ([]byte, error) { return jsonx.Marshal(jsonx.Number(n)) }

func (n ExtraNumber) MarshalYAML() (any, error) {
	raw, err := n.MarshalJSON()
	if err != nil {
		return nil, err
	}
	var node yaml.Node
	if err := yaml.Unmarshal(raw, &node); err != nil {
		return nil, err
	}
	return node.Content[0], nil
}

// extraFloat is a float in extension data, written so it reads back as a
// float. yaml.v3 writes a whole float as `1`, which reads back as an int: a
// value would change type, and a map holding both 1 and 1.0 as keys would be
// written with the same key twice and no longer read.
type extraFloat float64

func (f extraFloat) MarshalYAML() (any, error) {
	v := float64(f)
	value := strconv.FormatFloat(v, 'g', -1, 64)
	switch {
	case math.IsInf(v, 1):
		value = ".inf"
	case math.IsInf(v, -1):
		value = "-.inf"
	case math.IsNaN(v):
		value = ".nan"
	case !strings.ContainsAny(value, ".e"):
		value += ".0"
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: value}, nil
}

var extraJSONNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)

// Quote ordinary strings which look like JSON numbers. YAML's resolver treats
// some very wide/exponential numbers as strings and would otherwise emit them
// unquoted, making a later read indistinguishable from a numeric source value.
func extraForYAML(extra map[string]any) (map[string]any, error) {
	nodes := 0
	var copyValue func(any, int) (any, error)
	copyValue = func(value any, depth int) (any, error) {
		nodes++
		if nodes > 4096 || depth > 16 {
			return nil, fmt.Errorf("extension data exceeds 4096 values/16 levels")
		}
		switch v := value.(type) {
		case ExtraNumber:
			return v, nil
		case jsonx.Number:
			return ExtraNumber(v), nil
		case float64:
			return extraFloat(v), nil
		case string:
			if extraJSONNumber.MatchString(v) {
				return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Style: yaml.DoubleQuotedStyle, Value: v}, nil
			}
			return v, nil
		}
		v := reflect.ValueOf(value)
		if !v.IsValid() {
			return nil, nil
		}
		switch v.Kind() {
		case reflect.Map:
			if v.IsNil() {
				return value, nil
			}
			out, other := map[string]any{}, map[any]any{}
			for it := v.MapRange(); it.Next(); {
				item, err := copyValue(it.Value().Interface(), depth+1)
				if err != nil {
					return nil, err
				}
				if v.Type().Key().Kind() == reflect.String {
					out[it.Key().String()] = item
				} else if key, ok := it.Key().Interface().(float64); ok {
					other[extraFloat(key)] = item
				} else {
					other[it.Key().Interface()] = item
				}
			}
			if v.Type().Key().Kind() == reflect.String {
				return out, nil
			}
			return other, nil
		case reflect.Slice, reflect.Array:
			out := make([]any, 0, min(v.Len(), 4096))
			for index := 0; index < v.Len(); index++ {
				item, err := copyValue(v.Index(index).Interface(), depth+1)
				if err != nil {
					return nil, err
				}
				out = append(out, item)
			}
			return out, nil
		}
		return value, nil
	}
	value, err := copyValue(extra, 0)
	if err != nil {
		return nil, err
	}
	return value.(map[string]any), nil
}

func (c Config) MarshalYAML() (any, error) {
	type plain Config
	out := plain(c)
	var err error
	out.Extra, err = extraForYAML(c.Extra)
	return out, err
}

func (j outJournal) MarshalYAML() (any, error) {
	type plain outJournal
	out := plain(j)
	var err error
	out.Extra, err = extraForYAML(j.Extra)
	return out, err
}

func (line outJournalLine) MarshalYAML() (any, error) {
	type plain outJournalLine
	out := plain(line)
	var err error
	out.Extra, err = extraForYAML(line.Extra)
	return out, err
}

func (a outAsset) MarshalYAML() (any, error) {
	type plain outAsset
	out := plain(a)
	var err error
	out.Extra, err = extraForYAML(a.Extra)
	return out, err
}

// maxExtraScanBytes is twice the largest source the parsers accept.
const maxExtraScanBytes = 2 * booktext.MaxJournalBytes

// The ordinary YAML decoder remains authoritative for normal values. Repair
// only numbers outside its exact integer/finite nonzero floating-point range.
// Quoted/explicit string values stay strings. Walk decoded extension keys only.
//
// Aliases are followed so a shared anchor keeps its exact numbers, but every
// scalar inspected is charged by length: work stays bounded by the bytes
// scanned, not by how many times one anchored scalar is referenced.
func preserveExtraNumbers(extra map[string]any, node *yaml.Node) error {
	visited, scanned := 0, 0
	var lookupError error
	var field func(*yaml.Node, string, int) *yaml.Node
	field = func(node *yaml.Node, key string, depth int) *yaml.Node {
		if node == nil {
			return nil
		}
		if depth > 16 {
			lookupError = fmt.Errorf("extension YAML source exceeds 16 alias/merge levels")
			return nil
		}
		if node.Kind == yaml.AliasNode {
			return field(node.Alias, key, depth+1)
		}
		if node.Kind == yaml.SequenceNode { // YAML merge precedence: first wins.
			for _, item := range node.Content {
				if found := field(item, key, depth+1); found != nil {
					return found
				}
			}
			return nil
		}
		if found := booktext.MappingValue(node, key); found != nil {
			return found
		}
		return field(booktext.MappingValue(node, "<<"), key, depth+1)
	}
	var restore func(any, *yaml.Node, int) (any, error)
	restore = func(value any, node *yaml.Node, depth int) (any, error) {
		visited++
		if visited > 4096 || depth > 16 {
			return nil, fmt.Errorf("extension data exceeds 4096 values/16 levels")
		}
		if node == nil {
			return value, nil
		}
		if node.Kind == yaml.AliasNode {
			return restore(value, node.Alias, depth+1)
		}
		switch current := value.(type) {
		case map[string]any:
			for key, child := range bykey.All(current) {
				source := field(node, key, 0)
				if lookupError != nil {
					return nil, lookupError
				}
				restored, err := restore(child, source, depth+1)
				if err != nil {
					return nil, err
				}
				current[key] = restored
			}
		case []any:
			if node.Kind == yaml.SequenceNode && len(current) == len(node.Content) {
				for index, child := range current {
					restored, err := restore(child, node.Content[index], depth+1)
					if err != nil {
						return nil, err
					}
					current[index] = restored
				}
			}
		default:
			text := node.Value
			if scanned += len(text); scanned > maxExtraScanBytes {
				return nil, fmt.Errorf("extension data exceeds %d scanned bytes", maxExtraScanBytes)
			}
			if node.Kind != yaml.ScalarNode || node.Style != 0 || !extraJSONNumber.MatchString(text) {
				return value, nil
			}
			if !strings.ContainsAny(text, ".eE") {
				if _, err := strconv.ParseInt(text, 10, 64); err == nil {
					return value, nil
				}
				if _, err := strconv.ParseUint(text, 10, 64); err != nil {
					return ExtraNumber(text), nil
				}
			} else {
				number, err := strconv.ParseFloat(text, 64)
				mantissa, _, _ := strings.Cut(strings.ToLower(text), "e")
				if err != nil || math.IsInf(number, 0) || number == 0 && strings.ContainsAny(mantissa, "123456789") {
					return ExtraNumber(text), nil
				}
			}
		}
		return value, nil
	}
	_, err := restore(extra, node, 0)
	return err
}
