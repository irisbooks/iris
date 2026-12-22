package mcp

import (
	"context"
	jsonv2 "encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func httpFixture() http.Handler {
	tools := []Tool{{
		Name:        "echo",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{"message": map[string]any{"type": "string"}}},
		Description: "echo",
		Handler: func(_ context.Context, a map[string]any) ToolResult {
			msg, _ := a["message"].(string)
			return ToolResult{Text: "got:" + msg}
		},
	}}
	return HTTPHandler(context.Background(), ServerInfo{Name: "iris", Version: "t"}, tools, testToken)
}

const testToken = "0123456789abcdef0123456789abcdef" // gitleaks:allow (a counting test fixture)

// post sends one POST carrying the fixture's bearer token; a headers
// entry for Authorization overrides it ("" removes it).
func post(t *testing.T, h http.Handler, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+testToken)
	for k, v := range headers {
		if v == "" {
			req.Header.Del(k)
			continue
		}
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestHTTP_RequestGetsJSONResponse(t *testing.T) {
	rr := post(t, httpFixture(), `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo","arguments":{"message":"hi"}}}`, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("content-type = %q", ct)
	}
	var m map[string]any
	if err := jsonv2.Unmarshal(rr.Body.Bytes(), &m); err != nil {
		t.Fatalf("decode: %v", err)
	}
	txt := m["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"]
	if txt != "got:hi" {
		t.Errorf("text = %v", txt)
	}
}

// TestHTTP_RequestsRunSideBySide: a tool call doesn't wait for another to
// finish. Each call of "meet" returns only once both are running, so a
// handler that served one request at a time would never answer.
func TestHTTP_RequestsRunSideBySide(t *testing.T) {
	var arrived sync.WaitGroup
	arrived.Add(2)
	tools := []Tool{{
		Name:        "meet",
		InputSchema: map[string]any{"type": "object"},
		Handler: func(context.Context, map[string]any) ToolResult {
			arrived.Done()
			arrived.Wait()
			return ToolResult{Text: "met"}
		},
	}}
	h := HTTPHandler(context.Background(), ServerInfo{Name: "iris", Version: "t"}, tools, testToken)
	codes := make(chan int, 2)
	for range 2 {
		go func() {
			codes <- post(t, h, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"meet","arguments":{}}}`, nil).Code
		}()
	}
	for range 2 {
		select {
		case code := <-codes:
			if code != http.StatusOK {
				t.Errorf("status = %d; want 200", code)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the second call waited for the first to finish")
		}
	}
}

func TestHTTP_NotificationReturns202(t *testing.T) {
	rr := post(t, httpFixture(), `{"jsonrpc":"2.0","method":"notifications/initialized"}`, nil)
	if rr.Code != http.StatusAccepted {
		t.Errorf("status = %d; want 202", rr.Code)
	}
	if rr.Body.Len() != 0 {
		t.Errorf("notification should have empty body, got %q", rr.Body.String())
	}
}

func TestHTTP_GetIsMethodNotAllowed(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+testToken)
	rr := httptest.NewRecorder()
	httpFixture().ServeHTTP(rr, req)
	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d; want 405", rr.Code)
	}
}

func TestHTTP_ForbiddenOrigin(t *testing.T) {
	rr := post(t, httpFixture(), `{"jsonrpc":"2.0","id":1,"method":"ping"}`, map[string]string{"Origin": "http://evil.example"})
	if rr.Code != http.StatusForbidden {
		t.Errorf("status = %d; want 403", rr.Code)
	}
}

func TestHTTP_LocalhostOriginAllowed(t *testing.T) {
	rr := post(t, httpFixture(), `{"jsonrpc":"2.0","id":1,"method":"ping"}`, map[string]string{"Origin": "http://localhost:5173"})
	if rr.Code != http.StatusOK {
		t.Errorf("localhost origin should be allowed, got %d", rr.Code)
	}
}

func TestRequireLoopback(t *testing.T) {
	good := []string{"127.0.0.1:8765", "localhost:0", "[::1]:9000"}
	for _, a := range good {
		if err := requireLoopback(a); err != nil {
			t.Errorf("requireLoopback(%q) = %v; want nil", a, err)
		}
	}
	bad := []string{"0.0.0.0:8765", ":8765", "192.168.1.5:80", "example.com:443", "garbage"}
	for _, a := range bad {
		if err := requireLoopback(a); err == nil {
			t.Errorf("requireLoopback(%q) = nil; want error", a)
		}
	}
}

// modernHeaders are the routing headers a 2026-07-28 client mirrors
// from the body.
func modernHeaders(method string) map[string]string {
	return map[string]string{"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": method}
}

func decodeBody(t *testing.T, rr *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := jsonv2.Unmarshal(rr.Body.Bytes(), &m); err != nil {
		t.Fatalf("decode %q: %v", rr.Body.String(), err)
	}
	return m
}

func TestHTTP_ModernRequestWithHeaders(t *testing.T) {
	hdr := modernHeaders("tools/call")
	hdr["Mcp-Name"] = "echo"
	rr := post(t, httpFixture(), modernMsg(1, "tools/call", map[string]any{"name": "echo", "arguments": map[string]any{"message": "hi"}}), hdr)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d; body %s", rr.Code, rr.Body)
	}
	res := decodeBody(t, rr)["result"].(map[string]any)
	if res["resultType"] != "complete" {
		t.Errorf("resultType = %v", res["resultType"])
	}
}

func TestHTTP_ModernHeaderRules(t *testing.T) {
	call := modernMsg(1, "tools/call", map[string]any{"name": "echo", "arguments": map[string]any{}})
	with := func(method string, extra map[string]string) map[string]string {
		h := modernHeaders(method)
		for k, v := range extra {
			if v == "" {
				delete(h, k)
			} else {
				h[k] = v
			}
		}
		return h
	}
	cases := []struct {
		name    string
		body    string
		headers map[string]string
		status  int
		code    float64
	}{
		{"missing Mcp-Method", modernMsg(1, "tools/list", nil), with("tools/list", map[string]string{"Mcp-Method": ""}), 400, codeHeaderMismatch},
		{"Mcp-Method mismatch", modernMsg(1, "tools/list", nil), with("server/discover", nil), 400, codeHeaderMismatch},
		{"missing protocol header", modernMsg(1, "tools/list", nil), with("tools/list", map[string]string{"MCP-Protocol-Version": ""}), 400, codeHeaderMismatch},
		{"protocol header disagrees with _meta", modernMsg(1, "tools/list", nil), with("tools/list", map[string]string{"MCP-Protocol-Version": "2025-06-18"}), 400, codeHeaderMismatch},
		{"tools/call without Mcp-Name", call, with("tools/call", nil), 400, codeHeaderMismatch},
		{"Mcp-Name mismatch", call, with("tools/call", map[string]string{"Mcp-Name": "other"}), 400, codeHeaderMismatch},
		{"malformed base64 Mcp-Name", call, with("tools/call", map[string]string{"Mcp-Name": "=?base64?***?="}), 400, codeHeaderMismatch},
		{"base64 Mcp-Name accepted", call, with("tools/call", map[string]string{"Mcp-Name": "=?base64?ZWNobw==?="}), 200, 0},
		{"unknown method is 404", modernMsg(1, "prompts/list", nil), with("prompts/list", nil), 404, codeMethodNotFound},
		{"unsupported version", modernMsgAt("2099-01-01", 1, "tools/list", nil), map[string]string{"MCP-Protocol-Version": "2099-01-01", "Mcp-Method": "tools/list"}, 400, codeUnsupportedProtocolVersion},
		{"modern header without _meta", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, with("tools/list", nil), 400, codeInvalidParams},
		{"unknown legacy header", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, map[string]string{"MCP-Protocol-Version": "1999-01-01"}, 400, codeUnsupportedProtocolVersion},
	}
	for _, c := range cases {
		rr := post(t, httpFixture(), c.body, c.headers)
		if rr.Code != c.status {
			t.Errorf("%s: status = %d; want %d (body %s)", c.name, rr.Code, c.status, rr.Body)
			continue
		}
		if c.code == 0 {
			continue
		}
		if code := rpcErrorCode(t, decodeBody(t, rr)); code != c.code {
			t.Errorf("%s: code = %v; want %v", c.name, code, c.code)
		}
	}
}

// Member names match exactly, so the header check and the tool call read
// the body the way a standard parser in front of the server does. A
// repeated name is still refused as invalid params, with the request's id.
func TestHTTP_BodyNamesAreExact(t *testing.T) {
	call := modernMsg(1, "tools/call", map[string]any{"name": "echo", "arguments": map[string]any{}})
	smuggled := strings.Replace(call, `"name":"echo"`, `"name":"echo","Name":"other"`, 1)
	if smuggled == call {
		t.Fatal("fixture did not add the case-variant key")
	}
	rr := post(t, httpFixture(), smuggled, map[string]string{"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/call", "Mcp-Name": "echo"})
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "got:") {
		t.Errorf("exact name: status %d body %s", rr.Code, rr.Body)
	}
	rr = post(t, httpFixture(), smuggled, map[string]string{"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/call", "Mcp-Name": "other"})
	if rr.Code != http.StatusBadRequest || rpcErrorCode(t, decodeBody(t, rr)) != codeHeaderMismatch {
		t.Errorf("case-variant name: status %d body %s", rr.Code, rr.Body)
	}
	withMessage := modernMsg(7, "tools/call", map[string]any{"name": "echo", "arguments": map[string]any{"message": "a"}})
	repeated := strings.Replace(withMessage, `"message":"a"`, `"message":"a","message":"b"`, 1)
	rr = post(t, httpFixture(), repeated, map[string]string{"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/call", "Mcp-Name": "echo"})
	if body := decodeBody(t, rr); rr.Code != http.StatusBadRequest || rpcErrorCode(t, body) != codeInvalidParams || body["id"] != float64(7) {
		t.Errorf("repeated argument: status %d body %s", rr.Code, rr.Body)
	}
}

func TestHTTP_LegacyRequestsUnchanged(t *testing.T) {
	// After initialize, a 2025-06-18+ client sends its negotiated version
	// in the header and no _meta: served as before, errors at 200.
	rr := post(t, httpFixture(), `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, map[string]string{"MCP-Protocol-Version": "2025-06-18"})
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d", rr.Code)
	}
	if _, ok := decodeBody(t, rr)["result"].(map[string]any)["resultType"]; ok {
		t.Errorf("legacy result carries resultType")
	}
	rr = post(t, httpFixture(), `{"jsonrpc":"2.0","id":2,"method":"does/not/exist"}`, nil)
	if rr.Code != http.StatusOK || rpcErrorCode(t, decodeBody(t, rr)) != codeMethodNotFound {
		t.Errorf("legacy unknown method: status %d body %s", rr.Code, rr.Body)
	}
}

func TestHTTP_DeleteIsMethodNotAllowed(t *testing.T) {
	req := httptest.NewRequest(http.MethodDelete, "/", nil)
	req.Header.Set("Authorization", "Bearer "+testToken)
	rr := httptest.NewRecorder()
	httpFixture().ServeHTTP(rr, req)
	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d; want 405", rr.Code)
	}
}

func TestHTTP_BearerTokenRequired(t *testing.T) {
	ping := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	for name, auth := range map[string]string{
		"missing":          "",
		"wrong token":      "Bearer " + strings.Repeat("x", len(testToken)),
		"token prefix":     "Bearer " + testToken[:8],
		"wrong scheme":     "Basic " + testToken,
		"scheme only":      "Bearer ",
		"token, no scheme": testToken,
	} {
		rr := post(t, httpFixture(), ping, map[string]string{"Authorization": auth})
		if rr.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d; want 401", name, rr.Code)
		}
		if !strings.HasPrefix(rr.Header().Get("WWW-Authenticate"), "Bearer") {
			t.Errorf("%s: WWW-Authenticate = %q", name, rr.Header().Get("WWW-Authenticate"))
		}
	}
	// The scheme is case-insensitive (RFC 7235); the token is not.
	if rr := post(t, httpFixture(), ping, map[string]string{"Authorization": "bearer " + testToken}); rr.Code != http.StatusOK {
		t.Errorf("lower-case scheme: status = %d; want 200", rr.Code)
	}
	// Unauthenticated GETs learn nothing about the endpoint either.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	httpFixture().ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated GET: status = %d; want 401", rr.Code)
	}
}

func TestHTTP_EmptyTokenAdmitsNobody(t *testing.T) {
	h := HTTPHandler(context.Background(), ServerInfo{Name: "iris", Version: "t"}, nil, "")
	for _, auth := range []string{"", "Bearer ", "Bearer x"} {
		rr := post(t, h, `{"jsonrpc":"2.0","id":1,"method":"ping"}`, map[string]string{"Authorization": auth})
		if rr.Code != http.StatusUnauthorized {
			t.Errorf("auth %q: status = %d; want 401", auth, rr.Code)
		}
	}
	if err := ServeHTTP(context.Background(), "127.0.0.1:0", ServerInfo{}, nil, ""); err == nil {
		t.Error("ServeHTTP with an empty token should refuse to start")
	}
}
