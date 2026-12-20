package main

import (
	"fmt"
	"net/http"
	"sync/atomic"
)

type privacyOfflineTransport struct {
	calls         atomic.Int32
	beforeRequest func()
}

func (p *privacyOfflineTransport) RoundTrip(*http.Request) (*http.Response, error) {
	p.calls.Add(1)
	if p.beforeRequest != nil {
		p.beforeRequest()
	}
	return nil, fmt.Errorf("privacy test refuses all outbound HTTP")
}
