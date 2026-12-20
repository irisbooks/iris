package mcp

import (
	"context"
	"encoding/json/jsontext"
	"strings"
	"testing"
)

func TestToolCallRejectsDuplicateInputsBeforeMapDecoding(t *testing.T) {
	calls := 0
	reg := map[string]Tool{"record": {InputSchema: map[string]any{"type": "object", "additionalProperties": true}, Handler: func(context.Context, map[string]any) ToolResult { calls++; return ToolResult{Text: "accepted"} }}}
	for _, raw := range []string{
		`{"name":"record","arguments":{"gross_amount":"10001","gross_amount":"7501"}}`,
		`{"name":"record","arguments":{"basis":{"numerator":1,"numerator":2}}}`,
		`{"name":"record","arguments":{"basis":{"numerator":1,"\u006eumerator":2}}}`,
		`{"name":"record","arguments":{"records":[{"amount":1,"amount":2}]}}`,
		`{"name":"record","name":"other","arguments":{}}`,
		`{"name":"record","arguments":{` + `"nested":` + strings.Repeat("[", 65) + "0" + strings.Repeat("]", 65) + "}}",
	} {
		if _, err := callTool(context.Background(), jsontext.Value(raw), reg); err == nil || err.Code != codeInvalidParams {
			t.Fatal("ambiguous input reached the handler", raw, err)
		}
	}
	if calls != 0 {
		t.Fatal("invalid input triggered tool effects", calls)
	}
	// Arrays, case-sensitive data keys and repeated keys in different objects
	// remain valid. Only duplicates in the same object are ambiguous.
	raw := `{"name":"record","arguments":{"records":[{"amount":1},{"amount":2}],"data":{"A":1,"a":2},"empty":null}}`
	if _, err := callTool(context.Background(), jsontext.Value(raw), reg); err != nil || calls != 1 {
		t.Fatal("valid structured data changed behavior", err, calls)
	}
}
