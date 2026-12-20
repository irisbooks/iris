// Integration test exercising the file-mode golden path:
//
//	init → validate (clean) → export CSV → check outputs
//
// Tests call cmd* functions directly (they're package-local) and check
// side effects on disk rather than capturing stdout. stdout noise during
// tests is tolerated. Seal/verify are server-side and covered by
// backend tests against the sync API.
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// silence redirects stdout/stderr to /dev/null for the duration of fn,
// then restores. Avoids noisy test output while still exercising real
// print paths.
func silence(t *testing.T, fn func() int) int {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatalf("open devnull: %v", err)
	}
	// Write-end for stdout/stderr: open a write-only devnull.
	nullW, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		null.Close()
		t.Fatalf("open devnull write: %v", err)
	}
	os.Stdout = nullW
	os.Stderr = nullW
	defer func() {
		os.Stdout = oldOut
		os.Stderr = oldErr
		nullW.Close()
		null.Close()
	}()
	return fn()
}

func writeJournal(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The init → validate → export golden path lives in
// testdata/scripts/emily_first_expense.txtar (see scripts_test.go). It was ported
// out of this file to the declarative testscript harness, which expresses
// the multi-command, multi-file-output journey more directly.

// TestInitRejectsExistingBook ensures iris init refuses to clobber a book.
func TestInitRejectsExistingBook(t *testing.T) {
	tmp := t.TempDir()
	bookPath := filepath.Join(tmp, "book")

	if code := silence(t, func() int {
		return cmdInit([]string{"--region", "JP", bookPath})
	}); code != 0 {
		t.Fatalf("first init should succeed, got %d", code)
	}
	if code := silence(t, func() int {
		return cmdInit([]string{"--region", "JP", bookPath})
	}); code == 0 {
		t.Fatalf("second init should fail (book already exists)")
	}
}

// --- archive-mode tests ---

// markBookAsArchive appends an archive marker to a book's config/book.yaml,
// flipping it into archive mode for the next CLI invocation.
func markBookAsArchive(t *testing.T, bookPath string) {
	t.Helper()
	configFile := filepath.Join(bookPath, "config", "book.yaml")
	body, err := os.ReadFile(configFile)
	if err != nil {
		t.Fatalf("read book.yaml: %v", err)
	}
	marker := "\narchive:\n  archived_at: 2026-04-30T15:00:00Z\n  source_book_id: BOOK#abc123\n  fiscal_year: 2025\n  seal_ref: seals/yearly/2025.json\n  locked: true\n"
	if err := os.WriteFile(configFile, append(body, []byte(marker)...), 0o644); err != nil {
		t.Fatalf("write book.yaml: %v", err)
	}
}

// TestStatusOnArchive — `iris status` against an archived folder
// returns 0 and the body must include the canonical banner. This is
// the surface most users will touch to understand archive mode.
func TestStatusOnArchive(t *testing.T) {
	tmp := t.TempDir()
	bookPath := filepath.Join(tmp, "book")

	if code := silence(t, func() int { return cmdInit([]string{"--region", "JP", bookPath}) }); code != 0 {
		t.Fatalf("init: %d", code)
	}
	markBookAsArchive(t, bookPath)

	out := captureStdout(t, func() int { return cmdStatus([]string{bookPath}) })
	if !strings.Contains(out, "ARCHIVE — FY2025") {
		t.Errorf("status output missing banner:\n%s", out)
	}
	if !strings.Contains(out, "read-only") {
		t.Errorf("status output missing read-only marker:\n%s", out)
	}
}

// TestStatusOnLiveBook — `iris status` on a live book prints book
// metadata but NO archive banner.
func TestStatusOnLiveBook(t *testing.T) {
	tmp := t.TempDir()
	bookPath := filepath.Join(tmp, "book")

	if code := silence(t, func() int { return cmdInit([]string{"--region", "JP", bookPath}) }); code != 0 {
		t.Fatalf("init: %d", code)
	}
	out := captureStdout(t, func() int { return cmdStatus([]string{bookPath}) })
	if strings.Contains(out, "ARCHIVE —") {
		t.Errorf("live book output should not contain banner:\n%s", out)
	}
	if !strings.Contains(out, "Name:") || !strings.Contains(out, "Local ID:") {
		t.Errorf("status output missing book identity:\n%s", out)
	}
}

// TestInitRefusesArchive — re-running init against an archived path
// must refuse cleanly so the user can't silently strip the marker.
func TestInitRefusesArchive(t *testing.T) {
	tmp := t.TempDir()
	bookPath := filepath.Join(tmp, "book")
	if code := silence(t, func() int { return cmdInit([]string{"--region", "JP", bookPath}) }); code != 0 {
		t.Fatalf("first init: %d", code)
	}
	markBookAsArchive(t, bookPath)

	// init normally refuses an existing book — but archive refusal must
	// happen BEFORE the existing-book check so the error message is
	// archive-specific.
	if code := silence(t, func() int { return cmdInit([]string{"--region", "JP", bookPath}) }); code == 0 {
		t.Fatal("init on archive should fail")
	}
}

// captureStdout runs fn with stdout redirected to a temp file, then
// returns the captured output. Stderr is silenced.
func captureStdout(t *testing.T, fn func() int) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	null, _ := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	os.Stdout = w
	os.Stderr = null
	done := make(chan string, 1)
	go func() {
		buf := make([]byte, 0, 4096)
		tmp := make([]byte, 1024)
		for {
			n, err := r.Read(tmp)
			if n > 0 {
				buf = append(buf, tmp[:n]...)
			}
			if err != nil {
				break
			}
		}
		done <- string(buf)
	}()
	fn()
	w.Close()
	os.Stdout = oldOut
	os.Stderr = oldErr
	if null != nil {
		null.Close()
	}
	return <-done
}

// TestWalkUp_ValidateFromSubdir — running `iris validate` with no path
// from inside a book subdirectory walks up to find the book and exits
// cleanly. This is the LLM-agent UX: it sits in `journals/2026/04/`
// after writing an entry and runs `iris validate` without arguments.
func TestWalkUp_ValidateFromSubdir(t *testing.T) {
	tmp := t.TempDir()
	bookPath := filepath.Join(tmp, "book")
	if code := silence(t, func() int { return cmdInit([]string{"--region", "JP", bookPath}) }); code != 0 {
		t.Fatalf("init: %d", code)
	}
	sub := filepath.Join(bookPath, "journals", "2026", "04")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	oldCwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	defer os.Chdir(oldCwd)
	if err := os.Chdir(sub); err != nil {
		t.Fatalf("chdir: %v", err)
	}

	// No args — validate must walk up and succeed.
	if code := silence(t, func() int { return cmdValidate(nil) }); code != 0 {
		t.Fatalf("validate (no args, from subdir) exit = %d; want 0", code)
	}
}

// TestWalkUp_ValidateOutsideBook — no args from outside any book must
// exit non-zero with a clear "not in a book" message rather than panic
// or read the wrong directory.
func TestWalkUp_ValidateOutsideBook(t *testing.T) {
	tmp := t.TempDir() // bare tempdir, not a book

	oldCwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	defer os.Chdir(oldCwd)
	if err := os.Chdir(tmp); err != nil {
		t.Fatalf("chdir: %v", err)
	}

	if code := silence(t, func() int { return cmdValidate(nil) }); code == 0 {
		t.Fatalf("validate (no args, outside book) should fail")
	}
}

// TestLanguageVariant covers the JP/en chart path.
func TestLanguageVariant(t *testing.T) {
	tmp := t.TempDir()
	bookPath := filepath.Join(tmp, "book-en")

	if code := silence(t, func() int {
		return cmdInit([]string{"--region", "JP", "--language", "en", bookPath})
	}); code != 0 {
		t.Fatalf("init --language en exit code = %d", code)
	}
	chartBytes, err := os.ReadFile(filepath.Join(bookPath, "config/chart-of-accounts.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	chart := string(chartBytes)
	if !strings.Contains(chart, "Assets:Bank") {
		t.Errorf("expected EN chart to contain 'Assets:Bank'; got:\n%s", chart[:min(200, len(chart))])
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
