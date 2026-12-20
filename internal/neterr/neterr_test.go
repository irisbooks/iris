package neterr

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// closedAddr returns a loopback address nothing listens on.
func closedAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

func TestDoNamesWhyNoResponseArrived(t *testing.T) {
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer hang.Close()
	tlsServer := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer tlsServer.Close()
	refusingProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden) // an egress proxy denying the host
	}))
	defer refusingProxy.Close()
	strandedProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway) // the proxy could not reach the host
	}))
	defer strandedProxy.Close()
	proxyTo := func(raw string) *http.Client {
		u, _ := url.Parse(raw)
		return &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(u)}}
	}
	noSuchHost := &http.Client{Transport: &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "api.example.invalid", IsNotFound: true}}
	}}}
	resolverDown := &http.Client{Transport: &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "server misbehaving", Name: "api.example.invalid", IsTemporary: true}}
	}}}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	for _, tc := range []struct {
		name      string
		client    *http.Client
		ctx       context.Context
		url       string
		kind      Kind
		retryable bool
		says      string
	}{
		{"server never answers", &http.Client{Timeout: 50 * time.Millisecond}, context.Background(), hang.URL, KindTimeout, true, "no HTTP response"},
		{"nothing listening", http.DefaultClient, context.Background(), "http://" + closedAddr(t), KindConnect, true, "connection to 127.0.0.1 failed"},
		{"name does not exist", noSuchHost, context.Background(), "https://api.example.invalid", KindDNS, false, "could not resolve api.example.invalid"},
		{"resolver unavailable", resolverDown, context.Background(), "https://api.example.invalid", KindDNS, true, "could not resolve"},
		{"untrusted certificate", http.DefaultClient, context.Background(), tlsServer.URL, KindTLS, false, "secure connection to 127.0.0.1 failed"},
		{"proxy refuses the host", proxyTo(refusingProxy.URL), context.Background(), "https://api.example.invalid", KindProxy, false, "proxy connection failed"},
		{"proxy cannot reach the host", proxyTo(strandedProxy.URL), context.Background(), "https://api.example.invalid", KindProxy, true, "proxy connection failed"},
		{"proxy down", proxyTo("http://" + closedAddr(t)), context.Background(), "https://api.example.invalid", KindProxy, true, "proxy connection failed"},
		{"caller canceled", http.DefaultClient, canceled, hang.URL, KindCanceled, false, "request canceled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(tc.ctx, http.MethodPost, tc.url+"/api/x?X-Amz-Signature=SECRET", nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := Do(tc.client, req)
			if resp != nil {
				t.Fatal("response returned with an error")
			}
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("not a *neterr.Error: %v", err)
			}
			if e.Kind != tc.kind || e.Retryable != tc.retryable {
				t.Fatalf("kind=%s retryable=%v, want %s %v (%v)", e.Kind, e.Retryable, tc.kind, tc.retryable, err)
			}
			message := err.Error()
			label := "not retryable"
			if tc.retryable {
				label = "retryable"
			}
			for _, want := range []string{"POST " + tc.url + "/api/x: ", tc.says, "(" + string(tc.kind) + "; " + label + ")"} {
				if !strings.Contains(message, want) {
					t.Errorf("message %q missing %q", message, want)
				}
			}
			if strings.Contains(message, "SECRET") {
				t.Errorf("message leaks the query: %q", message)
			}
		})
	}
}

func TestDoKeepsTheCauseForCallers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+closedAddr(t), nil)
	_, err := Do(http.DefaultClient, req)
	if !errors.Is(fmt.Errorf("sync: %w", err), context.Canceled) {
		t.Fatal("context.Canceled lost", err)
	}
}

func TestTimeoutNamesItsBudget(t *testing.T) {
	e := &Error{Method: "POST", URL: "https://irisbooks.io/api/cli-auth/device/start", Kind: KindTimeout, Retryable: true, Budget: APITimeout,
		Detail: "context deadline exceeded (Client.Timeout exceeded while awaiting headers)"}
	want := "POST https://irisbooks.io/api/cli-auth/device/start: no HTTP response within 45s (timeout; retryable): context deadline exceeded (Client.Timeout exceeded while awaiting headers)"
	if e.Error() != want {
		t.Fatalf("got  %q\nwant %q", e.Error(), want)
	}
}

func TestStatusErrorCarriesStatusAndRetryability(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "https://bucket.example/books/a.md?X-Amz-Signature=SECRET", nil)
	for _, tc := range []struct {
		status    int
		detail    string
		retryable bool
		want      string
	}{
		{503, `{"message":"Service Unavailable"}`, true, `GET https://bucket.example/books/a.md: HTTP 503 (retryable): {"message":"Service Unavailable"}`},
		{504, "", true, "GET https://bucket.example/books/a.md: HTTP 504 (retryable)"},
		{429, "", true, "GET https://bucket.example/books/a.md: HTTP 429 (retryable)"},
		{400, `{"error":"invalid request"}`, false, `GET https://bucket.example/books/a.md: HTTP 400 (not retryable): {"error":"invalid request"}`},
		{409, "", false, "GET https://bucket.example/books/a.md: HTTP 409 (not retryable)"},
	} {
		e := StatusError(req, tc.status, tc.detail)
		if e.Error() != tc.want || e.Retryable != tc.retryable || e.Kind != KindStatus || e.Status != tc.status {
			t.Errorf("status %d: %q retryable=%v", tc.status, e.Error(), e.Retryable)
		}
	}
}

// The text of CloudFront's own error page is what distinguishes an edge
// failure from an API answer, so it must survive as one readable line.
func TestBodyTextReducesHTMLPages(t *testing.T) {
	page := `<!DOCTYPE HTML PUBLIC "-//W3C//DTD HTML 4.01 Transitional//EN" "http://www.w3.org/TR/html4/loose.dtd">
<HTML><HEAD><META HTTP-EQUIV="Content-Type" CONTENT="text/html; charset=iso-8859-1">
<TITLE>ERROR: The request could not be satisfied</TITLE>
</HEAD><BODY>
<H1>504 Gateway Timeout ERROR</H1>
<H2>The request could not be satisfied.</H2>
<HR noshade size="1px">
CloudFront attempted to establish a connection with the origin, but either the attempt failed or the origin closed the connection.
We can&#39;t connect to the server for this app or website at this time.
<BR clear="all">
<PRE>
Generated by cloudfront (CloudFront)
Request ID: AbC123xyz==
</PRE>
</BODY></HTML>`
	text := BodyText([]byte(page))
	for _, want := range []string{"504 Gateway Timeout ERROR", "CloudFront attempted to establish a connection with the origin", "We can't connect", "Request ID: AbC123xyz=="} {
		if !strings.Contains(text, want) {
			t.Errorf("%q missing %q", text, want)
		}
	}
	if strings.ContainsAny(text, "<>\n") {
		t.Errorf("markup or line breaks left: %q", text)
	}
	if got := BodyText([]byte(" {\"error\":\"denied\",\"code\":\"FORBIDDEN\"}\n")); got != `{"error":"denied","code":"FORBIDDEN"}` {
		t.Errorf("JSON body changed: %q", got)
	}
	if got := BodyText([]byte("<p>" + strings.Repeat("x", 2*maxHTMLText) + "</p>")); len([]rune(got)) != maxHTMLText+1 {
		t.Errorf("long page not capped: %d runes", len([]rune(got)))
	}
}

func TestWithoutURLKeepsTheClassification(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "https://bucket.example/books/a.md?X-Amz-Signature=SECRET", nil)
	e := StatusError(req, 503, "").WithoutURL()
	if e.Error() != "HTTP 503 (retryable)" || !e.Retryable || e.Status != 503 {
		t.Fatalf("got %q %+v", e.Error(), e)
	}
}

func TestDetailOf(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "https://irisbooks.io/api/x", nil)
	if d := DetailOf(fmt.Errorf("pull: %w", StatusError(req, 502, ""))); d == nil || *d != (Detail{Kind: KindStatus, Status: 502, Retryable: true}) {
		t.Fatalf("status detail = %+v", d)
	}
	if d := DetailOf(errors.New("validation failed")); d != nil {
		t.Fatalf("non-network error got detail %+v", d)
	}
}

// A request that got no response says how far it got and when it failed, so
// a stall in the network path reads differently from a slow server.
func TestDoNamesThePhase(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
	}))
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/x", nil)
	_, err := Do(&http.Client{Timeout: 100 * time.Millisecond}, req)
	d := DetailOf(err)
	if d == nil || d.Phase != PhaseWait || d.ElapsedMs < 100 || !strings.Contains(err.Error(), "while waiting for the response, after") {
		t.Fatalf("detail %+v, error %v", d, err)
	}
	req, _ = http.NewRequest(http.MethodGet, "http://"+closedAddr(t)+"/api/x", nil)
	_, err = Do(http.DefaultClient, req)
	if d := DetailOf(err); d == nil || d.Phase != PhaseConnect {
		t.Fatalf("refused connection: %+v %v", d, err)
	}
}
