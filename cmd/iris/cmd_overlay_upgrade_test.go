package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/overlaytest"
)

// overlayReleases stands in for github.com/irisbooks/overlays: release
// assets under /download/<pin>/ and the releases list under /releases.
// Bundles are signed with a throwaway key the CLI is switched to.
func overlayReleases(t *testing.T, key *overlaytest.Key, versions ...string) *httptest.Server {
	t.Helper()
	assets := map[string][]byte{}
	var list []map[string]any
	for _, v := range versions {
		pin := "jp-small-asset-deduction@" + v
		tarGz, err := overlaytest.Bundle("jp-small-asset-deduction", v)
		if err != nil {
			t.Fatal(err)
		}
		assets["/download/"+pin+"/"+pin+".tar.gz"] = tarGz
		assets["/download/"+pin+"/"+pin+".tar.gz.minisig"] = key.SignBundle(tarGz, pin)
		list = append(list, map[string]any{"tag_name": pin})
	}
	list = append(list,
		map[string]any{"tag_name": "jp-small-asset-deduction@2999.01.1", "draft": true},
		map[string]any{"tag_name": "us@2999.01.1"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/releases" {
			_ = jsonx.Write(w, list)
			return
		}
		b, ok := assets[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(srv.Close)
	t.Setenv(overlaysURLEnv, srv.URL+"/download")
	t.Setenv(overlaysAPIEnv, srv.URL+"/releases")
	t.Setenv(overlaysDirEnv, t.TempDir())
	prev := overlayReleaseKey
	overlayReleaseKey = key.PublicKey()
	t.Cleanup(func() { overlayReleaseKey = prev })
	return srv
}

func readBookConfig(t *testing.T, bookPath string) book.Config {
	t.Helper()
	cfg, err := book.ParseConfigFile(filepath.Join(bookPath, book.FileBook))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// upgrade picks the newest published release (not a draft, not another
// overlay), verifies it, rewrites the pin and the book layer's extends,
// keeps the layer trusted — and afterwards every CLI path evaluates the
// new version from the cache, with no pin warning.
func TestOverlayUpgrade_PinsNewestRelease(t *testing.T) {
	overlayReleases(t, overlaytest.NewKey(), "2099.01.1", "2099.02.1")
	bookPath := writeBadJPRegimeBook(t)
	mustMkdir(t, filepath.Join(bookPath, "config", "overlays"))
	mustWrite(t, filepath.Join(bookPath, "config", "overlays", "overlay.yaml"),
		"id: house-policy\nextends: "+overlay.EmbeddedDefaultPin("jp-small-asset-deduction")+"   # the published overlay\n")
	old, err := overlay.LoadBookLayer(os.DirFS(bookPath), book.DirOverlays, overlay.Embedded()["jp-small-asset-deduction"])
	if err != nil {
		t.Fatal(err)
	}
	if err := recordTrustedOverlay(bookPath, old.BookSHA); err != nil {
		t.Fatal(err)
	}

	out := captureStdout(t, func(e *env) int {
		if code := cmdOverlayUpgrade(e, []string{bookPath}); code != 0 {
			t.Fatalf("upgrade exit %d", code)
		}
		return 0
	})
	if !strings.Contains(out, "Pinned jp-small-asset-deduction@2099.02.1") {
		t.Errorf("output: %s", out)
	}
	cfg := readBookConfig(t, bookPath)
	if cfg.Overlay != "jp-small-asset-deduction@2099.02.1" {
		t.Fatalf("pin = %q", cfg.Overlay)
	}
	layer, _ := os.ReadFile(filepath.Join(bookPath, "config", "overlays", "overlay.yaml"))
	if !strings.Contains(string(layer), "extends: jp-small-asset-deduction@2099.02.1") || !strings.Contains(string(layer), "# the published overlay") {
		t.Errorf("layer not rewritten in place: %s", layer)
	}
	ov, issues := resolveBookOverlay(bookPath, cfg, nil)
	if ov == nil || ov.Pin() != "jp-small-asset-deduction@2099.02.1" || ov.BookSHA == "" || len(issues) != 0 {
		t.Fatalf("after upgrade: %v (layer %q), issues %v", ov, ov.BookSHA, issues)
	}
}

// fetch downloads what a (cloned) book pins; a bundle signed with any
// other key is refused and never cached.
func TestOverlayFetch_VerifiesAndCaches(t *testing.T) {
	overlayReleases(t, overlaytest.NewKey(), "2099.01.1")
	bookPath := writeBadJPRegimeBook(t)
	bookFile := filepath.Join(bookPath, book.FileBook)
	raw, _ := os.ReadFile(bookFile)
	mustWrite(t, bookFile, string(mustSetTopLevelString(t, raw, "overlay", "jp-small-asset-deduction@2099.01.1")))

	if _, issues := publishedOverlay(bookPath, readBookConfig(t, bookPath)); len(issues) != 1 || issues[0].Severity != "error" {
		t.Fatalf("before fetch: want one error for the unavailable pin, got %v", issues)
	}
	if code := cmdOverlayFetch(discard(), []string{bookPath}); code != 0 {
		t.Fatalf("fetch exit %d", code)
	}
	if o, _ := publishedOverlay(bookPath, readBookConfig(t, bookPath)); o != nil {
		t.Fatal("cache-only fetch changed Book execution")
	}
	if code := cmdOverlayInstall(discard(), []string{bookPath}); code != 0 {
		t.Fatal("install failed", code)
	}
	o, issues := publishedOverlay(bookPath, readBookConfig(t, bookPath))
	if o.Pin() != "jp-small-asset-deduction@2099.01.1" || len(issues) != 0 {
		t.Fatalf("after fetch: %s, issues %v", o.Pin(), issues)
	}

	// Same release, served signed by a key that is not the release key.
	overlayReleases(t, overlaytest.NewKey(), "2099.01.1")
	prev := overlayReleaseKey
	overlayReleaseKey = overlaytest.NewKey().PublicKey()
	defer func() { overlayReleaseKey = prev }()
	if code := cmdOverlayFetch(discard(), []string{bookPath}); code == 0 {
		t.Fatal("fetch accepted a bundle signed by another key")
	}
	entries, _ := os.ReadDir(os.Getenv(overlaysDirEnv))
	if len(entries) != 0 {
		t.Fatalf("an unverified bundle was cached: %v", entries)
	}
}

func TestOverlayUpgrade_RefusesUnpublishedVersion(t *testing.T) {
	overlayReleases(t, overlaytest.NewKey(), "2099.01.1")
	bookPath := writeBadJPRegimeBook(t)
	before, _ := os.ReadFile(filepath.Join(bookPath, book.FileBook))
	if code := cmdOverlayUpgrade(discard(), []string{"--to", "jp-small-asset-deduction@2099.09.9", bookPath}); code == 0 {
		t.Fatal("upgraded to a version that is not released")
	}
	if code := cmdOverlayUpgrade(discard(), []string{"--to", "us@2099.01.1", bookPath}); code == 0 {
		t.Fatal("upgraded to another overlay")
	}
	after, _ := os.ReadFile(filepath.Join(bookPath, book.FileBook))
	if string(before) != string(after) {
		t.Fatal("a refused upgrade changed book.yaml")
	}
}

func mustSetTopLevelString(t *testing.T, raw []byte, key, value string) []byte {
	t.Helper()
	out, err := setTopLevelString(raw, key, value)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSetTopLevelStringPreservesMappingAndComments(t *testing.T) {
	in := "region: JP\noverlay: jp-small-asset-deduction@2026.09.1  # pinned\nnested:\n  overlay: keep\n"
	got := string(mustSetTopLevelString(t, []byte(in), "overlay", "jp-small-asset-deduction@2026.10.1"))
	for _, text := range []string{"overlay: jp-small-asset-deduction@2026.10.1", "# pinned", "overlay: keep", "region: JP"} {
		if !strings.Contains(got, text) {
			t.Fatal("YAML edit lost fact/comment", got)
		}
	}
	for _, in := range []string{"region: JP", "{region: JP, nested: {overlay: keep}}"} {
		got := mustSetTopLevelString(t, []byte(in), "overlay", "jp-small-asset-deduction@1")
		cfg, err := book.ParseConfigBytes(got)
		if err != nil || cfg.Overlay != "jp-small-asset-deduction@1" || cfg.Region != "JP" {
			t.Fatal(string(got), err)
		}
	}
}

// A new book selects versions this iris has built in. fetch downloads nothing
// for them, says so, and succeeds with no network and an empty cache.
func TestOverlayFetch_BuiltInVersionsNeedNoDownload(t *testing.T) {
	t.Setenv(overlaysDirEnv, t.TempDir())
	t.Setenv(overlaysURLEnv, "http://127.0.0.1:1")
	root := filepath.Join(t.TempDir(), "book")
	if code := silence(t, func(e *env) int { return cmdInit(e, []string{"--name", "New", "--region", "JP", root}) }); code != 0 {
		t.Fatal("init", code)
	}
	if cfg := readBookConfig(t, root); len(cfg.Overlays) == 0 {
		t.Fatal("a new book selects the built-in packages")
	}
	var code int
	out := captureStdout(t, func(e *env) int { code = cmdOverlayFetch(e, []string{root}); return code })
	if code != 0 || strings.Contains(out, "Fetched and verified") || !strings.Contains(out, "is built into this iris. Nothing to fetch.") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}
