//go:build !windows

package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/irisbooks/iris/minisign"
	"github.com/irisbooks/iris/overlay/overlaytest"
)

func TestReleaseKeyMatchesInstallers(t *testing.T) {
	for _, name := range []string{"install.sh", "install.ps1"} {
		b, err := os.ReadFile("../../../site/public/" + name)
		if os.IsNotExist(err) {
			t.Skip("the installers are outside a standalone iris source release")
		}
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), minisign.ReleasePublicKey) {
			t.Errorf("%s release key differs from the binary's update verifier", name)
		}
	}
}

// Exercise the actual POSIX installer in a disposable install directory,
// including its verification and immutable-release download contract.
func TestUnixInstallerUpgradePreservesOldOnFailure(t *testing.T) {
	src, err := os.ReadFile("../../../site/public/install.sh")
	if os.IsNotExist(err) {
		t.Skip("the installers are outside a standalone iris source release")
	}
	if err != nil {
		t.Fatal(err)
	}
	key := overlaytest.NewKey()
	script := strings.ReplaceAll(string(src), minisign.ReleasePublicKey, key.PublicKey())
	asset := "iris_" + runtime.GOOS + "_" + runtime.GOARCH
	for _, mode := range []string{"success", "bad-checksum", "missing-checksum", "missing-manifest", "bad-signature", "wrong-version"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "bad-signature" {
				if _, err := exec.LookPath("minisign"); err != nil {
					t.Skip("minisign not installed")
				}
			}
			dir := t.TempDir()
			installDir := filepath.Join(dir, "bin")
			if err := os.Mkdir(installDir, 0o755); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(installDir, "iris")
			old := "old working binary"
			if err := os.WriteFile(target, []byte(old), 0o755); err != nil {
				t.Fatal(err)
			}
			binary := []byte("#!/bin/sh\necho 'iris v0.2.0'\n")
			if mode == "wrong-version" {
				binary = []byte("#!/bin/sh\necho 'iris v0.1.0'\n")
			}
			hash := sha256.Sum256(binary)
			sums := []byte(fmt.Sprintf("%x  %s\n", hash, asset))
			if mode == "bad-checksum" {
				sums = []byte(fmt.Sprintf("%064d  %s\n", 0, asset))
			}
			if mode == "missing-checksum" {
				sums = []byte(fmt.Sprintf("%x  other_asset\n", hash))
			}
			sig := key.Sign(sums, "release checksums")
			if mode == "bad-signature" {
				sig = overlaytest.NewKey().Sign(sums, "release checksums")
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/latest/version.txt":
					fmt.Fprintln(w, "v0.2.0")
				case "/v0.2.0/" + asset:
					w.Write(binary)
				case "/v0.2.0/checksums.txt":
					if mode == "missing-manifest" {
						http.NotFound(w, r)
					} else {
						w.Write(sums)
					}
				case "/v0.2.0/checksums.txt.minisig":
					w.Write(sig)
				default:
					t.Errorf("installer requested unexpected URL %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			t.Setenv("IRIS_DL_BASE", srv.URL)
			t.Setenv("IRIS_INSTALL_DIR", installDir)
			t.Setenv("IRIS_VERSION", "latest")
			scriptPath := filepath.Join(dir, "install.sh")
			if err := os.WriteFile(scriptPath, []byte(script), 0o644); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command("/bin/sh", scriptPath).CombinedOutput()
			got, readErr := os.ReadFile(target)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if mode == "success" {
				if err != nil || string(got) != string(binary) {
					t.Fatalf("install: %v; %s; got %q", err, out, got)
				}
			} else if err == nil || string(got) != old {
				t.Fatalf("failed install lost old binary: %v; %s; got %q", err, out, got)
			}
			entries, _ := os.ReadDir(installDir)
			if len(entries) != 1 {
				t.Fatalf("staging files leaked: %v", entries)
			}
		})
	}
}
