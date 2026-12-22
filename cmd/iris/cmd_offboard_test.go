package main

import (
	jsonv2 "encoding/json/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestOffboard_RemovesOnboardArtifacts(t *testing.T) {
	isolateOnboardEnv(t)
	bookPath := reportTestBook(t)
	if code := silence(t, func(e *env) int { return cmdOnboard(e, []string{"--book-path", bookPath}) }); code != 0 {
		t.Fatalf("onboard exit = %d", code)
	}
	for _, rel := range []string{".cursor/mcp.json", ".vscode/mcp.json"} {
		path := filepath.Join(bookPath, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		key := "mcpServers"
		if rel == ".vscode/mcp.json" {
			key = "servers"
		}
		if err := os.WriteFile(path, []byte(`{"`+key+`":{"irisbooks":{"command":"/old/iris"}}}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	skillPath := filepath.Join(os.Getenv("IRISBOOKS_CLAUDE_HOME"), "skills", "iris", "SKILL.md")
	if _, err := os.Stat(skillPath); err != nil {
		t.Fatalf("skill missing after onboard: %v", err)
	}

	if code := silence(t, func(e *env) int { return cmdOffboard(e, []string{"--book-path", bookPath}) }); code != 0 {
		t.Fatalf("offboard exit = %d", code)
	}

	// Configs holding only the iris entry end up empty → deleted entirely.
	for _, rel := range []string{".cursor/mcp.json", ".vscode/mcp.json"} {
		if _, err := os.Stat(filepath.Join(bookPath, filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Errorf("%s still present after offboard (err=%v)", rel, err)
		}
	}
	if _, err := os.Stat(skillPath); !os.IsNotExist(err) {
		t.Errorf("skill still present after offboard (err=%v)", err)
	}
}

func TestOffboard_PreservesForeignConfigContent(t *testing.T) {
	isolateOnboardEnv(t)
	bookPath := reportTestBook(t)
	// A pre-existing Gemini settings file with the user's own content.
	geminiPath := filepath.Join(bookPath, ".gemini", "settings.json")
	if err := os.MkdirAll(filepath.Dir(geminiPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(geminiPath, []byte(`{"theme":"dark","mcpServers":{"other":{"command":"x"},"irisbooks":{"command":"/old/iris"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := silence(t, func(e *env) int { return cmdOffboard(e, []string{"--book-path", bookPath}) }); code != 0 {
		t.Fatalf("offboard exit = %d", code)
	}
	data, err := os.ReadFile(geminiPath)
	if err != nil {
		t.Fatalf("gemini settings deleted despite foreign content: %v", err)
	}
	var m map[string]any
	if err := jsonv2.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if m["theme"] != "dark" {
		t.Errorf("user setting lost: %v", m)
	}
	if _, ok := m["mcpServers"].(map[string]any)["other"]; !ok {
		t.Errorf("sibling server lost: %v", m)
	}
}

func TestOffboard_Idempotent(t *testing.T) {
	isolateOnboardEnv(t)
	bookPath := reportTestBook(t)
	registerEarlierMCP(t, bookPath)
	if code := silence(t, func(e *env) int { return cmdOnboard(e, []string{"--book-path", bookPath}) }); code != 0 {
		t.Fatalf("onboard exit = %d", code)
	}
	for i := 0; i < 2; i++ {
		if code := silence(t, func(e *env) int { return cmdOffboard(e, []string{"--book-path", bookPath}) }); code != 0 {
			t.Fatalf("offboard run %d exit = %d", i, code)
		}
	}
	out := captureStdout(t, func(e *env) int { return cmdOffboard(e, []string{"--book-path", bookPath}) })
	if !strings.Contains(out, "Nothing to offboard") {
		t.Errorf("third offboard should find nothing; output:\n%s", out)
	}
}

func TestOffboard_DryRunRemovesNothing(t *testing.T) {
	isolateOnboardEnv(t)
	bookPath := reportTestBook(t)
	registerEarlierMCP(t, bookPath)
	out := captureStdout(t, func(e *env) int { return cmdOffboard(e, []string{"--book-path", bookPath, "--dry-run"}) })
	if !strings.Contains(out, "would remove MCP server") {
		t.Errorf("dry run reported no pending removals:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(bookPath, ".mcp.json")); err != nil {
		t.Errorf(".mcp.json touched by --dry-run: %v", err)
	}
}

// offboardCodexStub installs a fake codex whose `mcp list` reports an
// existing irisbooks entry, so offboard proceeds to `mcp remove`.
func offboardCodexStub(t *testing.T) (logPath string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("stub codex is a POSIX shell script")
	}
	dir := t.TempDir()
	logPath = filepath.Join(dir, "calls.log")
	stub := filepath.Join(dir, "codex")
	script := "#!/bin/sh\necho \"$@\" >> " + logPath + "\nif [ \"$2\" = list ]; then echo irisbooks; fi\n"
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("IRISBOOKS_CODEX_BIN", stub)
	return logPath
}

func TestOffboard_CodexStub(t *testing.T) {
	isolateOnboardEnv(t)
	bookPath := reportTestBook(t)
	logPath := offboardCodexStub(t)
	if code := silence(t, func(e *env) int { return cmdOffboard(e, []string{"--book-path", bookPath}) }); code != 0 {
		t.Fatalf("offboard exit = %d", code)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("codex stub never invoked: %v", err)
	}
	if !strings.Contains(string(data), "mcp remove irisbooks") {
		t.Errorf("codex mcp remove not invoked; calls:\n%s", data)
	}
}
