package update

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/overlay/overlaytest"
)

func TestCheckVersions(t *testing.T) {
	for _, tc := range []struct {
		current, latest, status string
		available               *bool
	}{
		{"v0.1.0", "v0.2.0", "update_available", boolPtr(true)},
		{"0.2.0", "v0.2.0", "up_to_date", boolPtr(false)},
		{"v0.10.0", "v0.9.0", "newer_than_latest", boolPtr(false)},
		{"1.0.0+build.2", "v1.0.0", "up_to_date", boolPtr(false)},
		{"0.1.0-dev", "v0.2.0", "development", nil},
		{"v0.3.0-rc.1", "v0.2.0", "development", nil},
		{"hash-dirty", "v0.2.0", "development", nil},
	} {
		t.Run(tc.current, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/latest/version.txt" {
					t.Errorf("unexpected download %s", r.URL.Path)
				}
				fmt.Fprintln(w, tc.latest)
			}))
			defer srv.Close()
			r, err := NewClient(srv.URL).Check(context.Background(), tc.current)
			if err != nil || r.Status != tc.status {
				t.Fatalf("%+v, %v", r, err)
			}
			if tc.available == nil {
				if r.UpdateAvailable != nil {
					t.Fatalf("unknown version must have null availability")
				}
			} else if r.UpdateAvailable == nil || *r.UpdateAvailable != *tc.available {
				t.Fatalf("availability %+v", r)
			}
		})
	}
}

func boolPtr(v bool) *bool { return &v }

func TestCheckRejectsMalformedOrUnavailableLatest(t *testing.T) {
	for _, latest := range []string{"<html>error</html>", "v01.0.0", "v1.0.0-rc.1", "../../bad", strings.Repeat("x", 129)} {
		t.Run(latest[:min(len(latest), 20)], func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, latest) }))
			defer srv.Close()
			r, err := NewClient(srv.URL).Check(context.Background(), "v0.1.0")
			if err == nil || r.Status != "check_failed" || r.UpdateAvailable != nil {
				t.Fatalf("%+v, %v", r, err)
			}
		})
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "offline", 503) }))
	defer srv.Close()
	if _, err := NewClient(srv.URL).Check(context.Background(), "v0.1.0"); err == nil {
		t.Fatal("HTTP error accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewClient(srv.URL).Check(ctx, "v0.1.0"); err == nil {
		t.Fatal("cancellation ignored")
	}
}

func TestInstallVerifiedReplacementAndFailuresPreserveOldBinary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture executables are shell scripts; Windows compile is checked separately")
	}
	key := overlaytest.NewKey()
	for _, mode := range []string{"success", "wrong-key", "tampered-signature", "bad-checksum", "missing-checksum", "duplicate-checksum", "missing-signature", "wrong-version", "broken-executable", "missing-binary"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "iris")
			old := []byte("old working binary")
			if err := os.WriteFile(target, old, 0o755); err != nil {
				t.Fatal(err)
			}
			binary := []byte("#!/bin/sh\necho 'iris v0.2.0'\n")
			if mode == "wrong-version" {
				binary = []byte("#!/bin/sh\necho 'iris v0.1.0'\n")
			}
			if mode == "broken-executable" {
				binary = []byte("#!/bin/sh\nexit 1\n")
			}
			hash := sha256.Sum256(binary)
			sums := []byte(fmt.Sprintf("%x  %s\n", hash, AssetName()))
			switch mode {
			case "bad-checksum":
				sums = []byte(fmt.Sprintf("%064d  %s\n", 0, AssetName()))
			case "missing-checksum":
				sums = []byte(fmt.Sprintf("%x  iris_wrong_arch\n", hash))
			case "duplicate-checksum":
				sums = append(sums, sums...)
			}
			sig := key.Sign(sums, "release checksums")
			if mode == "wrong-key" {
				sig = overlaytest.NewKey().Sign(sums, "release checksums")
			}
			if mode == "tampered-signature" {
				sig = []byte("bad signature")
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v0.2.0/checksums.txt":
					w.Write(sums)
				case "/v0.2.0/checksums.txt.minisig":
					if mode == "missing-signature" {
						http.NotFound(w, r)
					} else {
						w.Write(sig)
					}
				case "/v0.2.0/" + AssetName():
					if mode == "missing-binary" {
						http.NotFound(w, r)
					} else {
						w.Write(binary)
					}
				default:
					t.Errorf("unexpected mutable or incorrect URL %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			c := NewClient(srv.URL)
			c.PublicKey = key.PublicKey()
			// Only a bound on a hung install: the deadline also cuts off the downloaded
			// executable's version check, which a loaded machine can take a second to run.
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			err := c.Install(ctx, target, "v0.2.0")
			got, readErr := os.ReadFile(target)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if mode == "success" {
				if err != nil || string(got) != string(binary) {
					t.Fatalf("install: %v; got %q", err, got)
				}
				st, _ := os.Stat(target)
				if st.Mode().Perm() != 0o755 {
					t.Fatalf("executable permissions lost: %v", st.Mode())
				}
			} else if err == nil || string(got) != string(old) {
				t.Fatalf("failure changed old binary: error %v, content %q", err, got)
			}
			entries, _ := os.ReadDir(dir)
			if len(entries) != 1 {
				t.Fatalf("stage files leaked: %v", entries)
			}
		})
	}
}

func TestInstallDownloadsTheGzippedExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture executables are shell scripts; Windows compile is checked separately")
	}
	key := overlaytest.NewKey()
	binary := []byte("#!/bin/sh\necho 'iris v0.2.0'\n")
	gzipped := func(b []byte) []byte {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		zw.Write(b)
		zw.Close()
		return buf.Bytes()
	}
	for _, mode := range []string{"success", "tampered", "other-executable", "not-gzip", "duplicate-checksum"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "iris")
			old := []byte("old working binary")
			if err := os.WriteFile(target, old, 0o755); err != nil {
				t.Fatal(err)
			}
			packed := gzipped(binary)
			switch mode {
			case "other-executable":
				// Signed as a .gz, but not of the signed executable.
				packed = gzipped([]byte("#!/bin/sh\necho 'iris v0.2.0'\n# other\n"))
			case "not-gzip":
				packed = binary
			}
			sums := fmt.Sprintf("%x  %s\n%x  %s.gz\n", sha256.Sum256(binary), AssetName(), sha256.Sum256(packed), AssetName())
			if mode == "duplicate-checksum" {
				sums += fmt.Sprintf("%x  %s.gz\n", sha256.Sum256(packed), AssetName())
			}
			served := packed
			if mode == "tampered" {
				served = gzipped([]byte("#!/bin/sh\necho 'iris v0.2.0'\n# tampered\n"))
			}
			sig := key.Sign([]byte(sums), "release checksums")
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v0.2.0/checksums.txt":
					fmt.Fprint(w, sums)
				case "/v0.2.0/checksums.txt.minisig":
					w.Write(sig)
				case "/v0.2.0/" + AssetName() + ".gz":
					if r.Header.Get("Accept-Encoding") != "identity" {
						t.Errorf("a .gz must not be decoded in transit: Accept-Encoding %q", r.Header.Get("Accept-Encoding"))
					}
					w.Write(served)
				default:
					t.Errorf("unexpected URL %s: a release with a .gz must not download the bare executable", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			c := NewClient(srv.URL)
			c.PublicKey = key.PublicKey()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			err := c.Install(ctx, target, "v0.2.0")
			got, _ := os.ReadFile(target)
			if mode == "success" {
				if err != nil || !bytes.Equal(got, binary) {
					t.Fatalf("install: %v; got %q", err, got)
				}
			} else if err == nil || !bytes.Equal(got, old) {
				t.Fatalf("failure changed old binary: error %v, content %q", err, got)
			}
			if entries, _ := os.ReadDir(dir); len(entries) != 1 {
				t.Fatalf("stage files leaked: %v", entries)
			}
		})
	}
}

func TestDefaultBaseFallsBackToTheReleasesRepo(t *testing.T) {
	if c := NewClient(""); c.BaseURL != DefaultBaseURL || c.Fallback != DefaultFallbackURL {
		t.Fatalf("default client %+v", c)
	}
	if c := NewClient("https://dev.example.test/dl"); c.Fallback != "" {
		t.Fatal("a chosen download base must not fall back")
	}
	if runtime.GOOS == "windows" {
		t.Skip("fixture executables are shell scripts")
	}
	key := overlaytest.NewKey()
	binary := []byte("#!/bin/sh\necho 'iris v0.2.0'\n")
	sums := fmt.Sprintf("%x  %s\n", sha256.Sum256(binary), AssetName())
	sig := key.Sign([]byte(sums), "release checksums")
	// The CDN holds only the newest release; GitHub names every file differently.
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "AccessDenied", 403) }))
	defer cdn.Close()
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest/download/version.txt":
			fmt.Fprintln(w, "v0.2.0")
		case "/download/v0.2.0/checksums.txt":
			fmt.Fprint(w, sums)
		case "/download/v0.2.0/checksums.txt.minisig":
			w.Write(sig)
		case "/download/v0.2.0/" + AssetName():
			w.Write(binary)
		default:
			t.Errorf("unexpected fallback URL %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer github.Close()
	c := &Client{BaseURL: cdn.URL, Fallback: github.URL, PublicKey: key.PublicKey(), HTTP: http.DefaultClient}
	if r, err := c.Check(context.Background(), "v0.1.0"); err != nil || r.LatestVersion != "v0.2.0" {
		t.Fatalf("check: %+v, %v", r, err)
	}
	target := filepath.Join(t.TempDir(), "iris")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := c.Install(context.Background(), target, "v0.2.0"); err != nil {
		t.Fatal("install from the releases repo:", err)
	}
	// Without a fallback the CDN's answer stands.
	c.Fallback = ""
	if _, err := c.Check(context.Background(), "v0.1.0"); err == nil {
		t.Fatal("no fallback, yet the check succeeded")
	}
}
