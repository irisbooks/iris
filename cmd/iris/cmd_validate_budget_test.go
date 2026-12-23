package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/book/booksync"
	"github.com/irisbooks/iris/overlay"
)

func TestValidateFixDoesNotWriteEarlierProposalsWhenChecksCannotFinish(t *testing.T) {
	root, rel := preparationBook(t)
	local := filepath.Join(root, book.DirOverlays)
	mustMkdir(t, filepath.Join(local, "rules"))
	mustMkdir(t, filepath.Join(local, "derive"))
	mustWrite(t, filepath.Join(local, "overlay.yaml"), "id: validation-budget\nextends: ["+overlay.EmbeddedDefaultPin("journal-balance")+", tax-policy@1-dev, platform-import@1-dev]\n")
	mustWrite(t, filepath.Join(local, "rules/output.yaml"), "rules:\n- id: local.output\n  target: line\n  when: size(line.memo) > 16384\n  assert: 'false'\n  args: {memo: line.memo}\n  message: {en: '{{.memo}}'}\n")
	mustWrite(t, filepath.Join(local, "derive/value.yaml"), "derivations:\n- id: local.value\n  target: line\n  when: '!has(line.validation_test)'\n  field: validation_test\n  expr: '1'\n  message: {en: Record validation test value}\n")
	cfg := readBookConfig(t, root)
	merged, err := overlay.LoadBookLayer(os.DirFS(root), book.DirOverlays, mustResolvePublished(t, root, cfg))
	if err != nil {
		t.Fatal(err)
	}
	if err := recordTrustedOverlay(root, merged.BookSHA); err != nil {
		t.Fatal(err)
	}
	// The earlier journal produces hints. A later file then exceeds the
	// rendering bound; --fix must not apply even those earlier proposals.
	later := "journals/2026-10/zz-output.md"
	mustWrite(t, filepath.Join(root, later), "---\nschema_version: 1\nstatus: draft\ndate: 2026-10-23\nlines:\n- {account: 'Assets:Cash', debit: 1, memo: '"+strings.Repeat("x", 16385)+"'}\n---\n")
	before, _ := os.ReadFile(filepath.Join(root, rel))
	largeBefore, _ := os.ReadFile(filepath.Join(root, later))
	code := -1
	out := captureStdout(t, func(e *env) int { code = cmdValidate(e, []string{"--json", "--apply", root}); return code })
	after, _ := os.ReadFile(filepath.Join(root, rel))
	largeAfter, _ := os.ReadFile(filepath.Join(root, later))
	if code != 1 || !strings.Contains(out, string(bookmsg.OverlayChecksIncomplete)) || !strings.Contains(out, "Record validation test value") {
		t.Fatal("incomplete checks/hints were not reported", code, out)
	}
	if !bytes.Equal(before, after) || !bytes.Equal(largeBefore, largeAfter) {
		t.Fatal("--fix wrote proposals after incomplete validation")
	}
	if !strings.Contains(out, "imbalanc") && !strings.Contains(out, "unbalanced") {
		t.Fatal("native accounting checks stopped with Overlay execution", out)
	}
}

// --apply records derived values under the book's sync lock, from the files as
// they are there; plain validation needs no lock.
func TestValidateApplyTakesTheSyncLock(t *testing.T) {
	root := filepath.Join(t.TempDir(), "book")
	if code := silence(t, func(e *env) int { return cmdInit(e, []string{"--region", "US", "--name", "Lock", root}) }); code != 0 {
		t.Fatal(code)
	}
	cfg := readBookConfig(t, root)
	local := filepath.Join(root, book.DirOverlays)
	for _, dir := range []string{filepath.Join(local, "derive"), filepath.Join(root, "journals/2026-10")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(t, filepath.Join(local, "overlay.yaml"), "id: lock\nextends: ["+strings.Join(overlay.LayerParents(cfg), ", ")+"]\n")
	mustWrite(t, filepath.Join(local, "derive/value.yaml"), "derivations:\n- id: local.value\n  target: line\n  when: '!has(line.lock_test)'\n  field: lock_test\n  expr: '1'\n  message: {en: Record the value}\n")
	merged, err := overlay.LoadBookLayer(os.DirFS(root), book.DirOverlays, mustResolvePublished(t, root, cfg))
	if err != nil {
		t.Fatal(err)
	}
	if err := recordTrustedOverlay(root, merged.BookSHA); err != nil {
		t.Fatal(err)
	}
	rel := filepath.Join(root, "journals/2026-10/a.md")
	mustWrite(t, rel, "---\nschema_version: 1\nstatus: draft\ndate: 2026-10-23\nlines:\n- {account: 'Assets:Cash', debit: 1}\n- {account: 'Equity:Owner', credit: 1}\n---\n")
	before, _ := os.ReadFile(rel)
	unlock, err := booksync.Lock(root)
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, int) {
		return captureBoth(t, func(e *env) int { return cmdValidate(e, append(args, root)) })
	}
	if out, code := run("--apply"); code != 1 || !strings.Contains(out, "active") {
		t.Fatalf("beside the lock's holder: exit %d\n%s", code, out)
	}
	if after, _ := os.ReadFile(rel); !bytes.Equal(before, after) {
		t.Fatal("a refused --apply wrote the entry")
	}
	if out, _ := run("--json"); !strings.Contains(out, "Record the value") {
		t.Fatalf("plain validation didn't run beside the lock's holder:\n%s", out)
	}
	unlock()
	run("--apply")
	if after, _ := os.ReadFile(rel); strings.Count(string(after), "lock_test: 1") != 2 {
		t.Fatalf("--apply didn't record the values:\n%s", after)
	}
}
