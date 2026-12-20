package main

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/irisbooks/iris/amountjson"
)

// Text output. Commands print text by default and the same result as JSON
// with --json. The text is rendered from the very bytes --json prints, so it
// holds the same facts under the same names: scalars as `name: value`, lists
// of records as aligned tables (amounts right-aligned), nested records
// indented. Only the order differs: text follows the result's struct fields
// (a statement reads top to bottom), JSON sorts its keys.

// textOptions adjusts how a result reads as text.
type textOptions struct {
	// order is the Go value whose struct field order the text follows; the
	// emitted value itself when nil. Members it does not declare (metadata a
	// command adds) follow in JSON order.
	order any
	// columns names the cells of a list member spread across a table row,
	// e.g. a trend row's "values" by month. Without a name the list is one
	// cell.
	columns map[string][]string
}

// emitOutput prints v as text, or as JSON when asJSON is set.
func emitOutput(v any, scope amountjson.Scope, asJSON bool, opts textOptions) int {
	if asJSON {
		return emitJSONAt(v, scope)
	}
	raw, err := marshalOutputJSONAt(v, scope)
	if err == nil {
		err = writeTextResult(os.Stdout, raw, v, opts)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "iris: render text: %v\n", err)
		return 1
	}
	return 0
}

// writeTextResult renders raw, the JSON --json prints for v, as text.
func writeTextResult(w io.Writer, raw []byte, v any, opts textOptions) error {
	node, err := parseTextNode(raw)
	if err != nil {
		return err
	}
	order := opts.order
	if order == nil {
		order = v
	}
	orderByStruct(node, reflect.ValueOf(order))
	var out bytes.Buffer
	r := textRenderer{w: &out, columns: opts.columns}
	if node.kind == 'o' {
		r.object(node, 0)
	} else {
		r.value("", node, 0)
	}
	_, err = w.Write(out.Bytes())
	return err
}

// textNode is one JSON value with its object members in a chosen order.
type textNode struct {
	kind  byte // 'o' object, 'a' array, 's' string, 'l' other literal
	keys  []string
	vals  []*textNode
	items []*textNode
	text  string
}

func parseTextNode(raw []byte) (*textNode, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	return readTextNode(dec)
}

func readTextNode(dec *jsontext.Decoder) (*textNode, error) {
	tok, err := dec.ReadToken()
	if err != nil {
		return nil, err
	}
	switch tok.Kind() {
	case '{':
		n := &textNode{kind: 'o'}
		for dec.PeekKind() != '}' {
			name, err := dec.ReadToken()
			if err != nil {
				return nil, err
			}
			key := termSafeLine(name.String()) // the token is void after the next read
			child, err := readTextNode(dec)
			if err != nil {
				return nil, err
			}
			n.keys, n.vals = append(n.keys, key), append(n.vals, child)
		}
		_, err := dec.ReadToken()
		return n, err
	case '[':
		n := &textNode{kind: 'a'}
		for dec.PeekKind() != ']' {
			child, err := readTextNode(dec)
			if err != nil {
				return nil, err
			}
			n.items = append(n.items, child)
		}
		_, err := dec.ReadToken()
		return n, err
	case '"':
		// Every string the text prints passes here, so control characters
		// in book or server data are made inert once, for every command.
		return &textNode{kind: 's', text: termSafe(tok.String())}, nil
	case 'n':
		return &textNode{kind: 'l', text: "-"}, nil
	default:
		return &textNode{kind: 'l', text: tok.String()}, nil
	}
}

// orderByStruct puts each object's members in the declaration order of the
// struct value describes, recursing alongside it. Members the struct does not
// declare keep their place after the declared ones.
func orderByStruct(n *textNode, value reflect.Value) {
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return
		}
		value = value.Elem()
	}
	if !value.IsValid() {
		return
	}
	switch n.kind {
	case 'a':
		if value.Kind() == reflect.Slice || value.Kind() == reflect.Array {
			for i, item := range n.items {
				if i < value.Len() {
					orderByStruct(item, value.Index(i))
				}
			}
		}
	case 'o':
		switch value.Kind() {
		case reflect.Map:
			children := map[string]reflect.Value{}
			for iter := value.MapRange(); iter.Next(); {
				children[fmt.Sprint(iter.Key().Interface())] = iter.Value()
			}
			for i, key := range n.keys {
				if child, ok := children[key]; ok {
					orderByStruct(n.vals[i], child)
				}
			}
		case reflect.Struct:
			names, fields := structOutputOrder(value)
			rank := func(key string) int {
				if i := slices.Index(names, key); i >= 0 {
					return i
				}
				return len(names)
			}
			idx := make([]int, len(n.keys))
			for i := range idx {
				idx[i] = i
			}
			slices.SortStableFunc(idx, func(a, b int) int { return rank(n.keys[a]) - rank(n.keys[b]) })
			keys, vals := make([]string, len(idx)), make([]*textNode, len(idx))
			for to, from := range idx {
				keys[to], vals[to] = n.keys[from], n.vals[from]
				if child, ok := fields[keys[to]]; ok {
					orderByStruct(vals[to], child)
				}
			}
			n.keys, n.vals = keys, vals
		}
	}
}

// structOutputOrder lists value's JSON member names, as --json prints them,
// in declaration order (embedded structs' fields in place), with each one's
// field value.
func structOutputOrder(value reflect.Value) ([]string, map[string]reflect.Value) {
	var names []string
	fields := map[string]reflect.Value{}
	var visit func(reflect.Value)
	visit = func(value reflect.Value) {
		for i := 0; i < value.NumField(); i++ {
			field, child := value.Type().Field(i), value.Field(i)
			name := strings.Split(field.Tag.Get("json"), ",")[0]
			if name == "-" {
				continue
			}
			if field.Anonymous && name == "" {
				for child.Kind() == reflect.Pointer && !child.IsNil() {
					child = child.Elem()
				}
				if child.Kind() == reflect.Struct {
					visit(child)
					continue
				}
			}
			if field.PkgPath != "" {
				continue
			}
			if name == "" {
				name = field.Name
			}
			name = outputJSONName(name)
			if _, seen := fields[name]; !seen {
				names = append(names, name)
				fields[name] = child
			}
		}
	}
	visit(value)
	return names, fields
}

type textRenderer struct {
	w       *bytes.Buffer
	columns map[string][]string
}

func (r *textRenderer) line(indent int, s string) {
	if s != "" {
		r.w.WriteString(strings.Repeat("  ", indent))
		r.w.WriteString(s)
	}
	r.w.WriteByte('\n')
}

func (r *textRenderer) object(n *textNode, indent int) {
	for i, key := range n.keys {
		r.value(key, n.vals[i], indent)
	}
}

// value renders one member: `key: value`, a table, or an indented block.
func (r *textRenderer) value(key string, n *textNode, indent int) {
	label := key + ":"
	switch n.kind {
	case 's', 'l':
		if n.kind == 's' && strings.Contains(n.text, "\n") {
			r.line(indent, label+" |")
			for l := range strings.Lines(strings.TrimRight(n.text, "\n")) {
				r.line(indent+1, strings.TrimRight(l, "\n"))
			}
			return
		}
		r.line(indent, label+" "+scalarText(n))
	case 'o':
		if len(n.keys) == 0 {
			r.line(indent, label+" (none)")
			return
		}
		if r.spreadable(n) {
			r.line(indent, label)
			r.table([]*textNode{n}, indent+1)
			return
		}
		r.line(indent, label)
		r.object(n, indent+1)
	case 'a':
		switch {
		case len(n.items) == 0:
			r.line(indent, label+" (none)")
		case allKind(n.items, 's', 'l'):
			cells := make([]string, len(n.items))
			for i, item := range n.items {
				cells[i] = scalarText(item)
			}
			r.line(indent, label+" "+strings.Join(cells, ", "))
		case allKind(n.items, 'o'):
			r.line(indent, label)
			r.table(n.items, indent+1)
		default:
			r.line(indent, label)
			for _, item := range n.items {
				r.value("-", item, indent+1)
			}
		}
	}
}

// spreadable reports whether an object is one row of figures, such as a
// trend total whose values spread across named month columns.
func (r *textRenderer) spreadable(n *textNode) bool {
	spread := false
	for i, key := range n.keys {
		v := n.vals[i]
		switch {
		case v.kind == 'a' && allKind(v.items, 's', 'l') && len(r.columns[key]) == len(v.items) && len(v.items) > 0:
			spread = true
		case v.kind == 's' || v.kind == 'l':
		default:
			return false
		}
	}
	return spread
}

// table renders records as aligned columns: nested records flatten into
// dotted columns, lists into one cell (or named columns), amounts align right.
func (r *textRenderer) table(rows []*textNode, indent int) {
	var names []string
	cells := make([]map[string]string, len(rows))
	for i, row := range rows {
		cells[i] = map[string]string{}
		r.flatten("", row, cells[i], &names)
	}
	numeric := make([]bool, len(names))
	widths := make([]int, len(names))
	for c, name := range names {
		numeric[c] = true
		seen := false
		widths[c] = displayWidth(name)
		for _, row := range cells {
			cell := row[name]
			widths[c] = max(widths[c], displayWidth(cell))
			if cell == "" || cell == "-" {
				continue
			}
			seen = true
			if !numberText.MatchString(cell) {
				numeric[c] = false
			}
		}
		numeric[c] = numeric[c] && seen
	}
	format := func(values func(string) string) string {
		var b strings.Builder
		for c, name := range names {
			cell := values(name)
			pad := strings.Repeat(" ", widths[c]-displayWidth(cell))
			if c > 0 {
				b.WriteString("  ")
			}
			switch {
			case numeric[c]:
				b.WriteString(pad + cell)
			case c == len(names)-1:
				b.WriteString(cell)
			default:
				b.WriteString(cell + pad)
			}
		}
		return strings.TrimRight(b.String(), " ")
	}
	r.line(indent, format(func(name string) string { return name }))
	for _, row := range cells {
		r.line(indent, format(func(name string) string { return row[name] }))
	}
}

func (r *textRenderer) flatten(prefix string, n *textNode, row map[string]string, names *[]string) {
	set := func(name, value string) {
		if _, ok := row[name]; !ok && !slices.Contains(*names, name) {
			*names = append(*names, name)
		}
		row[name] = value
	}
	for i, key := range n.keys {
		name, v := prefix+key, n.vals[i]
		switch v.kind {
		case 's', 'l':
			set(name, strings.ReplaceAll(v.text, "\n", " ")) // an empty string is a blank cell
		case 'o':
			r.flatten(name+".", v, row, names)
		case 'a':
			if headers := r.columns[key]; allKind(v.items, 's', 'l') && len(headers) == len(v.items) && len(v.items) > 0 {
				for j, item := range v.items {
					set(headers[j], scalarText(item))
				}
				continue
			}
			parts := make([]string, len(v.items))
			for j, item := range v.items {
				parts[j] = inlineText(item)
			}
			set(name, strings.Join(parts, "; "))
		}
	}
}

// inlineText is a value in one table cell: a record's values in order.
func inlineText(n *textNode) string {
	switch n.kind {
	case 'o':
		parts := make([]string, 0, len(n.vals))
		for _, v := range n.vals {
			if t := inlineText(v); t != "" {
				parts = append(parts, t)
			}
		}
		return strings.Join(parts, " ")
	case 'a':
		parts := make([]string, len(n.items))
		for i, item := range n.items {
			parts[i] = inlineText(item)
		}
		return strings.Join(parts, ", ")
	default:
		return strings.ReplaceAll(scalarText(n), "\n", " ")
	}
}

func scalarText(n *textNode) string {
	if n.kind == 's' && n.text == "" {
		return `""`
	}
	return n.text
}

func allKind(items []*textNode, kinds ...byte) bool {
	for _, item := range items {
		if !slices.Contains(kinds, item.kind) {
			return false
		}
	}
	return true
}

// numberText matches an amount or count cell, aligned right in a table.
var numberText = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)

// displayWidth is how many terminal columns s takes: East Asian wide and
// fullwidth characters take two, combining marks none. Ambiguous-width
// characters count as one, the common terminal default.
func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || r == '​':
		case isWide(r):
			w += 2
		default:
			w++
		}
	}
	return w
}

func isWide(r rune) bool {
	switch {
	case r >= 0x1100 && r <= 0x115f, // Hangul Jamo initials
		r >= 0x2e80 && r <= 0x303e, // CJK radicals, punctuation
		r >= 0x3041 && r <= 0x33ff, // kana, CJK symbols
		r >= 0x3400 && r <= 0x4dbf, // CJK extension A
		r >= 0x4e00 && r <= 0x9fff, // CJK unified ideographs
		r >= 0xa000 && r <= 0xa4cf, // Yi
		r >= 0xac00 && r <= 0xd7a3, // Hangul syllables
		r >= 0xf900 && r <= 0xfaff, // CJK compatibility ideographs
		r >= 0xfe30 && r <= 0xfe4f, // CJK compatibility forms
		r >= 0xff00 && r <= 0xff60, // fullwidth forms
		r >= 0xffe0 && r <= 0xffe6,
		r >= 0x1f300 && r <= 0x1faff, // emoji
		r >= 0x20000 && r <= 0x3fffd: // CJK extensions B+
		return true
	}
	return false
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
