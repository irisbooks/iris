package main

import (
	"encoding"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"io"
	"reflect"
	"strings"
	"unicode"

	"github.com/irisbooks/iris/amountjson"
	"github.com/irisbooks/iris/internal/bykey"
	"github.com/irisbooks/iris/jsonx"
)

// emitJSON writes v to the command's output as indented JSON and returns a process exit
// code (0 on success, 1 on encode failure). It is the shared `--json`
// output path for command results, with one field-naming convention. Text
// rendering stays per-command; storage and network encoding stay separate.
func emitJSON(e *env, v any) int { return emitJSONAt(e, v, nil) }

// emitJSONAt is emitJSON for a result with amounts: scope gives the scales
// its minor-unit fields are written at (amountjson.At(cfg.Scale) for one
// book). A result states amounts as decimal strings or fails to encode.
func emitJSONAt(e *env, v any, scope amountjson.Scope) int {
	if err := writeOutputJSONAt(e.Out, v, scope); err != nil {
		return failed(e, "iris", fmt.Errorf("encode json: %w", err))
	}
	return 0
}

func writeOutputJSON(w io.Writer, v any) error { return writeOutputJSONAt(w, v, nil) }

func writeOutputJSONAt(w io.Writer, v any, scope amountjson.Scope) error {
	raw, err := marshalOutputJSONAt(v, scope)
	if err != nil {
		return err
	}
	_, err = w.Write(append(raw, '\n'))
	return err
}

// Command and local MCP result fields use lowerCamelCase without changing
// shared storage/API types. JSON performs the original encoding first, retaining
// exact integers, omitempty, embedded fields and custom marshalers. Only struct
// field names are adapted; dictionary keys and opaque JSON retain their schema.
// Command-owned map envelopes therefore declare lowerCamelCase keys directly.
//
// Amounts are written the way book files write them (amountjson): fields
// tagged `amount:"…"` become decimal strings before the names are adapted.
func marshalOutputJSON(v any) ([]byte, error) { return marshalOutputJSONAt(v, nil) }

func marshalOutputJSONAt(v any, scope amountjson.Scope) ([]byte, error) {
	raw, err := amountjson.Marshal(v, scope)
	if err != nil {
		return nil, err
	}
	raw, err = outputJSONFields(raw, reflect.ValueOf(v))
	if err != nil {
		return nil, err
	}
	return jsonx.Marshal(jsontext.Value(raw), jsontext.WithIndent("  "))
}

func outputJSONFields(raw jsontext.Value, value reflect.Value) (jsontext.Value, error) {
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return raw, nil
		}
		if value.CanInterface() {
			switch value.Interface().(type) {
			case jsonv2.Marshaler, encoding.TextMarshaler:
				return raw, nil
			}
		}
		value = value.Elem()
	}
	if !value.IsValid() || string(raw) == "null" {
		return raw, nil
	}
	if value.CanInterface() {
		switch value.Interface().(type) {
		case jsonv2.Marshaler, encoding.TextMarshaler:
			return raw, nil
		}
	}
	switch value.Kind() {
	case reflect.Struct, reflect.Map:
		var object map[string]jsontext.Value
		if err := jsonv2.Unmarshal(raw, &object); err != nil {
			return nil, err
		}
		fields := map[string]reflect.Value{}
		if value.Kind() == reflect.Struct {
			fields = outputJSONStructFields(value)
		} else {
			for iter := value.MapRange(); iter.Next(); {
				fields[fmt.Sprint(iter.Key().Interface())] = iter.Value()
			}
		}
		out := make(map[string]jsontext.Value, len(object))
		for name, child := range bykey.All(object) {
			key := name
			if field, ok := fields[name]; ok {
				var err error
				child, err = outputJSONFields(child, field)
				if err != nil {
					return nil, err
				}
				if value.Kind() == reflect.Struct {
					key = outputJSONName(name)
				}
			}
			if _, duplicate := out[key]; duplicate {
				return nil, fmt.Errorf("JSON result fields collide at %q", key)
			}
			out[key] = child
		}
		return jsonx.Marshal(out)
	case reflect.Slice, reflect.Array:
		if len(raw) == 0 || raw[0] != '[' { // e.g. base64-encoded []byte
			return raw, nil
		}
		var items []jsontext.Value
		if err := jsonv2.Unmarshal(raw, &items); err != nil {
			return nil, err
		}
		for i := range items {
			var err error
			items[i], err = outputJSONFields(items[i], value.Index(i))
			if err != nil {
				return nil, err
			}
		}
		return jsonx.Marshal(items)
	}
	return raw, nil
}

// Match JSON's promoted fields by their JSON names, which may differ even
// when an outer Go field shadows an embedded Go field with the same name.
// The original marshal already excluded ambiguous fields. For emitted names,
// the shallowest field wins, with an explicit JSON tag breaking depth ties.
func outputJSONStructFields(value reflect.Value) map[string]reflect.Value {
	fields := map[string]reflect.Value{}
	depths := map[string]int{}
	tagged := map[string]bool{}
	var visit func(reflect.Value, int)
	visit = func(value reflect.Value, depth int) {
		if value.Kind() == reflect.Pointer {
			if value.IsNil() {
				return
			}
			value = value.Elem()
		}
		for i := 0; i < value.NumField(); i++ {
			field, child := value.Type().Field(i), value.Field(i)
			name := strings.Split(field.Tag.Get("json"), ",")[0]
			if name == "-" {
				continue
			}
			if field.Anonymous && name == "" && (child.Kind() == reflect.Struct || child.Kind() == reflect.Pointer && child.Type().Elem().Kind() == reflect.Struct) {
				visit(child, depth+1)
				continue
			}
			if field.PkgPath != "" {
				continue
			}
			explicit := name != ""
			if name == "" {
				name = field.Name
			}
			oldDepth, exists := depths[name]
			if !exists || depth < oldDepth || depth == oldDepth && explicit && !tagged[name] {
				fields[name], depths[name], tagged[name] = child, depth, explicit
			}
		}
	}
	visit(value, 0)
	return fields
}

func outputJSONName(name string) string {
	parts := strings.Split(name, "_")
	for i := 1; i < len(parts); i++ {
		if parts[i] != "" {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	letters := []rune(strings.Join(parts, ""))
	end := 0
	for end < len(letters) && unicode.IsUpper(letters[end]) {
		end++
	}
	if end > 1 && end < len(letters) {
		end--
	}
	for i := 0; i < end; i++ {
		letters[i] = unicode.ToLower(letters[i])
	}
	return string(letters)
}
