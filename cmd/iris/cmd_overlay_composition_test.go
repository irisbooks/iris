package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/overlaytest"
)

func cacheSalesDemo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(overlaysDirEnv, dir)
	key := overlaytest.NewKey()
	old := overlayReleaseKey
	overlayReleaseKey = key.PublicKey()
	t.Cleanup(func() { overlayReleaseKey = old })
	var data bytes.Buffer
	if err := overlay.WriteBundle(&data, os.DirFS(filepath.Join("..", "..", "overlay", "testdata")), "jp-sales-demo"); err != nil {
		t.Fatal(err)
	}
	pin := "jp-sales-demo@2026.10.1"
	sig := key.SignBundle(data.Bytes(), pin)
	if err := os.WriteFile(filepath.Join(dir, overlay.BundleName(pin)), data.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, overlay.BundleName(pin)+".minisig"), sig, 0o644); err != nil {
		t.Fatal(err)
	}
	return pin
}

func composedDemoBook(t *testing.T) string {
	t.Helper()
	demoPin := cacheSalesDemo(t)
	path := writeBadJPRegimeBook(t)
	raw, err := os.ReadFile(filepath.Join(path, book.FileBook))
	if err != nil {
		t.Fatal(err)
	}
	raw, err = removeTopLevelKey(raw, "overlay")
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, []byte("\noverlays: ["+overlay.EmbeddedDefaultPin("jp-tax-classification")+", "+demoPin+"]\noverlay_settings:\n  jp-sales-demo:\n    recipes:\n      monthly-sales:\n        params:\n          accounts: {exact: ['収益:Sales']}\n          from: '2026-09-01'\n          to: '2026-09-30'\n")...)
	mustWrite(t, filepath.Join(path, book.FileBook), string(raw))
	seedTestOverlay(t, path, overlay.EmbeddedDefaultPin("jp-tax-classification"), demoPin)
	return path
}

func mustResolvePublished(t *testing.T, path string, cfg book.Config) *overlay.Overlay {
	t.Helper()
	o, issues := publishedOverlay(path, cfg)
	if o == nil || overlayHasErrors(issues) {
		t.Fatalf("resolve: %v", issues)
	}
	return o
}

func TestOverlayValidationPreservesSettingErrorDetails(t *testing.T) {
	for _, lang := range []string{"en", "ja"} {
		t.Run(lang, func(t *testing.T) {
			path := composedDemoBook(t)
			file := filepath.Join(path, book.FileBook)
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			mustWrite(t, file, strings.Replace(string(raw), "language: ja", "language: "+lang, 1))
			raw, _ = os.ReadFile(file)
			mustWrite(t, file, strings.ReplaceAll(string(raw), "accounts: {exact: ['収益:Sales']}", "accounts: {contains: ''}"))
			code := 0
			output := captureStdout(t, func(e *env) int { code = cmdValidate(e, []string{"--json", path}); return code })
			if code == 0 || !strings.Contains(output, "account_selector.contains must be a non-empty string") || strings.Contains(output, "unknown message code") {
				t.Fatalf("setting error lost its diagnostic: code=%d %s", code, output)
			}
		})
	}
}
