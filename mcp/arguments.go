package mcp

import (
	jsonv2 "encoding/json/v2"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"sort"
	"unicode/utf8"

	"github.com/irisbooks/iris/jsonx"
)

// inputSchema closes the tool's argument object by default. Nested objects
// remain open unless their schema closes them (for example recipe params are
// discovered at call time). Return a copy so registration never changes a
// caller's schema or another book's tool definitions.
func inputSchema(raw any) (map[string]any, error) {
	if raw == nil {
		return map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}, nil
	}
	b, err := jsonx.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var schema map[string]any
	if err := jsonv2.Unmarshal(b, &schema); err != nil || schema == nil {
		return nil, fmt.Errorf("tool input schema must be an object")
	}
	if _, set := schema["additionalProperties"]; !set {
		schema["additionalProperties"] = false
	}
	return schema, nil
}

// ValidateArguments enforces the JSON Schema constraints used by IrisBooks
// tools before dispatch. Domain checks (dates, paths, revisions and policy)
// remain in the native operation. Defaults are descriptive, never coerced.
func ValidateArguments(rawSchema any, args map[string]any) error {
	schema, err := inputSchema(rawSchema)
	if err != nil {
		return err
	}
	if args == nil {
		args = map[string]any{}
	}
	// Normalize typed slices and integer values supplied by in-process callers
	// to the same JSON types received over either MCP transport.
	b, err := jsonx.Marshal(args)
	if err != nil {
		return err
	}
	var value any
	if err := jsonv2.Unmarshal(b, &value); err != nil {
		return err
	}
	return validateValue(schema, value, "arguments")
}

// ValidateOutput checks a tool's structuredContent against its outputSchema,
// with the same subset of JSON Schema as arguments. An output schema is never
// closed implicitly. Tests use it to hold every tool to the schema it
// advertises.
func ValidateOutput(rawSchema any, value any) error {
	schema, err := jsonObject(rawSchema)
	if err != nil {
		return fmt.Errorf("output schema: %w", err)
	}
	b, err := jsonx.Marshal(value)
	if err != nil {
		return err
	}
	var normalized any
	if err := jsonv2.Unmarshal(b, &normalized); err != nil {
		return err
	}
	return validateValue(schema, normalized, "result")
}

func validateValue(schema map[string]any, value any, path string) error {
	// A list of types, as in ["string", "null"], accepts a value matching any.
	if types, ok := schema["type"].([]any); ok {
		for _, t := range types {
			alternative := make(map[string]any, len(schema))
			for k, v := range schema {
				alternative[k] = v
			}
			alternative["type"] = t
			if validateValue(alternative, value, path) == nil {
				return nil
			}
		}
		return fmt.Errorf("%s must be one of the types %v", path, types)
	}
	if choices, ok := schema["oneOf"].([]any); ok {
		matches := 0
		for _, choice := range choices {
			if err := validateValue(choice.(map[string]any), value, path); err == nil {
				matches++
			}
		}
		if matches != 1 {
			return fmt.Errorf("%s must match one allowed schema", path)
		}
	}
	if expected, ok := schema["const"]; ok && !reflect.DeepEqual(expected, value) {
		return fmt.Errorf("%s must equal %v", path, expected)
	}
	if choices, ok := schema["enum"].([]any); ok {
		found := false
		for _, choice := range choices {
			found = found || reflect.DeepEqual(choice, value)
		}
		if !found {
			return fmt.Errorf("%s must be one of %v", path, choices)
		}
	}
	typeError := func() error { return fmt.Errorf("%s must be a %s", path, schema["type"]) }
	switch schema["type"] {
	case "object":
		object, ok := value.(map[string]any)
		if !ok {
			return typeError()
		}
		if required, ok := schema["required"].([]any); ok {
			for _, key := range required {
				if _, exists := object[key.(string)]; !exists {
					return fmt.Errorf("%s.%s is required", path, key)
				}
			}
		}
		if err := validateBounds(schema, float64(len(object)), "minProperties", "maxProperties", path); err != nil {
			return err
		}
		props, _ := schema["properties"].(map[string]any)
		keys := make([]string, 0, len(object))
		for key := range object {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			property, known := props[key]
			if !known {
				if schema["additionalProperties"] == false {
					return fmt.Errorf("unknown argument %s.%s", path, key)
				}
				property = schema["additionalProperties"]
			}
			if child, ok := property.(map[string]any); ok {
				if err := validateValue(child, object[key], path+"."+key); err != nil {
					return err
				}
			}
		}
	case "array":
		items, ok := value.([]any)
		if !ok {
			return typeError()
		}
		if err := validateBounds(schema, float64(len(items)), "minItems", "maxItems", path); err != nil {
			return err
		}
		for i, item := range items {
			if child, ok := schema["items"].(map[string]any); ok {
				if err := validateValue(child, item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
			if schema["uniqueItems"] == true {
				for _, earlier := range items[:i] {
					if reflect.DeepEqual(earlier, item) {
						return fmt.Errorf("%s must have unique items", path)
					}
				}
			}
		}
	case "string":
		s, ok := value.(string)
		if !ok {
			return typeError()
		}
		if err := validateBounds(schema, float64(utf8.RuneCountInString(s)), "minLength", "maxLength", path); err != nil {
			return err
		}
		if pattern, ok := schema["pattern"].(string); ok {
			matched, err := regexp.MatchString(pattern, s)
			if err != nil || !matched {
				return fmt.Errorf("%s must match %s", path, pattern)
			}
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return typeError()
		}
	case "null":
		if value != nil {
			return typeError()
		}
	case "integer", "number":
		n, ok := value.(float64)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) || schema["type"] == "integer" && n != math.Trunc(n) {
			return typeError()
		}
		return validateBounds(schema, n, "minimum", "maximum", path)
	}
	return nil
}

func validateBounds(schema map[string]any, n float64, minKey, maxKey, path string) error {
	if min, ok := schema[minKey].(float64); ok && n < min {
		return fmt.Errorf("%s must satisfy %s=%v", path, minKey, min)
	}
	if max, ok := schema[maxKey].(float64); ok && n > max {
		return fmt.Errorf("%s must satisfy %s=%v", path, maxKey, max)
	}
	return nil
}
