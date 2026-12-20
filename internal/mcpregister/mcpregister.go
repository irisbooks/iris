// Package mcpregister finds and removes the `irisbooks` MCP server entry that
// `iris onboard` once registered with MCP clients: the standard
// `{"mcpServers": {...}}` config shape used by Claude Code (project-scoped
// `.mcp.json`), Claude Desktop, Cursor and Gemini CLI, the `{"servers": {...}}`
// variant VS Code reads from `.vscode/mcp.json`, and the Codex CLI through
// `codex mcp` (whose config is TOML we never hand-edit). Assistants run iris as
// a command, so nothing registers the server any more; onboard, offboard and
// uninstall clean up what is left.
package mcpregister

import (
	"bytes"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/irisbooks/iris/jsonx"
)

// ServerName is the key the iris server was registered under in every
// client's servers map.
const ServerName = "irisbooks"

// ProjectClient is an MCP client that reads a project-scoped config file
// from the book root (the same pattern as Claude Code's `.mcp.json`, under a
// client-specific path and key).
type ProjectClient struct {
	Name       string // human-readable, for command output
	RelPath    string // config file path relative to the book root (slash-separated)
	ServersKey string // top-level map the server entries live under
}

// ProjectClients are the MCP clients besides Claude Code whose project
// config could name the server.
var ProjectClients = []ProjectClient{
	{Name: "Cursor", RelPath: ".cursor/mcp.json", ServersKey: "mcpServers"},
	{Name: "Gemini CLI", RelPath: ".gemini/settings.json", ServersKey: "mcpServers"},
	{Name: "VS Code", RelPath: ".vscode/mcp.json", ServersKey: "servers"},
}

// ConfigPath returns the client's config path under bookRoot.
func (c ProjectClient) ConfigPath(bookRoot string) string {
	return filepath.Join(bookRoot, filepath.FromSlash(c.RelPath))
}

// ClaudeDesktopConfigPath returns the OS-specific path to Claude Desktop's
// config file. os.UserConfigDir already maps to the right per-OS root:
//
//	macOS   → ~/Library/Application Support/Claude/claude_desktop_config.json
//	Windows → %APPDATA%\Claude\claude_desktop_config.json
//	Linux   → ~/.config/Claude/claude_desktop_config.json
//
// An IRISBOOKS_CLAUDE_CONFIG override exists for tests.
func ClaudeDesktopConfigPath() (string, error) {
	if p := os.Getenv("IRISBOOKS_CLAUDE_CONFIG"); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	return filepath.Join(dir, "Claude", "claude_desktop_config.json"), nil
}

// Registered reports whether configPath names name under serversKey. A
// missing file is simply "not registered", not an error; a corrupt file is an
// error so a dry run can surface it instead of claiming "not registered".
func Registered(configPath, serversKey, name string) (bool, error) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("read %s: %w", configPath, err)
	}
	var root map[string]jsontext.Value
	if err := jsonv2.Unmarshal(data, &root); err != nil {
		return false, fmt.Errorf("parse %s: %w", configPath, err)
	}
	var servers map[string]jsontext.Value
	if raw, ok := root[serversKey]; ok {
		if err := jsonv2.Unmarshal(raw, &servers); err != nil {
			return false, fmt.Errorf("parse %s %q: %w", configPath, serversKey, err)
		}
	}
	_, ok := servers[name]
	return ok, nil
}

// RemoveFromFile deletes serversKey[name] from configPath, preserving every
// sibling server and unrelated top-level key. A missing file or absent entry
// is a no-op (removed=false, nil), so removal is idempotent. When the
// removal leaves the file with no content at all, the file itself is deleted
// — a config onboard created from scratch disappears completely.
func RemoveFromFile(configPath, serversKey, name string) (removed bool, err error) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("read %s: %w", configPath, err)
	}
	root := map[string]any{}
	if len(data) > 0 {
		if err := jsonv2.Unmarshal(data, &root); err != nil {
			return false, fmt.Errorf("parse %s: %w", configPath, err)
		}
	}
	servers, _ := root[serversKey].(map[string]any)
	if _, ok := servers[name]; !ok {
		return false, nil
	}
	delete(servers, name)
	if len(servers) == 0 {
		delete(root, serversKey)
	} else {
		root[serversKey] = servers
	}
	if len(root) == 0 {
		if err := os.Remove(configPath); err != nil {
			return false, fmt.Errorf("remove %s: %w", configPath, err)
		}
		return true, nil
	}
	out, err := jsonx.Marshal(root, jsontext.WithIndent("  "))
	if err != nil {
		return false, fmt.Errorf("encode config: %w", err)
	}
	out = append(out, '\n')
	if err := writeAtomic(configPath, out); err != nil {
		return false, err
	}
	return true, nil
}

// writeAtomic writes data to path via a same-dir temp + rename, creating
// parent directories as needed.
func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".mcp-config-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// codexBin resolves the Codex CLI binary. An IRISBOOKS_CODEX_BIN override
// exists for tests — set-but-empty disables Codex entirely, so test runs
// never touch a developer's real ~/.codex.
func codexBin() string {
	if p, ok := os.LookupEnv("IRISBOOKS_CODEX_BIN"); ok {
		return p
	}
	p, err := exec.LookPath("codex")
	if err != nil {
		return ""
	}
	return p
}

// CodexRegistered reports (best-effort, by scanning `codex mcp list`
// output) whether Codex currently has an irisbooks entry. (false, nil) when
// codex itself is absent — nothing can be registered with a client that
// isn't there.
func CodexRegistered() (bool, error) {
	bin := codexBin()
	if bin == "" {
		return false, nil
	}
	out, err := exec.Command(bin, "mcp", "list").CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("codex mcp list: %v: %s", err, bytes.TrimSpace(out))
	}
	return bytes.Contains(out, []byte(ServerName)), nil
}

// UnregisterCodex removes the irisbooks entry via `codex mcp remove`. A
// missing codex or an already-absent entry is a no-op (removed=false, nil),
// keeping removal idempotent; the pre-check via CodexRegistered is what
// lets a real `remove` failure surface as an error instead of being
// indistinguishable from "was never registered".
func UnregisterCodex() (removed bool, err error) {
	registered, err := CodexRegistered()
	if err != nil || !registered {
		return false, err
	}
	if out, err := exec.Command(codexBin(), "mcp", "remove", ServerName).CombinedOutput(); err != nil {
		return false, fmt.Errorf("codex mcp remove: %v: %s", err, bytes.TrimSpace(out))
	}
	return true, nil
}
