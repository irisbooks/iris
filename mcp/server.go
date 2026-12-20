// Package mcp implements a minimal Model Context Protocol server: the
// protocol layer behind `iris mcp serve` (stdio + loopback HTTP on the
// user's machine) and behind the sync server's remote /mcp endpoint
// (Streamable HTTP on Lambda) — one implementation, two deployments, so
// the two servers can't drift on protocol behavior. Exported (not
// internal/) because the backend module imports it.
//
// The server is dual-era. Legacy clients (MCP 2025-11-25 and earlier)
// open with an `initialize` handshake; modern clients (2026-07-28) skip
// it and name their protocol version in every request's `_meta`. The
// server never kept per-connection state — tools only, no sessions, no
// server-initiated messages — so it picks the era per request, and both
// eras share the tool handlers.
//
// The stdio transport is newline-delimited JSON-RPC 2.0 — one JSON
// object per line, UTF-8, no embedded newlines — which is the MCP stdio
// framing (distinct from LSP's Content-Length framing). Requests are
// processed strictly sequentially: a single client drives one explicit
// loop, and sequential processing lets tool handlers safely capture
// os.Stdout. HTTP transports carry one message per POST (HandlePOST)
// and reuse the same dispatch.
//
// This package is deliberately dependency-free (stdlib only) so the
// iris CLI stays lean; it is also transport- and tool-agnostic — the
// caller supplies the tool set, this package speaks the protocol.
package mcp

import (
	"bufio"
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/irisbooks/iris/jsonx"
)

// latestLegacyVersion is what `initialize` answers when the client asks
// for a revision we don't support: the spec says to offer our newest.
const latestLegacyVersion = "2025-11-25"

// legacyVersions are the handshake-era revisions whose semantics our
// feature subset (tools only, no streaming, no sessions) satisfies.
var legacyVersions = map[string]bool{
	"2024-11-05": true,
	"2025-03-26": true,
	"2025-06-18": true,
	"2025-11-25": true,
}

// modernVersions are the revisions a request may name in `_meta`: the
// list server/discover and UnsupportedProtocolVersionError advertise.
// Legacy revisions stay off it — they are negotiated by `initialize`,
// never named per request, so advertising them would invite a client
// to retry with a version this path then refuses.
var modernVersions = []string{"2026-07-28"}

// Per-request metadata keys (2026-07-28).
const (
	metaProtocolVersion    = "io.modelcontextprotocol/protocolVersion"
	metaClientCapabilities = "io.modelcontextprotocol/clientCapabilities"
	metaServerInfo         = "io.modelcontextprotocol/serverInfo"
)

// listCacheTTL is the ttlMs hint on modern tools/list and
// server/discover results. Both change only with the binary (a CLI
// update, a backend deploy), so a few minutes of client caching never
// hides anything that matters.
const listCacheTTL = 5 * time.Minute

// listCacheScope is "private" so clients keep metadata for distinct local
// and cloud connections separate, including single-book and parent modes.
const listCacheScope = "private"

// ServerInfo identifies this server to the client during initialize.
type ServerInfo struct {
	Name    string
	Version string
	// Instructions, when non-empty, is surfaced to the client's model in
	// the initialize and server/discover results — the steering text that
	// tells an LLM which of two IrisBooks servers (local vs remote) to
	// prefer and how to caveat results.
	Instructions string
}

// ToolResult is what a tool handler returns: human/agent-readable text and
// whether the underlying command failed. IsError maps to the MCP
// `isError` flag on the tool result — a failed verb (e.g. validation
// errors) is a normal agent outcome, not a protocol error.
//
// Structured, when set, is the result's JSON value for structuredContent.
// When it is nil, a tool with an OutputSchema has its Text decoded instead.
type ToolResult struct {
	Text       string
	IsError    bool
	Structured any
}

// Tool is one MCP tool: its advertised name + description + JSON-Schema for
// arguments, plus the handler that runs it. InputSchema is advertised and
// enforced before dispatch. Top-level argument objects are closed unless
// explicitly opened; nested objects follow their declared schemas.
//
// OutputSchema, when set, is advertised as outputSchema and describes a
// successful result's structuredContent, which the server then always sends:
// clients validate it and refuse a successful result that lacks it. A result
// with IsError carries no structuredContent. The schema's root is an object.
type Tool struct {
	Name         string
	Description  string
	InputSchema  any
	OutputSchema any
	Handler      func(ctx context.Context, arguments map[string]any) ToolResult
}

// Handler holds the immutable server state shared across every request
// and across all transports (stdio, loopback HTTP, Lambda). dispatch
// turns one decoded request into a response object — the transport owns
// framing.
type Handler struct {
	info  ServerInfo
	tools []Tool
	reg   map[string]Tool
}

// NewHandler builds a Handler over a fixed tool set.
func NewHandler(info ServerInfo, tools []Tool) *Handler {
	tools = append([]Tool(nil), tools...)
	reg := make(map[string]Tool, len(tools))
	for i, t := range tools {
		if schema, err := inputSchema(t.InputSchema); err == nil {
			t.InputSchema = schema
			tools[i] = t
		}
		if t.OutputSchema != nil {
			if schema, err := jsonObject(t.OutputSchema); err == nil {
				t.OutputSchema = schema
				tools[i] = t
			}
		}
		reg[t.Name] = t
	}
	return &Handler{info: info, tools: tools, reg: reg}
}

// Serve runs the stdio JSON-RPC loop against r/w until r reaches EOF (the
// client closed the pipe) or a write fails. It returns nil on clean EOF.
//
// w is bound once here, so tool handlers may freely swap the process's
// os.Stdout to capture verb output without disturbing response framing —
// responses still go to the original writer.
func Serve(ctx context.Context, r io.Reader, w io.Writer, info ServerInfo, tools []Tool) error {
	h := NewHandler(info, tools)
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadBytes('\n')
		if len(trimSpace(line)) > 0 {
			if rep := h.dispatch(ctx, line, nil); rep.respond {
				// Write appends '\n' — exactly the stdio framing.
				if werr := jsonx.Write(w, rep.resp); werr != nil {
					return werr
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

// reply is one dispatched message's outcome. status is the HTTP status
// the Streamable HTTP binding gives it; stdio ignores it.
type reply struct {
	resp    rpcResponse
	respond bool // false for notifications, which get no response
	status  int
}

func resultReply(id jsontext.Value, result any) reply {
	return reply{resp: rpcResponse{JSONRPC: "2.0", ID: id, Result: result}, respond: true, status: http.StatusOK}
}

func errorReply(id jsontext.Value, status int, rerr *rpcError) reply {
	return reply{resp: rpcResponse{JSONRPC: "2.0", ID: id, Error: rerr}, respond: true, status: status}
}

// dispatch decodes one JSON-RPC message and routes it by era. hdr holds
// the Streamable HTTP request headers; it is nil on stdio, which has no
// header layer. It never panics on malformed input — an unparseable
// message yields a parse error with a null id.
func (h *Handler) dispatch(ctx context.Context, msg []byte, hdr http.Header) reply {
	var req rpcRequest
	if err := jsonv2.Unmarshal(msg, &req, clientJSON); err != nil {
		return errorReply(nil, http.StatusBadRequest, &rpcError{Code: codeParseError, Message: "parse error"})
	}
	if len(req.ID) == 0 {
		// Notifications get no response in either era: initialized,
		// cancelled (requests run to completion one at a time, so there
		// is nothing to cancel), or anything unknown.
		return reply{respond: false, status: http.StatusAccepted}
	}
	if req.Method == "initialize" {
		return h.legacy(ctx, req)
	}

	meta := decodeMeta(req.Params)
	if meta.declared {
		if meta.version == "" {
			return errorReply(req.ID, http.StatusBadRequest, invalidMeta(metaProtocolVersion+" must be a non-empty string"))
		}
		if !isModern(meta.version) {
			return unsupportedVersion(req.ID, meta.version)
		}
		return h.modern(ctx, req, meta, hdr)
	}
	if v := hdr.Get(headerProtocolVersion); v != "" {
		switch {
		case isModern(v):
			return h.modern(ctx, req, meta, hdr) // refuses the missing _meta
		case !legacyVersions[v]:
			return unsupportedVersion(req.ID, v)
		}
	}
	// No version named (a pre-2025-06-18 client, which the spec lets us
	// treat as 2025-03-26), or a legacy header following initialize.
	return h.legacy(ctx, req)
}

// legacy serves a handshake-era request. Its errors keep HTTP 200, as
// they always have here; only the modern binding assigns them statuses.
func (h *Handler) legacy(ctx context.Context, req rpcRequest) reply {
	switch req.Method {
	case "initialize":
		return resultReply(req.ID, initializeResult(h.info, req.Params))
	case "ping":
		return resultReply(req.ID, map[string]any{})
	case "tools/list":
		return resultReply(req.ID, toolsListResult(h.tools))
	case "tools/call":
		res, rerr := callTool(ctx, req.Params, h.reg)
		if rerr != nil {
			return errorReply(req.ID, http.StatusOK, rerr)
		}
		return resultReply(req.ID, res)
	}
	return errorReply(req.ID, http.StatusOK, &rpcError{Code: codeMethodNotFound, Message: "method not found: " + req.Method})
}

// modern serves a 2026-07-28 request. Every result carries resultType
// and our serverInfo; errors carry the status the HTTP binding assigns
// (400, or 404 for an unknown method). ping is gone in this revision.
func (h *Handler) modern(ctx context.Context, req rpcRequest, meta requestMeta, hdr http.Header) reply {
	if meta.version == "" {
		return errorReply(req.ID, http.StatusBadRequest, invalidMeta("missing "+metaProtocolVersion))
	}
	if !meta.capabilities {
		return errorReply(req.ID, http.StatusBadRequest, invalidMeta("missing "+metaClientCapabilities))
	}
	if hdr != nil {
		if msg := checkHeaders(hdr, req, meta.version); msg != "" {
			return errorReply(req.ID, http.StatusBadRequest, &rpcError{Code: codeHeaderMismatch, Message: msg})
		}
	}

	var res map[string]any
	switch req.Method {
	case "server/discover":
		res = withCacheHints(discoverResult(h.info))
	case "tools/list":
		res = withCacheHints(toolsListResult(h.tools))
	case "tools/call":
		var rerr *rpcError
		if res, rerr = callTool(ctx, req.Params, h.reg); rerr != nil {
			return errorReply(req.ID, http.StatusBadRequest, rerr)
		}
	default:
		return errorReply(req.ID, http.StatusNotFound, &rpcError{Code: codeMethodNotFound, Message: "method not found: " + req.Method})
	}
	res["resultType"] = "complete"
	res["_meta"] = map[string]any{metaServerInfo: serverInfo(h.info)}
	return resultReply(req.ID, res)
}

// requestMeta is what a request's `_meta` declares about its era.
type requestMeta struct {
	declared     bool   // _meta names a protocol version at all
	version      string // that version; "" when absent or not a string
	capabilities bool   // _meta carries a client-capabilities object
}

func decodeMeta(params jsontext.Value) requestMeta {
	var p struct {
		Meta map[string]jsontext.Value `json:"_meta"`
	}
	if len(params) == 0 || jsonv2.Unmarshal(params, &p, clientJSON) != nil {
		return requestMeta{}
	}
	var m requestMeta
	if raw, ok := p.Meta[metaProtocolVersion]; ok {
		m.declared = true
		_ = jsonv2.Unmarshal(raw, &m.version)
	}
	var caps map[string]jsontext.Value
	if raw, ok := p.Meta[metaClientCapabilities]; ok && jsonv2.Unmarshal(raw, &caps) == nil && caps != nil {
		m.capabilities = true
	}
	return m
}

func isModern(version string) bool {
	for _, v := range modernVersions {
		if v == version {
			return true
		}
	}
	return false
}

func invalidMeta(msg string) *rpcError {
	return &rpcError{Code: codeInvalidParams, Message: "invalid _meta: " + msg}
}

func unsupportedVersion(id jsontext.Value, requested string) reply {
	return errorReply(id, http.StatusBadRequest, &rpcError{
		Code:    codeUnsupportedProtocolVersion,
		Message: "Unsupported protocol version",
		Data:    map[string]any{"supported": modernVersions, "requested": requested},
	})
}

// rpcRequest is an incoming JSON-RPC message. A message with no `id` member
// is a notification and gets no response (ID stays nil; "id":null decodes
// to the 4-byte RawMessage `null`, which we still answer).
type rpcRequest struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      jsontext.Value `json:"id,omitempty"`
	Method  string         `json:"method"`
	Params  jsontext.Value `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      jsontext.Value `json:"id,omitempty"`
	Result  any            `json:"result,omitempty"`
	Error   *rpcError      `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// JSON-RPC standard error codes, plus the MCP-reserved ones (-32020…).
const (
	codeParseError                 = -32700
	codeInvalidReq                 = -32600
	codeMethodNotFound             = -32601
	codeInvalidParams              = -32602
	codeHeaderMismatch             = -32020
	codeUnsupportedProtocolVersion = -32022
)

func initializeResult(info ServerInfo, params jsontext.Value) map[string]any {
	// Version negotiation: echo the client's requested revision when we
	// support its semantics; otherwise answer with our newest.
	version := latestLegacyVersion
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if len(params) > 0 && jsonv2.Unmarshal(params, &p, clientJSON) == nil && legacyVersions[p.ProtocolVersion] {
		version = p.ProtocolVersion
	}
	out := map[string]any{
		"protocolVersion": version,
		"capabilities":    serverCapabilities(),
		"serverInfo":      serverInfo(info),
	}
	if info.Instructions != "" {
		out["instructions"] = info.Instructions
	}
	return out
}

func discoverResult(info ServerInfo) map[string]any {
	out := map[string]any{
		"supportedVersions": modernVersions,
		"capabilities":      serverCapabilities(),
	}
	if info.Instructions != "" {
		out["instructions"] = info.Instructions
	}
	return out
}

func serverCapabilities() map[string]any {
	return map[string]any{"tools": map[string]any{"listChanged": false}}
}

func serverInfo(info ServerInfo) map[string]any {
	return map[string]any{"name": info.Name, "version": info.Version}
}

func withCacheHints(res map[string]any) map[string]any {
	res["ttlMs"] = listCacheTTL.Milliseconds()
	res["cacheScope"] = listCacheScope
	return res
}

type toolDef struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	InputSchema  any    `json:"inputSchema"`
	OutputSchema any    `json:"outputSchema,omitempty"`
}

func toolsListResult(tools []Tool) map[string]any {
	defs := make([]toolDef, 0, len(tools))
	for _, t := range tools {
		schema := t.InputSchema
		if schema == nil {
			schema = emptyObjectSchema()
		}
		defs = append(defs, toolDef{Name: t.Name, Description: t.Description, InputSchema: schema, OutputSchema: t.OutputSchema})
	}
	return map[string]any{"tools": defs}
}

// emptyObjectSchema is the JSON Schema for a tool that takes no arguments.
func emptyObjectSchema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{}}
}

type toolCallParams struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

// callTool dispatches a tools/call. An unknown tool name is reported as a
// tool result with isError=true (agent-recoverable) rather than a protocol
// error, so the client can surface it inline and retry with a valid name.
func callTool(ctx context.Context, params jsontext.Value, reg map[string]Tool) (map[string]any, *rpcError) {
	if err := rejectDuplicateJSONKeys(params); err != nil {
		return nil, &rpcError{Code: codeInvalidParams, Message: "invalid tools/call params: " + err.Error()}
	}
	var p toolCallParams
	if err := jsonv2.Unmarshal(params, &p, clientJSON); err != nil {
		return nil, &rpcError{Code: codeInvalidParams, Message: "invalid tools/call params: " + err.Error()}
	}
	tool, ok := reg[p.Name]
	if !ok {
		return textResult(fmt.Sprintf("unknown tool %q", p.Name), true), nil
	}
	if p.Arguments == nil {
		p.Arguments = map[string]any{}
	}
	if err := ValidateArguments(tool.InputSchema, p.Arguments); err != nil {
		return textResult(err.Error(), true), nil
	}
	out := tool.Handler(ctx, p.Arguments)
	res := textResult(out.Text, out.IsError)
	if tool.OutputSchema != nil && !out.IsError {
		if structured, ok := StructuredValue(out); ok {
			res["structuredContent"] = structured
		}
	}
	return res, nil
}

// StructuredValue is the JSON object a result carries as structuredContent:
// Structured when set, else Text decoded as one JSON object. ok is false when
// neither is an object.
func StructuredValue(out ToolResult) (map[string]any, bool) {
	if out.Structured != nil {
		object, err := jsonObject(out.Structured)
		return object, err == nil
	}
	var object map[string]any
	if err := jsonv2.Unmarshal([]byte(out.Text), &object); err != nil || object == nil {
		return nil, false
	}
	return object, true
}

// jsonObject round-trips v through JSON, so a caller's value is copied and
// typed as a client receives it, and refuses anything but an object.
func jsonObject(v any) (map[string]any, error) {
	b, err := jsonx.Marshal(v)
	if err != nil {
		return nil, err
	}
	var object map[string]any
	if err := jsonv2.Unmarshal(b, &object); err != nil || object == nil {
		return nil, fmt.Errorf("not a JSON object")
	}
	return object, nil
}

// textResult builds the MCP tool-result envelope with a single text block.
func textResult(text string, isError bool) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isError,
	}
}

// trimSpace reports the byte slice with leading/trailing ASCII whitespace
// removed — used only to decide whether a line is blank (avoids importing
// strings + an allocation per line for the common non-blank case).
func trimSpace(b []byte) []byte {
	i := 0
	for i < len(b) && isSpace(b[i]) {
		i++
	}
	j := len(b)
	for j > i && isSpace(b[j-1]) {
		j--
	}
	return b[i:j]
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n'
}
