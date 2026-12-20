package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/overlaytest"
)

func writeBundle(t *testing.T, dir, id, version string) string {
	t.Helper()
	tarGz, err := overlaytest.Bundle(id, version)
	if err != nil {
		t.Fatal(err)
	}
	pin := id + "@" + version
	path := filepath.Join(dir, overlay.BundleName(pin))
	if err := os.WriteFile(path, tarGz, 0o644); err != nil {
		t.Fatal(err)
	}
	return pin + "=" + path
}

// Each release's index is the published one plus its bundles, one serial up,
// and only an index signed by the release key counts as published.
func TestCatalogExtendsThePublishedIndex(t *testing.T) {
	key := overlaytest.NewKey()
	prev := releaseKey
	releaseKey = key.PublicKey()
	t.Cleanup(func() { releaseKey = prev })
	dir := t.TempDir()
	first := filepath.Join(dir, "first.json")
	if err := catalog([]string{"--issued", "2026-12-01T00:00:00Z", "--out", first, writeBundle(t, dir, "journal-balance", "2099.01.1")}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(first+".minisig", key.Sign(data, overlay.CatalogComment(1)), 0o644); err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(dir, "second.json")
	if err := catalog([]string{"--issued", "2026-12-02T00:00:00Z", "--out", second, "--previous", first, writeBundle(t, dir, "inventory-disposal", "2099.01.1")}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(second)
	if err != nil {
		t.Fatal(err)
	}
	c, err := overlay.ParseCatalog(raw)
	if err != nil || c.Serial != 2 || len(c.Packages) != 2 || c.Issued != "2026-12-02T00:00:00Z" {
		t.Fatal("second index", c, err)
	}
	if err := os.WriteFile(first+".minisig", overlaytest.NewKey().Sign(data, overlay.CatalogComment(1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := catalog([]string{"--issued", "2026-12-02T00:00:00Z", "--out", second, "--previous", first}); err == nil || !strings.Contains(err.Error(), "package index") {
		t.Fatal("an index signed by another key was extended", err)
	}
}

// signedIndex writes an index of serial listing bundles, signed by key.
func signedIndex(t *testing.T, key *overlaytest.Key, dir string, serial int64, bundles ...string) string {
	t.Helper()
	path := filepath.Join(dir, "catalog-"+strings.Repeat("i", int(serial))+".json")
	var base overlay.Catalog
	base.Serial = serial - 1
	var entries []overlay.CatalogEntry
	for _, arg := range bundles {
		pin, file, _ := strings.Cut(arg, "=")
		tarGz, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		e, err := overlay.CatalogEntryFor(tarGz, pin)
		if err != nil {
			t.Fatal(err)
		}
		entries = append(entries, e)
	}
	next, err := base.Next(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), entries...)
	if err != nil {
		t.Fatal(err)
	}
	data, err := next.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".minisig", key.Sign(data, overlay.CatalogComment(serial)), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// Publishing checks the index against its bundles and against the published
// one: the next serial, or the same bytes when a publish is retried.
func TestVerifyCatalogFollowsThePublishedIndex(t *testing.T) {
	key := overlaytest.NewKey()
	prev := releaseKey
	releaseKey = key.PublicKey()
	t.Cleanup(func() { releaseKey = prev })
	dir := t.TempDir()
	balance := writeBundle(t, dir, "journal-balance", "2099.01.1")
	inventory := writeBundle(t, dir, "inventory-disposal", "2099.01.1")
	one := signedIndex(t, key, dir, 1, balance)
	two := signedIndex(t, key, dir, 2, balance, inventory)
	three := signedIndex(t, key, dir, 3, balance, inventory)

	for _, args := range [][]string{
		{"--catalog", one, "--first", balance},
		{"--catalog", two, "--after", one, inventory},
		{"--catalog", two, "--after", two},
	} {
		if err := verifyCatalog(args); err != nil {
			t.Fatal(args, err)
		}
	}
	for name, args := range map[string][]string{
		"skips a serial":         {"--catalog", three, "--after", one},
		"goes back":              {"--catalog", one, "--after", two},
		"not first":              {"--catalog", two, "--first"},
		"unlisted bundle":        {"--catalog", one, inventory},
		"bundle differs":         {"--catalog", one, "journal-balance@2099.01.1=" + strings.TrimPrefix(inventory, "inventory-disposal@2099.01.1=")},
		"another key's index":    {"--catalog", signedIndex(t, overlaytest.NewKey(), t.TempDir(), 1, balance)},
		"another key's previous": {"--catalog", two, "--after", signedIndex(t, overlaytest.NewKey(), t.TempDir(), 1, balance)},
	} {
		t.Run(name, func(t *testing.T) {
			if err := verifyCatalog(args); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}
