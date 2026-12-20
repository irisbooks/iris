package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// forgetBookTrust withdraws every trust record this user holds for root.
func forgetBookTrust(t *testing.T, root string) {
	t.Helper()
	for _, sha := range strings.Fields(trustedOverlaySHAs(root)) {
		if err := forgetTrustedOverlay(root, sha); err != nil {
			t.Fatal(err)
		}
	}
}

// A trust record that arrived inside the book folder (git, zip, a shared
// drive) is not consent; only this user's own record is.
func TestOverlayTrustIgnoresRecordShippedInsideBook(t *testing.T) {
	root := t.TempDir()
	const sha = "0123abcd"
	if err := os.MkdirAll(filepath.Join(root, ".iris"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".iris", "trusted-overlays"), []byte(sha+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if isTrustedOverlay(root, sha) {
		t.Fatal("in-book trust file treated as consent")
	}
	if err := recordTrustedOverlay(root, sha); err != nil {
		t.Fatal(err)
	}
	if !isTrustedOverlay(root, sha) || isTrustedOverlay(root, "other") {
		t.Fatal("user trust record not keyed by sha")
	}
	if isTrustedOverlay(t.TempDir(), sha) {
		t.Fatal("trust followed the sha to another folder")
	}
	store, err := trustStorePath()
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(store, root) {
		t.Fatal("trust store inside the book", store)
	}
	if err := forgetTrustedOverlay(root, sha); err != nil || isTrustedOverlay(root, sha) {
		t.Fatal("trust not withdrawn", err)
	}
}

func TestOverlayTrustKeysByRealPath(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Skip(err)
	}
	if err := recordTrustedOverlay(link, "abc"); err != nil {
		t.Fatal(err)
	}
	if !isTrustedOverlay(root, "abc") {
		t.Fatal("symlinked path recorded a different key")
	}
	if err := recordTrustedOverlay(root, "bad\tsha"); err == nil {
		t.Fatal("malformed sha recorded")
	}
}
