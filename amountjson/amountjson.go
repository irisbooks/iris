// Package amountjson writes the amounts in a JSON result the way book files
// write them: decimal strings in the book currency ("54.99"), never the
// engine's integer minor units (5499).
//
// Minor units are how the engine computes: exact integer arithmetic at the
// book's scale. An integer on its own is half a value. 5499 is $54.99 only
// with scale 2, and the scale lives elsewhere (book.yaml), so a reader who
// joins the two halves wrongly is off by a factor of 100. An assistant
// summing cents reported $281,488.00 for $2,814.88, after reading help that
// said the amounts were minor units. A result therefore carries the value
// itself, in the notation journal files use, so whatever a reader copies
// out of it can go straight back into a file or a tool argument.
//
// Shared types mark their minor-unit fields with a struct tag:
//
//	Debit int64 `json:"debit" amount:"currency"`
//
// Rewrite turns each tagged number into a decimal string at a scale from
// the scope: "currency" (the book currency's scale), "unit" (a commodity
// unit's scale) or "micro" (always six places, the price encoding; trailing
// zeros are trimmed, so 1234560000 is "1234.56"). A tag may rename the
// field in results with ",as=<name>", e.g. `amount:"currency,as=delta"` on
// a field the web app knows as deltaMinor. `amount:"omit"` leaves a
// field out of results: a minor-unit sibling of a decimal field that the
// web app still reads (actualMinor beside actual). A field tagged
// `amountscale:"<key>"` sets that scale for its object and everything
// inside it; a caller passes the scale for the whole result in the Scope.
//
// The tags change nothing else. The server's HTTP API and `iris view` encode
// the same types as integers for the web app, which formats them itself.
// Recorded hashes are taken over jsonx bytes, never over a rewritten result.
package amountjson

import (
	"encoding"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/bykey"
	"github.com/irisbooks/iris/jsonx"
)

// Scope keys, the values an amount tag takes.
const (
	Currency = "currency"
	Unit     = "unit"
	Micro    = "micro"
	// Omit is not a scale: the field is left out of results.
	Omit = "omit"
)

// MicroScale is the fixed scale of price values (valueMicro).
const MicroScale = 6

// maxScale bounds a scale read from a result.
const maxScale = book.MaxAmountScale

// Scope maps a scale key to its scale. A nil Scope is empty.
type Scope map[string]int

// At is the scope of a result in one book currency.
func At(currencyScale int) Scope { return Scope{Currency: currencyScale} }

// Marshal encodes v with jsonx and rewrites its tagged amounts.
func Marshal(v any, scope Scope) (jsontext.Value, error) {
	raw, err := jsonx.Marshal(v)
	if err != nil {
		return nil, err
	}
	return Rewrite(raw, reflect.ValueOf(v), scope)
}

// Rewrite returns raw, the JSON encoding of value, with every tagged amount
// written as a decimal string. A tagged amount without a scale in scope is
// an error, never an integer passed through: a result either states the
// value or fails.
func Rewrite(raw jsontext.Value, value reflect.Value, scope Scope) (jsontext.Value, error) {
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return raw, nil
		}
		if opaque(value) {
			return raw, nil
		}
		value = value.Elem()
	}
	if !value.IsValid() || string(raw) == "null" || opaque(value) {
		return raw, nil
	}
	switch value.Kind() {
	case reflect.Struct:
		return rewriteStruct(raw, value, scope)
	case reflect.Map:
		if len(raw) == 0 || raw[0] != '{' {
			return raw, nil
		}
		var object map[string]jsontext.Value
		if err := jsonv2.Unmarshal(raw, &object); err != nil {
			return nil, err
		}
		for iter := value.MapRange(); iter.Next(); {
			key := fmt.Sprint(iter.Key().Interface())
			child, ok := object[key]
			if !ok {
				continue
			}
			rewritten, err := Rewrite(child, iter.Value(), scope)
			if err != nil {
				return nil, err
			}
			object[key] = rewritten
		}
		return jsonx.Marshal(object)
	case reflect.Slice, reflect.Array:
		if len(raw) == 0 || raw[0] != '[' { // e.g. base64-encoded []byte
			return raw, nil
		}
		var items []jsontext.Value
		if err := jsonv2.Unmarshal(raw, &items); err != nil {
			return nil, err
		}
		if len(items) != value.Len() {
			return raw, nil
		}
		for i := range items {
			rewritten, err := Rewrite(items[i], value.Index(i), scope)
			if err != nil {
				return nil, err
			}
			items[i] = rewritten
		}
		return jsonx.Marshal(items)
	}
	return raw, nil
}

// A type that marshals itself is opaque: its JSON is not its fields.
func opaque(value reflect.Value) bool {
	if !value.CanInterface() {
		return false
	}
	switch value.Interface().(type) {
	case jsonv2.Marshaler, jsonv2.MarshalerTo, encoding.TextMarshaler:
		return true
	}
	return false
}

type field struct {
	value                 reflect.Value
	amount, rename, scale string
}

func rewriteStruct(raw jsontext.Value, value reflect.Value, scope Scope) (jsontext.Value, error) {
	if len(raw) == 0 || raw[0] != '{' {
		return raw, nil
	}
	var object map[string]jsontext.Value
	if err := jsonv2.Unmarshal(raw, &object); err != nil {
		return nil, err
	}
	fields := structFields(value)

	// Scales this object declares apply to all of it, whatever the order.
	inner, copied := scope, false
	for name, f := range bykey.All(fields) {
		if f.scale == "" {
			continue
		}
		child, ok := object[name]
		if !ok {
			continue
		}
		n, err := strconv.Atoi(string(child))
		if err != nil || n < 0 || n > maxScale {
			return nil, fmt.Errorf("amount scale %q is %s, not an integer from 0 through %d", name, child, maxScale)
		}
		if !copied {
			inner, copied = make(Scope, len(scope)+1), true
			for k, v := range scope {
				inner[k] = v
			}
		}
		inner[f.scale] = n
	}

	out := make(map[string]jsontext.Value, len(object))
	for name, child := range bykey.All(object) {
		key := name
		f, known := fields[name]
		switch {
		case known && f.amount == Omit:
			continue
		case known && f.amount != "" && child.Kind() == 'n':
			// null states no amount, so it needs no scale.
		case known && f.amount != "":
			scale, err := tagScale(f.amount, inner)
			if err != nil {
				return nil, fmt.Errorf("amount field %q: %w", name, err)
			}
			child, err = decimals(child, scale, f.amount == Micro)
			if err != nil {
				return nil, fmt.Errorf("amount field %q: %w", name, err)
			}
			if f.rename != "" {
				key = f.rename
			}
		case known:
			var err error
			child, err = Rewrite(child, f.value, inner)
			if err != nil {
				return nil, err
			}
		}
		if _, duplicate := out[key]; duplicate {
			return nil, fmt.Errorf("JSON result fields collide at %q", key)
		}
		out[key] = child
	}
	return jsonx.Marshal(out)
}

func tagScale(key string, scope Scope) (int, error) {
	if key == Micro {
		return MicroScale, nil
	}
	scale, ok := scope[key]
	if !ok {
		return 0, fmt.Errorf("no %s scale for this result", key)
	}
	return scale, nil
}

// decimals rewrites a number, or every number inside an array or object,
// as a decimal string. null stays null.
func decimals(raw jsontext.Value, scale int, trim bool) (jsontext.Value, error) {
	switch raw.Kind() {
	case 'n':
		return raw, nil
	case '0':
		s, err := Format(string(raw), scale)
		if err != nil {
			return nil, err
		}
		if trim {
			s = TrimZeros(s)
		}
		return jsonx.Marshal(s)
	case '[':
		var items []jsontext.Value
		if err := jsonv2.Unmarshal(raw, &items); err != nil {
			return nil, err
		}
		for i := range items {
			var err error
			if items[i], err = decimals(items[i], scale, trim); err != nil {
				return nil, err
			}
		}
		return jsonx.Marshal(items)
	case '{':
		var object map[string]jsontext.Value
		if err := jsonv2.Unmarshal(raw, &object); err != nil {
			return nil, err
		}
		for k := range bykey.All(object) {
			var err error
			if object[k], err = decimals(object[k], scale, trim); err != nil {
				return nil, err
			}
		}
		return jsonx.Marshal(object)
	}
	return nil, fmt.Errorf("%s is not a minor-unit integer", raw)
}

// Format writes an integer in minor units, given as its decimal digits with
// an optional leading minus, as a decimal at exactly scale places: "5499"
// at 2 is "54.99", "-5" at 2 is "-0.05", "1200" at 0 is "1200". It works on
// the digits, so any size is exact.
func Format(minor string, scale int) (string, error) {
	return book.FormatDecimalDigits(minor, scale)
}

// TrimZeros drops trailing fractional zeros, and the point when nothing
// follows it: "1234.560000" is "1234.56", "5.000000" is "5".
func TrimZeros(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

// structFields maps each JSON member name to its field, as encoding/json
// promotes them: the shallowest field wins, an explicit JSON tag breaking a
// depth tie.
func structFields(value reflect.Value) map[string]field {
	fields := map[string]field{}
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
			sf, child := value.Type().Field(i), value.Field(i)
			name := strings.Split(sf.Tag.Get("json"), ",")[0]
			if name == "-" {
				continue
			}
			if sf.Anonymous && name == "" && (child.Kind() == reflect.Struct || child.Kind() == reflect.Pointer && child.Type().Elem().Kind() == reflect.Struct) {
				visit(child, depth+1)
				continue
			}
			if sf.PkgPath != "" {
				continue
			}
			explicit := name != ""
			if name == "" {
				name = sf.Name
			}
			oldDepth, exists := depths[name]
			if exists && !(depth < oldDepth || depth == oldDepth && explicit && !tagged[name]) {
				continue
			}
			f := field{value: child, scale: sf.Tag.Get("amountscale")}
			if tag := sf.Tag.Get("amount"); tag != "" {
				parts := strings.Split(tag, ",")
				f.amount = parts[0]
				for _, opt := range parts[1:] {
					if rename, ok := strings.CutPrefix(opt, "as="); ok {
						f.rename = rename
					}
				}
			}
			fields[name], depths[name], tagged[name] = f, depth, explicit
		}
	}
	visit(value, 0)
	return fields
}

// Unmarshal decodes a result Rewrite produced back into v, turning each
// tagged decimal string into the minor-unit integer its field holds. It is
// the inverse for readers that compute in minor units: tests and clients.
// A tagged decimal with more places than its scale is an error.
func Unmarshal(data []byte, v any, scope Scope) error {
	t := reflect.TypeOf(v)
	if t == nil || t.Kind() != reflect.Pointer {
		return fmt.Errorf("amountjson: Unmarshal needs a non-nil pointer")
	}
	raw, err := minorUnits(jsontext.Value(data), t.Elem(), scope)
	if err != nil {
		return err
	}
	return jsonv2.Unmarshal(raw, v)
}

func minorUnits(raw jsontext.Value, t reflect.Type, scope Scope) (jsontext.Value, error) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch {
	case raw.Kind() == '{' && t.Kind() == reflect.Struct:
		var object map[string]jsontext.Value
		if err := jsonv2.Unmarshal(raw, &object); err != nil {
			return nil, err
		}
		fields := typeFields(t)
		inner, copied := scope, false
		for name, f := range bykey.All(fields) {
			if f.scale == "" {
				continue
			}
			child, ok := object[name]
			if !ok {
				continue
			}
			n, err := strconv.Atoi(string(child))
			if err != nil || n < 0 || n > maxScale {
				return nil, fmt.Errorf("amount scale %q is %s", name, child)
			}
			if !copied {
				inner, copied = make(Scope, len(scope)+1), true
				for k, v := range scope {
					inner[k] = v
				}
			}
			inner[f.scale] = n
		}
		out := make(map[string]jsontext.Value, len(object))
		for name, child := range bykey.All(object) {
			key := name
			f, known := fields[name]
			if !known {
				// A renamed amount arrives under its result name.
				for orig, candidate := range fields {
					if candidate.rename == name {
						f, known, key = candidate, true, orig
						break
					}
				}
			}
			switch {
			case known && f.amount != "" && f.amount != Omit:
				scale, err := tagScale(f.amount, inner)
				if err != nil {
					return nil, fmt.Errorf("amount field %q: %w", name, err)
				}
				if child, err = integers(child, scale); err != nil {
					return nil, fmt.Errorf("amount field %q: %w", name, err)
				}
			case known:
				var err error
				if child, err = minorUnits(child, f.typ, inner); err != nil {
					return nil, err
				}
			}
			out[key] = child
		}
		return jsonx.Marshal(out)
	case raw.Kind() == '{' && t.Kind() == reflect.Map:
		var object map[string]jsontext.Value
		if err := jsonv2.Unmarshal(raw, &object); err != nil {
			return nil, err
		}
		for k := range bykey.All(object) {
			var err error
			if object[k], err = minorUnits(object[k], t.Elem(), scope); err != nil {
				return nil, err
			}
		}
		return jsonx.Marshal(object)
	case raw.Kind() == '[' && (t.Kind() == reflect.Slice || t.Kind() == reflect.Array):
		var items []jsontext.Value
		if err := jsonv2.Unmarshal(raw, &items); err != nil {
			return nil, err
		}
		for i := range items {
			var err error
			if items[i], err = minorUnits(items[i], t.Elem(), scope); err != nil {
				return nil, err
			}
		}
		return jsonx.Marshal(items)
	}
	return raw, nil
}

// integers turns a decimal string, or every one inside an array or object,
// back into minor-unit integer text.
func integers(raw jsontext.Value, scale int) (jsontext.Value, error) {
	switch raw.Kind() {
	case 'n', '0':
		return raw, nil
	case '"':
		var s string
		if err := jsonv2.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		n, err := parseDecimal(s, scale)
		if err != nil {
			return nil, err
		}
		return jsontext.Value(n), nil
	case '[':
		var items []jsontext.Value
		if err := jsonv2.Unmarshal(raw, &items); err != nil {
			return nil, err
		}
		for i := range items {
			var err error
			if items[i], err = integers(items[i], scale); err != nil {
				return nil, err
			}
		}
		return jsonx.Marshal(items)
	case '{':
		var object map[string]jsontext.Value
		if err := jsonv2.Unmarshal(raw, &object); err != nil {
			return nil, err
		}
		for k := range bykey.All(object) {
			var err error
			if object[k], err = integers(object[k], scale); err != nil {
				return nil, err
			}
		}
		return jsonx.Marshal(object)
	}
	return nil, fmt.Errorf("%s is not a decimal amount", raw)
}

// parseDecimal is the inverse of Format: "54.99" at 2 is "5499". Fewer
// places pad ("12.3" is "1230"); more are an error.
func parseDecimal(s string, scale int) (string, error) {
	neg := strings.HasPrefix(s, "-")
	body := strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(body, ".")
	if whole == "" || strings.Trim(whole, "0123456789") != "" || strings.Trim(frac, "0123456789") != "" || len(frac) > scale {
		return "", fmt.Errorf("%q is not a decimal with at most %d places", s, scale)
	}
	digits := strings.TrimLeft(whole+frac+strings.Repeat("0", scale-len(frac)), "0")
	if digits == "" {
		return "0", nil
	}
	if neg {
		digits = "-" + digits
	}
	return digits, nil
}

type typeField struct {
	typ                   reflect.Type
	amount, rename, scale string
}

// typeFields is structFields over a type, for decoding.
func typeFields(t reflect.Type) map[string]typeField {
	fields := map[string]typeField{}
	depths := map[string]int{}
	tagged := map[string]bool{}
	var visit func(reflect.Type, int)
	visit = func(t reflect.Type, depth int) {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		for i := 0; i < t.NumField(); i++ {
			sf := t.Field(i)
			name := strings.Split(sf.Tag.Get("json"), ",")[0]
			if name == "-" {
				continue
			}
			ft := sf.Type
			if sf.Anonymous && name == "" && (ft.Kind() == reflect.Struct || ft.Kind() == reflect.Pointer && ft.Elem().Kind() == reflect.Struct) {
				visit(ft, depth+1)
				continue
			}
			if sf.PkgPath != "" {
				continue
			}
			explicit := name != ""
			if name == "" {
				name = sf.Name
			}
			oldDepth, exists := depths[name]
			if exists && !(depth < oldDepth || depth == oldDepth && explicit && !tagged[name]) {
				continue
			}
			f := typeField{typ: ft, scale: sf.Tag.Get("amountscale")}
			if tag := sf.Tag.Get("amount"); tag != "" {
				parts := strings.Split(tag, ",")
				f.amount = parts[0]
				for _, opt := range parts[1:] {
					if rename, ok := strings.CutPrefix(opt, "as="); ok {
						f.rename = rename
					}
				}
			}
			fields[name], depths[name], tagged[name] = f, depth, explicit
		}
	}
	visit(t, 0)
	return fields
}
