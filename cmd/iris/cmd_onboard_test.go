package main

import (
	jsonv2 "encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// isolateOnboardEnv points the skill + Claude Desktop config at temp paths
// and disables Codex, so onboard never touches the developer's real
// ~/.claude, app config, or ~/.codex.
func isolateOnboardEnv(t *testing.T) {
	t.Helper()
	t.Setenv("IRISBOOKS_CLAUDE_HOME", filepath.Join(t.TempDir(), ".claude"))
	t.Setenv("IRISBOOKS_CLAUDE_CONFIG", filepath.Join(t.TempDir(), "claude_desktop_config.json"))
	t.Setenv("IRISBOOKS_CODEX_BIN", "")
}

// registerEarlierMCP writes the `irisbooks` entries an earlier onboard
// registered: Claude Code's .mcp.json beside another server, and the
// project configs of Cursor, Gemini CLI and VS Code.
func registerEarlierMCP(t *testing.T, bookPath string) {
	t.Helper()
	entry := `{"command":"/old/iris","args":["mcp","serve","--book-path","` + filepath.ToSlash(bookPath) + `"]}`
	for rel, body := range map[string]string{
		".mcp.json":             `{"mcpServers":{"other":{"command":"x"},"irisbooks":` + entry + `}}`,
		".cursor/mcp.json":      `{"mcpServers":{"irisbooks":` + entry + `}}`,
		".gemini/settings.json": `{"theme":"dark","mcpServers":{"irisbooks":` + entry + `}}`,
		".vscode/mcp.json":      `{"servers":{"irisbooks":` + entry + `}}`,
	} {
		path := filepath.Join(bookPath, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func readJSONFile(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var m map[string]any
	if err := jsonv2.Unmarshal(data, &m); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return m
}

// Onboard registers nothing: assistants run iris as a command. What an
// earlier onboard registered goes, and everything else in those files stays.
func TestOnboard_RemovesEarlierMCPRegistrations(t *testing.T) {
	isolateOnboardEnv(t)
	bookPath := reportTestBook(t)
	registerEarlierMCP(t, bookPath)
	out := captureStdout(t, func(e *env) int { return cmdOnboard(e, []string{"--book-path", bookPath}) })
	if !strings.Contains(out, "removed MCP server") || !strings.Contains(out, "drops the removed MCP server") {
		t.Errorf("onboard did not report the removal:\n%s", out)
	}
	servers := readJSONFile(t, filepath.Join(bookPath, ".mcp.json"))["mcpServers"].(map[string]any)
	if _, ok := servers["irisbooks"]; ok {
		t.Errorf(".mcp.json still registers irisbooks: %v", servers)
	}
	if _, ok := servers["other"]; !ok {
		t.Errorf("sibling server lost: %v", servers)
	}
	if gemini := readJSONFile(t, filepath.Join(bookPath, ".gemini", "settings.json")); gemini["theme"] != "dark" || gemini["mcpServers"] != nil {
		t.Errorf("gemini settings: %v", gemini)
	}
	for _, rel := range []string{".cursor/mcp.json", ".vscode/mcp.json"} {
		if _, err := os.Stat(filepath.Join(bookPath, filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Errorf("%s left behind (err=%v)", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("IRISBOOKS_CLAUDE_HOME"), "skills", "iris", "SKILL.md")); err != nil {
		t.Errorf("skill not written: %v", err)
	}
}

func TestOnboard_WritesNoMCPConfig(t *testing.T) {
	isolateOnboardEnv(t)
	bookPath := reportTestBook(t)
	out := captureStdout(t, func(e *env) int { return cmdOnboard(e, []string{"--book-path", bookPath}) })
	if _, err := os.Stat(filepath.Join(bookPath, ".mcp.json")); !os.IsNotExist(err) {
		t.Errorf(".mcp.json written (err=%v)", err)
	}
	if strings.Contains(out, "drops the removed MCP server") {
		t.Errorf("restart hint with nothing removed:\n%s", out)
	}
}

func TestOnboard_DryRunWritesNothing(t *testing.T) {
	isolateOnboardEnv(t)
	bookPath := reportTestBook(t)
	registerEarlierMCP(t, bookPath)
	before, err := os.ReadFile(filepath.Join(bookPath, ".mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func(e *env) int { return cmdOnboard(e, []string{"--book-path", bookPath, "--dry-run"}) })
	if !strings.Contains(out, "would remove MCP server") {
		t.Errorf("dry run reported no pending removals:\n%s", out)
	}
	if after, err := os.ReadFile(filepath.Join(bookPath, ".mcp.json")); err != nil || string(after) != string(before) {
		t.Errorf(".mcp.json touched by --dry-run: %v", err)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("IRISBOOKS_CLAUDE_HOME"), "skills", "iris")); !os.IsNotExist(err) {
		t.Errorf("skill written by --dry-run (err=%v)", err)
	}
}

// The client flags and --status went with registration; they are unknown
// flags now.
func TestOnboard_RejectsRegistrationFlags(t *testing.T) {
	isolateOnboardEnv(t)
	bookPath := reportTestBook(t)
	for _, flag := range []string{"--claude-desktop", "--codex", "--cursor", "--gemini", "--vscode", "--status", "--json"} {
		if code := silence(t, func(e *env) int { return cmdOnboard(e, []string{"--book-path", bookPath, flag}) }); code != 2 {
			t.Errorf("%s: exit = %d; want 2", flag, code)
		}
	}
}

func TestOnboard_RemovesCodexRegistration(t *testing.T) {
	isolateOnboardEnv(t)
	bookPath := reportTestBook(t)
	logPath := offboardCodexStub(t)
	if code := silence(t, func(e *env) int { return cmdOnboard(e, []string{"--book-path", bookPath}) }); code != 0 {
		t.Fatalf("onboard exit = %d", code)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("codex stub never invoked: %v", err)
	}
	if !strings.Contains(string(data), "mcp remove irisbooks") || strings.Contains(string(data), "mcp add") {
		t.Errorf("want only `codex mcp remove`; calls:\n%s", data)
	}
}

func TestOnboard_RejectsNonBook(t *testing.T) {
	isolateOnboardEnv(t)
	dir := t.TempDir() // not a book
	if code := silence(t, func(e *env) int { return cmdOnboard(e, []string{"--book-path", dir}) }); code != 1 {
		t.Errorf("onboard on non-book exit = %d; want 1", code)
	}
}

func TestOnboardPreservesLegacyContractAndDryRunDoesNotInstallIt(t *testing.T) {
	isolateOnboardEnv(t)
	root := reportTestBook(t)
	if err := os.Remove(filepath.Join(root, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	legacy := "# My existing contract\nPost automatically under these owner-specific conditions.\n"
	if err := os.WriteFile(filepath.Join(root, "LLM-GUIDE.md"), []byte(legacy), 0644); err != nil {
		t.Fatal(err)
	}
	if code := silence(t, func(e *env) int { return cmdOnboard(e, []string{"--book-path", root, "--dry-run"}) }); code != 0 {
		t.Fatal(code)
	}
	if _, err := os.Stat(filepath.Join(root, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatal("dry run installed a guide")
	}
	if code := silence(t, func(e *env) int { return cmdOnboard(e, []string{"--book-path", root, "--no-skill"}) }); code != 0 {
		t.Fatal(code)
	}
	for _, name := range []string{"AGENTS.md", "LLM-GUIDE.md"} {
		if body, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(body) != legacy {
			t.Fatalf("legacy policy changed in %s: %v", name, err)
		}
	}
}
