package mcp

import (
	"context"
	jsonv2 "encoding/json/v2"
	"strings"
	"testing"

	"github.com/irisbooks/iris/jsonx"
)

// drive runs Serve over a canned set of request lines and returns the
// decoded response objects (one per line the server emitted).
func drive(t *testing.T, tools []Tool, lines ...string) []map[string]any {
	t.Helper()
	in := strings.NewReader(strings.Join(lines, "\n") + "\n")
	var out strings.Builder
	if err := Serve(context.Background(), in, &out, ServerInfo{Name: "iris", Version: "test"}, tools); err != nil {
		t.Fatalf("Serve: %v", err)
	}
	var got []map[string]any
	for _, ln := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if ln == "" {
			continue
		}
		var m map[string]any
		if err := jsonv2.Unmarshal([]byte(ln), &m); err != nil {
			t.Fatalf("decode response %q: %v", ln, err)
		}
		got = append(got, m)
	}
	return got
}

func echoTool() Tool {
	return Tool{
		Name:        "echo",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{"message": map[string]any{"type": "string"}}},
		Description: "echo back its message arg",
		Handler: func(_ context.Context, a map[string]any) ToolResult {
			msg, _ := a["message"].(string)
			return ToolResult{Text: "got:" + msg, IsError: msg == "boom"}
		},
	}
}

func TestServe_InitializeHandshake(t *testing.T) {
	got := drive(t, nil, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	if len(got) != 1 {
		t.Fatalf("want 1 response, got %d", len(got))
	}
	res := got[0]["result"].(map[string]any)
	if res["protocolVersion"] != latestLegacyVersion {
		t.Errorf("protocolVersion = %v", res["protocolVersion"])
	}
	si := res["serverInfo"].(map[string]any)
	if si["name"] != "iris" || si["version"] != "test" {
		t.Errorf("serverInfo = %v", si)
	}
	if _, ok := res["capabilities"].(map[string]any)["tools"]; !ok {
		t.Errorf("missing tools capability: %v", res["capabilities"])
	}
}

func TestServe_NotificationProducesNoResponse(t *testing.T) {
	got := drive(t, nil,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":3}}`,
		`{"jsonrpc":"2.0","id":9,"method":"ping"}`,
	)
	// The notifications yield nothing; only ping responds.
	if len(got) != 1 {
		t.Fatalf("want 1 response (ping only), got %d: %v", len(got), got)
	}
	if got[0]["id"].(float64) != 9 {
		t.Errorf("response id = %v; want 9", got[0]["id"])
	}
}

func TestServe_ToolsList(t *testing.T) {
	got := drive(t, []Tool{echoTool()}, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	tools := got[0]["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("want 1 tool, got %d", len(tools))
	}
	tool := tools[0].(map[string]any)
	if tool["name"] != "echo" {
		t.Errorf("tool name = %v", tool["name"])
	}
	// A tool with no InputSchema gets the empty-object schema.
	schema := tool["inputSchema"].(map[string]any)
	if schema["type"] != "object" {
		t.Errorf("inputSchema = %v; want object", schema)
	}
}

func TestServe_ToolsCallDispatches(t *testing.T) {
	got := drive(t, []Tool{echoTool()},
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo","arguments":{"message":"hi"}}}`)
	res := got[0]["result"].(map[string]any)
	if res["isError"].(bool) {
		t.Errorf("isError should be false")
	}
	content := res["content"].([]any)[0].(map[string]any)
	if content["text"] != "got:hi" {
		t.Errorf("text = %v; want got:hi", content["text"])
	}
}

func TestServe_ToolErrorIsReported(t *testing.T) {
	got := drive(t, []Tool{echoTool()},
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"echo","arguments":{"message":"boom"}}}`)
	if !got[0]["result"].(map[string]any)["isError"].(bool) {
		t.Errorf("isError should be true for boom")
	}
}

func TestServe_UnknownToolIsErrorResult(t *testing.T) {
	got := drive(t, []Tool{echoTool()},
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"nope","arguments":{}}}`)
	res := got[0]["result"].(map[string]any)
	if !res["isError"].(bool) {
		t.Errorf("unknown tool should yield isError result, got %v", res)
	}
	if _, hasErr := got[0]["error"]; hasErr {
		t.Errorf("unknown tool should NOT be a protocol error")
	}
}

func TestServe_UnknownMethodIsProtocolError(t *testing.T) {
	got := drive(t, nil, `{"jsonrpc":"2.0","id":6,"method":"does/not/exist"}`)
	rerr := got[0]["error"].(map[string]any)
	if rerr["code"].(float64) != codeMethodNotFound {
		t.Errorf("code = %v; want %d", rerr["code"], codeMethodNotFound)
	}
}

func TestServe_BlankLinesIgnored(t *testing.T) {
	in := strings.NewReader("\n  \n" + `{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\n\n")
	var out strings.Builder
	if err := Serve(context.Background(), in, &out, ServerInfo{Name: "iris", Version: "t"}, nil); err != nil {
		t.Fatalf("Serve: %v", err)
	}
	if strings.Count(strings.TrimSpace(out.String()), "\n") != 0 {
		t.Errorf("expected exactly one response line, got:\n%s", out.String())
	}
}

func TestServe_InitializeNegotiatesLegacyVersion(t *testing.T) {
	for requested, want := range map[string]string{
		"2024-11-05": "2024-11-05",
		"2025-06-18": "2025-06-18",
		"2025-11-25": "2025-11-25",
		"1999-01-01": latestLegacyVersion, // unknown → our newest
		"2026-07-28": latestLegacyVersion, // modern revisions aren't handshaken
	} {
		got := drive(t, nil, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"`+requested+`"}}`)
		if v := got[0]["result"].(map[string]any)["protocolVersion"]; v != want {
			t.Errorf("initialize %s → %v; want %s", requested, v, want)
		}
	}
}

// modernMsg builds a 2026-07-28 request: no handshake, the version and
// client capabilities ride in params._meta.
func modernMsg(id int, method string, params map[string]any) string {
	return modernMsgAt("2026-07-28", id, method, params)
}

func modernMsgAt(version string, id int, method string, params map[string]any) string {
	if params == nil {
		params = map[string]any{}
	}
	params["_meta"] = map[string]any{
		metaProtocolVersion:    version,
		metaClientCapabilities: map[string]any{},
	}
	b, _ := jsonx.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	return string(b)
}

func rpcErrorCode(t *testing.T, resp map[string]any) float64 {
	t.Helper()
	rerr, ok := resp["error"].(map[string]any)
	if !ok {
		t.Fatalf("want an error response, got %v", resp)
	}
	return rerr["code"].(float64)
}

func TestServe_ModernDiscover(t *testing.T) {
	in := strings.NewReader(modernMsg(1, "server/discover", nil) + "\n")
	var out strings.Builder
	info := ServerInfo{Name: "iris", Version: "test", Instructions: "prefer me"}
	if err := Serve(context.Background(), in, &out, info, nil); err != nil {
		t.Fatalf("Serve: %v", err)
	}
	var resp map[string]any
	if err := jsonv2.Unmarshal([]byte(out.String()), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	res := resp["result"].(map[string]any)
	if res["resultType"] != "complete" {
		t.Errorf("resultType = %v", res["resultType"])
	}
	if v := res["supportedVersions"].([]any); len(v) != 1 || v[0] != "2026-07-28" {
		t.Errorf("supportedVersions = %v; want only the modern revision", v)
	}
	if _, ok := res["capabilities"].(map[string]any)["tools"]; !ok {
		t.Errorf("missing tools capability: %v", res["capabilities"])
	}
	if res["instructions"] != "prefer me" {
		t.Errorf("instructions = %v", res["instructions"])
	}
	if res["ttlMs"].(float64) != float64(listCacheTTL.Milliseconds()) || res["cacheScope"] != "private" {
		t.Errorf("cache hints = %v / %v", res["ttlMs"], res["cacheScope"])
	}
	si := res["_meta"].(map[string]any)[metaServerInfo].(map[string]any)
	if si["name"] != "iris" || si["version"] != "test" {
		t.Errorf("_meta serverInfo = %v", si)
	}
}

func TestServe_ModernToolsListAndCall(t *testing.T) {
	got := drive(t, []Tool{echoTool()},
		modernMsg(1, "tools/list", nil),
		modernMsg(2, "tools/call", map[string]any{"name": "echo", "arguments": map[string]any{"message": "hi"}}),
	)
	list := got[0]["result"].(map[string]any)
	if list["resultType"] != "complete" || list["cacheScope"] != "private" || list["ttlMs"] == nil {
		t.Errorf("tools/list envelope = %v", list)
	}
	if n := len(list["tools"].([]any)); n != 1 {
		t.Errorf("want 1 tool, got %d", n)
	}
	call := got[1]["result"].(map[string]any)
	if call["resultType"] != "complete" {
		t.Errorf("tools/call resultType = %v", call["resultType"])
	}
	if txt := call["content"].([]any)[0].(map[string]any)["text"]; txt != "got:hi" {
		t.Errorf("text = %v", txt)
	}
}

func TestServe_LegacyResultsCarryNoModernFields(t *testing.T) {
	got := drive(t, []Tool{echoTool()}, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	res := got[0]["result"].(map[string]any)
	for _, k := range []string{"resultType", "ttlMs", "cacheScope", "_meta"} {
		if _, ok := res[k]; ok {
			t.Errorf("legacy tools/list carries %q", k)
		}
	}
}

func TestServe_ModernUnsupportedVersion(t *testing.T) {
	// A legacy revision named in _meta is as unsupported as a future one:
	// legacy revisions are negotiated by initialize, never per request.
	for _, v := range []string{"2099-01-01", "2025-11-25"} {
		got := drive(t, nil, modernMsgAt(v, 1, "tools/list", nil))
		if code := rpcErrorCode(t, got[0]); code != codeUnsupportedProtocolVersion {
			t.Errorf("%s: code = %v", v, code)
		}
		data := got[0]["error"].(map[string]any)["data"].(map[string]any)
		if sup := data["supported"].([]any); len(sup) != 1 || sup[0] != "2026-07-28" || data["requested"] != v {
			t.Errorf("%s: data = %v", v, data)
		}
	}
}

func TestServe_ModernRequiresClientCapabilities(t *testing.T) {
	got := drive(t, nil,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":7,"io.modelcontextprotocol/clientCapabilities":{}}}}`,
	)
	for i, resp := range got {
		if code := rpcErrorCode(t, resp); code != codeInvalidParams {
			t.Errorf("request %d: code = %v; want %d", i+1, code, codeInvalidParams)
		}
	}
}

func TestServe_ModernPingIsGone(t *testing.T) {
	got := drive(t, nil, modernMsg(1, "ping", nil))
	if code := rpcErrorCode(t, got[0]); code != codeMethodNotFound {
		t.Errorf("code = %v; want %d", code, codeMethodNotFound)
	}
}

// A tool with an outputSchema advertises it and sends a successful result's
// JSON as structuredContent; a failed result and a schema-less tool send none.
func TestServe_OutputSchemaAndStructuredContent(t *testing.T) {
	schema := map[string]any{"type": "object", "properties": map[string]any{"ok": map[string]any{"type": "boolean"}}, "required": []string{"ok"}}
	typed := Tool{Name: "typed", OutputSchema: schema, Handler: func(_ context.Context, a map[string]any) ToolResult {
		if a["fail"] == true {
			return ToolResult{Text: "failed", IsError: true}
		}
		return ToolResult{Text: `{"ok": true}`}
	}, InputSchema: map[string]any{"type": "object", "properties": map[string]any{"fail": map[string]any{"type": "boolean"}}}}
	given := Tool{Name: "given", OutputSchema: schema, Handler: func(context.Context, map[string]any) ToolResult {
		return ToolResult{Text: "prose", Structured: map[string]any{"ok": false}}
	}}
	got := drive(t, []Tool{typed, given, echoTool()},
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"typed","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"typed","arguments":{"fail":true}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"given","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"echo","arguments":{"message":"{}"}}}`,
	)
	tools := got[0]["result"].(map[string]any)["tools"].([]any)
	if _, ok := tools[0].(map[string]any)["outputSchema"]; !ok {
		t.Fatal("typed tool's outputSchema not advertised")
	}
	if _, ok := tools[2].(map[string]any)["outputSchema"]; ok {
		t.Fatal("a tool without one must not advertise an outputSchema")
	}
	structured := func(i int) any { return got[i]["result"].(map[string]any)["structuredContent"] }
	if s, ok := structured(1).(map[string]any); !ok || s["ok"] != true {
		t.Fatalf("decoded text not sent: %v", got[1])
	}
	if structured(2) != nil {
		t.Fatalf("an error result carries structuredContent: %v", got[2])
	}
	if s, ok := structured(3).(map[string]any); !ok || s["ok"] != false {
		t.Fatalf("Structured not preferred over text: %v", got[3])
	}
	if structured(4) != nil {
		t.Fatalf("a schema-less tool sent structuredContent: %v", got[4])
	}
	for _, v := range []any{map[string]any{"ok": true}} {
		if err := ValidateOutput(schema, v); err != nil {
			t.Fatal(err)
		}
	}
	if ValidateOutput(schema, map[string]any{}) == nil || ValidateOutput(schema, map[string]any{"ok": "yes"}) == nil {
		t.Fatal("ValidateOutput accepted a missing or mistyped field")
	}
	nullable := map[string]any{"type": "object", "properties": map[string]any{"v": map[string]any{"type": []string{"string", "null"}}}}
	if ValidateOutput(nullable, map[string]any{"v": nil}) != nil || ValidateOutput(nullable, map[string]any{"v": 1}) == nil {
		t.Fatal("type lists must accept any listed type and only those")
	}
}
