package mcp

import (
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"testing"
)

func TestToolArgumentsValidatedBeforeHandler(t *testing.T) {
	calls := 0
	schema := map[string]any{"type": "object", "properties": map[string]any{
		"period": map[string]any{"type": "string"}, "dry_run": map[string]any{"type": "boolean"},
	}, "required": []string{"period"}}
	reg := map[string]Tool{"seal": {InputSchema: schema, Handler: func(context.Context, map[string]any) ToolResult {
		calls++
		return ToolResult{Text: "executed"}
	}}}
	for _, raw := range []string{
		`{"period":"2026","preview":true}`, `{"period":"2026","dry_run":"true"}`,
		`{"period":2026}`, `{}`, `{"period":"2026","dry_run":null}`,
	} {
		params := jsontext.Value(`{"name":"seal","arguments":` + raw + `}`)
		result, err := callTool(context.Background(), params, reg)
		if err != nil || result["isError"] != true || calls != 0 {
			t.Fatalf("invalid arguments reached handler: %s: %v %v calls=%d", raw, result, err, calls)
		}
	}
	result, err := callTool(context.Background(), jsontext.Value(`{"name":"seal","arguments":{"period":"2026","dry_run":true}}`), reg)
	if err != nil || result["isError"] != false || calls != 1 {
		t.Fatal(result, err, calls)
	}
}

func TestArgumentsNestedShapesAndConstraints(t *testing.T) {
	schema := map[string]any{"type": "object", "properties": map[string]any{
		"pins": map[string]any{"type": "array", "minItems": 1, "uniqueItems": true, "items": map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"id", "revision"}, "properties": map[string]any{
				"id":       map[string]any{"type": "string", "minLength": 1},
				"revision": map[string]any{"type": "integer", "minimum": 0, "maximum": 10},
			},
		}},
		"params": map[string]any{"type": "object"},
		"view":   map[string]any{"oneOf": []any{map[string]any{"type": "string"}, map[string]any{"type": "array", "items": map[string]any{"type": "string"}}}},
	}}
	for _, raw := range []string{
		`{"pins":[]}`, `{"pins":[{"id":"x"}]}`, `{"pins":[{"id":"x","revision":"1"}]}`,
		`{"pins":[{"id":"x","revision":1.5}]}`, `{"pins":[{"id":"x","revision":11}]}`,
		`{"pins":[{"id":"","revision":1}]}`, `{"pins":[{"id":"x","revision":1,"extra":true}]}`,
		`{"pins":[{"id":"x","revision":1},{"id":"x","revision":1}]}`, `{"view":[false]}`,
	} {
		var args map[string]any
		if err := jsonv2.Unmarshal([]byte(raw), &args); err != nil {
			t.Fatal(err)
		}
		if err := ValidateArguments(schema, args); err == nil {
			t.Fatalf("accepted invalid nested arguments %s", raw)
		}
	}
	if err := ValidateArguments(schema, map[string]any{"pins": []any{map[string]any{"id": "x", "revision": 1}}, "params": map[string]any{"dynamic_recipe_input": true}, "view": []string{"tax"}}); err != nil {
		t.Fatal(err)
	}
}
