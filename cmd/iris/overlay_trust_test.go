package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
	"github.com/irisbooks/iris/overlay/lifecycle"
)

// forgetBookTrust withdraws every trust record this user holds for root.
func forgetBookTrust(t *testing.T, root string) {
	t.Helper()
	for _, sha := range (cliTrust{}).Trusted(root) {
		if err := (cliTrust{}).Forget(root, sha); err != nil {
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
	if err := (cliTrust{}).Forget(root, sha); err != nil || isTrustedOverlay(root, sha) {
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

// The trust question lists what the trusted hash covers, each name on a line
// of its own: neither a name's escape codes nor a file the hash leaves out
// can rewrite what the person is asked.
func TestOverlayTrustShowsExactlyWhatIsTrusted(t *testing.T) {
	root, _ := preparationBook(t)
	local := filepath.Join(root, book.DirOverlays)
	mustMkdir(t, filepath.Join(local, "rules"))
	mustMkdir(t, filepath.Join(local, ".n"))
	mustWrite(t, filepath.Join(local, "overlay.yaml"), "id: house\nextends: ["+overlay.EmbeddedDefaultPin("journal-balance")+", tax-policy@1-dev, platform-import@1-dev]\n")
	mustWrite(t, filepath.Join(local, "rules/a.yaml"), "rules:\n- id: local.a\n  target: line\n  when: 'true'\n  assert: 'true'\n  message: {en: x}\n")
	for _, name := range []string{"zz\x1b[6A\x1b[J", ".n/x\n  0 rule(s), 0 recipe(s)"} {
		if err := os.WriteFile(filepath.Join(local, name), nil, 0o644); err != nil {
			t.Skip(err) // Windows takes neither name
		}
	}
	merged, err := overlay.LoadBookLayer(os.DirFS(root), book.DirOverlays, mustResolvePublished(t, root, readBookConfig(t, root)))
	if err != nil {
		t.Fatal(err)
	}
	sha := merged.BookSHA
	want := func(prefix string) string {
		return ":\n  " + prefix + "config/overlays/overlay.yaml\n  " + prefix + "config/overlays/rules/a.yaml\n  " + prefix + `config/overlays/zz\x1b[6A\x1b[J` + "\n  1 rule(s), "
	}
	var asked bytes.Buffer
	if !promptTrustOverlay(&env{In: strings.NewReader("y\n"), Err: &asked}, merged) || !strings.Contains(asked.String(), want("")) {
		t.Errorf("asked:\n%s", asked.String())
	}
	if code, out, errs := irisIn(t, "overlay", "trust", root); code != 0 || !strings.Contains(out, want("")) {
		t.Errorf("exit %d, %q, %s", code, errs, out)
	}
	if err := lifecycle.RetainLocal(lifecycleBook(root), "book:"+sha); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := irisIn(t, "overlay", "trust", "--source", "book:"+sha, root); code != 0 || !strings.Contains(out, want("config/overlay-packages/local/"+sha+"/")) {
		t.Errorf("exit %d, %q, %s", code, errs, out)
	}
}
