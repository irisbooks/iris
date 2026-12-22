package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/irisbooks/iris/jsonx"
)

// A package that hasn't released lately sits past the newest 100 releases;
// one command lists the pages once, however many packages it asks about.
func TestReleaseListingPagesPastTheNewestHundredOnce(t *testing.T) {
	var all []map[string]any
	for i := 149; i >= 1; i-- {
		all = append(all, map[string]any{"tag_name": fmt.Sprintf("busy@2026.%02d.%d", 1+i%12, i)})
	}
	all = append(all, map[string]any{"tag_name": "quiet@2026.01.2", "draft": true},
		map[string]any{"tag_name": "quiet@2026.01.1"})
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		size, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if size != releasePageSize || page < 1 {
			t.Errorf("unexpected query %q", r.URL.RawQuery)
		}
		start := min((page-1)*size, len(all))
		_ = jsonx.Write(w, all[start:min(start+size, len(all))])
	}))
	defer server.Close()
	t.Setenv(overlaysAPIEnv, server.URL+"/releases")

	var releases releaseListing
	if got, err := releases.newest("quiet"); err != nil || got != "quiet@2026.01.1" {
		t.Fatal("a release on the second page was missed", got, err)
	}
	if _, err := releases.newest("busy"); err != nil || requests != 2 {
		t.Fatal("the listing was not shared", err, requests)
	}
	if got, err := releases.newest("absent"); err != nil || got != "" {
		t.Fatal("a package with no releases was found", got, err)
	}
}
