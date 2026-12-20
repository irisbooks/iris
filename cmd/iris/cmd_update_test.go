package main

import (
	"bytes"
	"context"
	jsonv2 "encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	binaryupdate "github.com/irisbooks/iris/internal/update"
)

func updateTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	old := version
	version = "v0.1.0"
	t.Cleanup(func() { version = old })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/latest/version.txt" {
			t.Errorf("check downloaded %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		fmt.Fprintln(w, "v0.2.0")
	}))
	t.Cleanup(srv.Close)
	t.Setenv("IRIS_DL_BASE", srv.URL)
	return srv
}

func TestUpdatePathMismatch(t *testing.T) {
	srv := updateTestServer(t)
	self := filepath.Join(t.TempDir(), "iris")
	dir := t.TempDir()
	name := "iris"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	r := checkUpdate(context.Background(), binaryupdate.NewClient(srv.URL), self)
	if !r.PathMismatch || r.PathExecutable == "" || !strings.Contains(r.Instructions, "PATH") {
		t.Fatalf("%+v", r)
	}
}

func TestUpdateRejectsDevelopmentAndInvalidArguments(t *testing.T) {
	updateTestServer(t)
	version = "0.1.0-dev"
	var out, stderr bytes.Buffer
	if code := runUpdate([]string{"--json"}, &out, &stderr); code != 1 {
		t.Fatalf("dev update exit %d", code)
	}
	for _, args := range [][]string{{"--unknown"}, {"unexpected"}} {
		if code := runUpdate(args, &out, &stderr); code != 2 {
			t.Fatalf("%v exit %d", args, code)
		}
	}
	if code := runUpdate([]string{"--help"}, &out, &stderr); code != 0 {
		t.Fatalf("help exit %d", code)
	}
}

func TestUpdateDoesNotReinstallOrDowngrade(t *testing.T) {
	updateTestServer(t)
	for _, current := range []string{"v0.2.0", "v0.3.0"} {
		version = current
		var out, stderr bytes.Buffer
		if code := runUpdate([]string{"--json"}, &out, &stderr); code != 0 {
			t.Fatalf("%s exit %d: %s", current, code, stderr.String())
		}
		var r updateReport
		if err := jsonv2.Unmarshal(out.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		if r.Updated || r.UpdateAvailable == nil || *r.UpdateAvailable {
			t.Fatalf("%+v", r)
		}
	}
}
