// Package neterr turns a failed HTTP exchange into one error that says what
// failed, whether any response arrived, and whether sending the same request
// again may succeed. CLI callers of the IrisBooks API, its downloads and the
// release and overlay servers route requests through Do, so a person or an AI
// reading the message can tell a local network problem from a server answer
// without guessing.
package neterr

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"
)

// APITimeout bounds one IrisBooks API request. CloudFront spends up to 30s
// (3 attempts × 10s) connecting to the API origin and API Gateway gives the
// Lambda 30s, so a budget above 30s lets the edge's 502/504 reach the CLI as
// a status instead of ending in a client timeout that hides where it failed.
const APITimeout = 45 * time.Second

// Kind names where an exchange failed. The values are stable: they appear in
// messages and in `iris sync --json`.
type Kind string

const (
	KindStatus   Kind = "status"   // a response arrived with a status the caller rejects
	KindTimeout  Kind = "timeout"  // no response within the time allowed
	KindDNS      Kind = "dns"      // the host name did not resolve
	KindConnect  Kind = "connect"  // the connection was refused, unreachable or dropped
	KindTLS      Kind = "tls"      // the TLS handshake or certificate check failed
	KindProxy    Kind = "proxy"    // the configured proxy failed or refused the tunnel
	KindCanceled Kind = "canceled" // the caller canceled the request
	KindOther    Kind = "other"
)

// Error describes one failed exchange. Retryable means the condition is
// transient: the same request may succeed if sent again. Whether a resend is
// safe for the operation stays the caller's call.
type Error struct {
	Method    string
	URL       string // scheme, host and path only: queries can carry signatures
	Kind      Kind
	Status    int // KindStatus only
	Retryable bool
	Budget    time.Duration // KindTimeout: the time allowed, when known
	Detail    string        // the server's message for KindStatus; the transport cause otherwise
	// Phase and Elapsed say how far a request without a response got and
	// when it failed: stuck resolving or connecting points at the network
	// path, waiting for the response at the server.
	Phase   Phase
	Elapsed time.Duration
	host    string
	cause   error
}

// Phase is the stage a request had reached when it failed.
type Phase string

const (
	PhaseDNS     Phase = "dns"     // resolving the host name
	PhaseConnect Phase = "connect" // opening the connection
	PhaseTLS     Phase = "tls"     // the TLS handshake
	PhaseSend    Phase = "send"    // writing the request
	PhaseWait    Phase = "wait"    // request sent, waiting for the response
)

var phaseLabels = map[Phase]string{
	PhaseDNS:     "while resolving the host name",
	PhaseConnect: "while connecting",
	PhaseTLS:     "during the TLS handshake",
	PhaseSend:    "while sending the request",
	PhaseWait:    "while waiting for the response",
}

func (e *Error) Unwrap() error { return e.cause }

// WithoutURL returns a copy whose message leaves the request out, for URLs
// that are themselves credentials, such as presigned downloads.
func (e *Error) WithoutURL() *Error {
	c := *e
	c.Method, c.URL = "", ""
	return &c
}

func (e *Error) Error() string {
	var b strings.Builder
	if e.URL != "" {
		fmt.Fprintf(&b, "%s %s: ", e.Method, e.URL)
	}
	if e.Kind == KindStatus {
		b.WriteString(StatusLabel(e.Status))
	} else {
		fmt.Fprintf(&b, "%s (%s; %s)", e.summary(), e.Kind, retryLabel(e.Retryable))
		if e.Phase != "" {
			fmt.Fprintf(&b, " %s, after %s", phaseLabels[e.Phase], elapsedLabel(e.Elapsed))
		}
	}
	if e.Detail != "" {
		b.WriteString(": " + e.Detail)
	}
	return b.String()
}

func (e *Error) summary() string {
	switch e.Kind {
	case KindTimeout:
		if budget := e.Budget.Round(time.Second); budget > 0 {
			return fmt.Sprintf("no HTTP response within %s", budget)
		}
		return "no HTTP response before the deadline"
	case KindDNS:
		return "could not resolve " + e.host
	case KindConnect:
		return "connection to " + e.host + " failed"
	case KindTLS:
		return "secure connection to " + e.host + " failed"
	case KindProxy:
		return "proxy connection failed"
	case KindCanceled:
		return "request canceled"
	}
	return "request failed"
}

// Do sends req and, when no response arrives, returns an *Error naming why.
// A response is returned as is: its status stays the caller's to judge.
func Do(client *http.Client, req *http.Request) (*http.Response, error) {
	budget := client.Timeout
	if deadline, ok := req.Context().Deadline(); ok {
		if left := time.Until(deadline); budget == 0 || left < budget {
			budget = left
		}
	}
	// Record how far the request gets, so a failure can say where it
	// stopped. The hooks run on the transport's goroutines.
	var mu sync.Mutex
	var phase Phase
	reach := func(p Phase) func() {
		return func() { mu.Lock(); phase = p; mu.Unlock() }
	}
	trace := &httptrace.ClientTrace{
		DNSStart:          func(httptrace.DNSStartInfo) { reach(PhaseDNS)() },
		ConnectStart:      func(string, string) { reach(PhaseConnect)() },
		TLSHandshakeStart: reach(PhaseTLS),
		GotConn:           func(httptrace.GotConnInfo) { reach(PhaseSend)() },
		WroteRequest:      func(httptrace.WroteRequestInfo) { reach(PhaseWait)() },
	}
	start := time.Now()
	resp, err := client.Do(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	if err == nil {
		return resp, nil
	}
	mu.Lock()
	reached := phase
	mu.Unlock()
	// url.Error repeats the method and the full URL, signed query included.
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	kind, retryable := classify(err, proxied(client, req))
	e := &Error{Method: req.Method, URL: redact(req.URL), Kind: kind, Retryable: retryable, Detail: err.Error(),
		Phase: reached, Elapsed: time.Since(start), host: req.URL.Hostname(), cause: err}
	if kind == KindTimeout {
		e.Budget = budget
	}
	return nil, e
}

// StatusError describes a response whose status the caller rejects. detail is
// the server's message, usually from BodyText, or "" to leave the body out.
func StatusError(req *http.Request, status int, detail string) *Error {
	return &Error{Method: req.Method, URL: redact(req.URL), Kind: KindStatus, Status: status, Retryable: StatusRetryable(status), Detail: detail, host: req.URL.Hostname()}
}

// StatusRetryable reports statuses that describe a transient condition:
// timeouts, throttling and server or edge failures. Other answers repeat
// until the request changes.
func StatusRetryable(status int) bool {
	switch status {
	case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusInternalServerError,
		http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// StatusLabel formats a rejected status with its retryability, such as
// "HTTP 503 (retryable)", for callers that name the request themselves.
func StatusLabel(status int) string {
	return fmt.Sprintf("HTTP %d (%s)", status, retryLabel(StatusRetryable(status)))
}

func retryLabel(retryable bool) string {
	if retryable {
		return "retryable"
	}
	return "not retryable"
}

// maxHTMLText caps the text kept from an HTML error page. CloudFront's runs
// to about 700 characters and ends with the Request ID that traces it.
const maxHTMLText = 1000

// BodyText renders an error body as one line. JSON and plain text stay as
// sent; an HTML page, such as CloudFront's error page, is reduced to its text.
func BodyText(body []byte) string {
	text := strings.TrimSpace(string(body))
	if !strings.HasPrefix(text, "<") {
		return text
	}
	var b strings.Builder
	inTag := false
	for _, r := range text {
		switch {
		case r == '<':
			inTag = true
			b.WriteByte(' ')
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	text = strings.Join(strings.Fields(html.UnescapeString(b.String())), " ")
	if runes := []rune(text); len(runes) > maxHTMLText {
		text = string(runes[:maxHTMLText]) + "…"
	}
	return text
}

// Detail is the machine-readable part of a failure, for JSON output.
type Detail struct {
	Kind      Kind `json:"kind"`
	Status    int  `json:"status,omitempty"`
	Retryable bool `json:"retryable"`
	// Phase and ElapsedMs are set when no response arrived.
	Phase     Phase `json:"phase,omitempty"`
	ElapsedMs int64 `json:"elapsedMs,omitempty"`
}

// DetailOf returns the failed exchange in err's chain, or nil.
func DetailOf(err error) *Detail {
	var e *Error
	if !errors.As(err, &e) {
		return nil
	}
	d := &Detail{Kind: e.Kind, Status: e.Status, Retryable: e.Retryable, Phase: e.Phase}
	if e.Phase != "" {
		d.ElapsedMs = e.Elapsed.Milliseconds()
	}
	return d
}

func classify(err error, proxied bool) (Kind, bool) {
	if errors.Is(err, context.Canceled) {
		return KindCanceled, false
	}
	var timeout net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout()) {
		return KindTimeout, true
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "proxyconnect" {
		// A dropped tunnel is transient. A proxy refusing the host answers
		// CONNECT with a plain error that holds until its allowlist changes.
		var dropped net.Error
		return KindProxy, errors.As(op.Err, &dropped)
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return KindDNS, !dns.IsNotFound
	}
	var record tls.RecordHeaderError
	var verify *tls.CertificateVerificationError
	var alert tls.AlertError
	if errors.As(err, &record) || errors.As(err, &verify) || errors.As(err, &alert) {
		return KindTLS, false
	}
	if op != nil || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) {
		return KindConnect, true
	}
	if proxied {
		// Go reports a proxy's refusal of CONNECT as a bare error holding only
		// the reason phrase: "Forbidden" from an egress allowlist, "Bad Gateway"
		// when the proxy itself could not reach the host.
		for status := 400; status < 600; status++ {
			if strings.EqualFold(err.Error(), http.StatusText(status)) {
				return KindProxy, StatusRetryable(status)
			}
		}
		return KindProxy, false
	}
	return KindOther, false
}

// proxied reports whether req leaves through an HTTP proxy. Wrapped
// transports in this CLI sit on http.DefaultTransport, which takes the proxy
// from the environment.
func proxied(client *http.Client, req *http.Request) bool {
	proxy := http.ProxyFromEnvironment
	if t, ok := client.Transport.(*http.Transport); ok {
		proxy = t.Proxy
	}
	if proxy == nil {
		return false
	}
	u, err := proxy(req)
	return err == nil && u != nil
}

func redact(u *url.URL) string {
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path, RawPath: u.RawPath}).String()
}

// elapsedLabel renders a wait as milliseconds under a second, otherwise to
// the tenth of a second.
func elapsedLabel(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return d.Round(100 * time.Millisecond).String()
}
