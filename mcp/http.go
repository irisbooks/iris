package mcp

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	jsonv2 "encoding/json/v2"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"

	"github.com/irisbooks/iris/jsonx"
)

// Streamable HTTP request headers. MCP-Protocol-Version exists in both
// eras (legacy clients send it after initialize, from 2025-06-18 on);
// Mcp-Method and Mcp-Name are 2026-07-28 routing headers.
const (
	headerProtocolVersion = "MCP-Protocol-Version"
	headerMethod          = "Mcp-Method"
	headerName            = "Mcp-Name"
)

// HandlePOST answers one Streamable HTTP POST carrying a single JSON-RPC
// message and returns the status plus the application/json body; body is
// nil for a notification (202). Both HTTP deployments call it — the
// loopback HTTPHandler and the backend's Lambda — so the header rules
// live in one place. GET and DELETE are the caller's to refuse with 405:
// neither era of this server has a GET stream or a session to end.
func (h *Handler) HandlePOST(ctx context.Context, hdr http.Header, body []byte) (int, []byte) {
	if hdr == nil {
		hdr = http.Header{} // nil means stdio to dispatch; HTTP always checks headers
	}
	rep := h.dispatch(ctx, body, hdr)
	if !rep.respond {
		return http.StatusAccepted, nil
	}
	out, err := jsonx.Marshal(rep.resp)
	if err != nil {
		return http.StatusInternalServerError, []byte(`{"jsonrpc":"2.0","error":{"code":-32603,"message":"marshal failed"}}`)
	}
	return rep.status, out
}

// checkHeaders applies the 2026-07-28 header rules: the routing headers
// must be present and agree with the body, so an intermediary routing
// on a header can't be steered away from what the server executes. It
// returns the HeaderMismatch message, or "" when the headers are good.
func checkHeaders(hdr http.Header, req rpcRequest, version string) string {
	if msg := headerMatches(hdr, headerProtocolVersion, version); msg != "" {
		return msg
	}
	if msg := headerMatches(hdr, headerMethod, req.Method); msg != "" {
		return msg
	}
	if req.Method == "tools/call" {
		var p struct {
			Name string `json:"name"`
		}
		_ = jsonv2.Unmarshal(req.Params, &p, clientJSON)
		return headerMatches(hdr, headerName, p.Name)
	}
	return ""
}

func headerMatches(hdr http.Header, name, want string) string {
	got := hdr.Get(name)
	if got == "" {
		return "missing " + name + " header"
	}
	if name == headerName {
		var ok bool
		if got, ok = decodeHeaderValue(got); !ok {
			return "malformed " + name + " header"
		}
	}
	if got != want {
		return fmt.Sprintf("%s header %q does not match the body value %q", name, got, want)
	}
	return ""
}

// decodeHeaderValue undoes the spec's Base64 sentinel (=?base64?…?=),
// which clients use for values that aren't plain header-safe ASCII.
func decodeHeaderValue(v string) (string, bool) {
	const prefix, suffix = "=?base64?", "?="
	if len(v) < len(prefix)+len(suffix) || !strings.HasPrefix(v, prefix) || !strings.HasSuffix(v, suffix) {
		return v, true
	}
	b, err := base64.StdEncoding.DecodeString(v[len(prefix) : len(v)-len(suffix)])
	if err != nil {
		return "", false
	}
	return string(b), true
}

// HTTPHandler returns an http.Handler implementing the MCP Streamable-HTTP
// transport for the given tool set. It is intended for localhost use
// (`iris mcp serve --http 127.0.0.1:PORT`): a client that cannot spawn a
// child process registers this endpoint instead of stdio.
//
// Every request must carry `Authorization: Bearer <token>`. Loopback
// alone is not a boundary: any process or other OS user on the machine
// can reach it, and the tools act with the host's cloud credential.
// An empty token admits nobody.
//
// The handler accepts one JSON-RPC message per POST and replies with the
// single JSON-RPC response as application/json (or 202 for a
// notification). Every other method gets 405: there is no server→client
// SSE stream and no session to delete.
//
// Dispatch is serialized behind a mutex: tool handlers capture the
// process-global os.Stdout, so two concurrent verb runs would race. One
// request at a time preserves the same invariant the stdio loop relies on.
func HTTPHandler(ctx context.Context, info ServerInfo, tools []Tool, token string) http.Handler {
	h := NewHandler(info, tools)
	var mu sync.Mutex
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if !originAllowed(r) {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
		if !bearerAllowed(r, token) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="iris mcp serve"`)
			http.Error(w, "missing or wrong bearer token (see `iris mcp serve --help`)", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		if err != nil {
			http.Error(w, "read body: "+err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		status, out := h.HandlePOST(r.Context(), r.Header, body)
		mu.Unlock()
		if out == nil {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(out)
	})
	return mux
}

// bearerAllowed reports whether r carries `Authorization: Bearer <token>`.
// The comparison is constant-time so response timing can't reveal the
// token byte by byte.
func bearerAllowed(r *http.Request, token string) bool {
	if token == "" {
		return false
	}
	const prefix = "Bearer "
	got := r.Header.Get("Authorization")
	if len(got) <= len(prefix) || !strings.EqualFold(got[:len(prefix)], prefix) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(strings.TrimSpace(got[len(prefix):])), []byte(token)) == 1
}

// ServeHTTP starts an HTTP MCP server bound to addr and blocks until ctx is
// cancelled or the server errors. addr should be a loopback address
// (127.0.0.1:PORT); binding to a non-loopback host is refused to avoid
// exposing the host's credential-bearing verbs to the network. token is
// the bearer every request must present; an empty one is refused.
func ServeHTTP(ctx context.Context, addr string, info ServerInfo, tools []Tool, token string) error {
	if err := requireLoopback(addr); err != nil {
		return err
	}
	if token == "" {
		return &bindError{addr: addr, msg: "refusing to serve without a bearer token"}
	}
	srv := &http.Server{Addr: addr, Handler: HTTPHandler(ctx, info, tools, token)}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

// requireLoopback rejects any bind address whose host is not a loopback
// interface. An empty host ("" / ":PORT") binds all interfaces and is
// refused; the MCP server runs verbs with the host's credential and must
// not be reachable off-box.
func requireLoopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return &bindError{addr: addr, msg: "address must be host:port — " + err.Error()}
	}
	if host == "" {
		return &bindError{addr: addr, msg: "refusing to bind all interfaces; use 127.0.0.1:PORT"}
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return &bindError{addr: addr, msg: "host must be a loopback address (127.0.0.1, ::1, or localhost)"}
	}
	return nil
}

type bindError struct {
	addr string
	msg  string
}

func (e *bindError) Error() string { return "mcp http: " + e.addr + ": " + e.msg }

// originAllowed guards against DNS-rebinding: a browser-based attacker
// page can POST to 127.0.0.1 but its requests carry a non-local Origin.
// Non-browser clients omit Origin entirely, which we allow.
func originAllowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	// Accept only localhost/loopback origins.
	o := strings.TrimSpace(origin)
	for _, prefix := range []string{"http://localhost", "https://localhost", "http://127.0.0.1", "https://127.0.0.1", "http://[::1]", "https://[::1]"} {
		if o == prefix || strings.HasPrefix(o, prefix+":") || strings.HasPrefix(o, prefix+"/") {
			return true
		}
	}
	return false
}
