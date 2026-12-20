package main

import (
	"fmt"
	"io"
	"path/filepath"

	"github.com/irisbooks/iris/internal/mcpregister"
)

// mcpFileTarget is one file an `irisbooks` MCP registration can live in:
// Claude Code's `.mcp.json`, every ProjectClients entry, and Claude Desktop's
// global config. Codex is not file-based (its TOML is managed through
// `codex mcp`) and is handled separately.
type mcpFileTarget struct {
	name string
	path string
	key  string
}

// mcpFileTargets enumerates every file a registration could live in for this
// book, whether or not the client is still installed, so leftovers from an
// uninstalled client are found too. Claude Desktop is skipped only if its
// config path can't resolve (no user config dir).
func mcpFileTargets(bookAbs string) []mcpFileTarget {
	targets := []mcpFileTarget{{name: "Claude Code", path: filepath.Join(bookAbs, ".mcp.json"), key: "mcpServers"}}
	for _, c := range mcpregister.ProjectClients {
		targets = append(targets, mcpFileTarget{name: c.Name, path: c.ConfigPath(bookAbs), key: c.ServersKey})
	}
	if cfgPath, err := mcpregister.ClaudeDesktopConfigPath(); err == nil {
		targets = append(targets, mcpFileTarget{name: "Claude Desktop", path: cfgPath, key: "mcpServers"})
	}
	return targets
}

// removeMCPRegistrations removes the `irisbooks` MCP server from every config
// that could name it for this book and from the Codex CLI. Assistants run iris
// as a command, so a registration left in a client is a second set of tools
// for the same work. Sibling servers and unrelated keys are kept, and a file
// that ends up empty is deleted. With dryRun it only reports. It returns how
// many registrations it removed, or would remove.
func removeMCPRegistrations(bookAbs string, dryRun bool, out, errOut io.Writer) int {
	removed := 0
	for _, t := range mcpFileTargets(bookAbs) {
		if dryRun {
			if ok, err := mcpregister.Registered(t.path, t.key, mcpregister.ServerName); err != nil {
				fmt.Fprintf(errOut, "  (%s: %v)\n", t.name, err)
			} else if ok {
				fmt.Fprintf(out, "would remove MCP server from %s (%s)\n", t.path, t.name)
				removed++
			}
			continue
		}
		ok, err := mcpregister.RemoveFromFile(t.path, t.key, mcpregister.ServerName)
		if err != nil {
			fmt.Fprintf(errOut, "  (%s config not updated: %v)\n", t.name, err)
			continue
		}
		if ok {
			fmt.Fprintf(out, "✓ removed MCP server from %s (%s)\n", t.path, t.name)
			removed++
		}
	}

	// Codex's TOML is managed through its own `codex mcp remove`, never
	// hand-edited.
	if dryRun {
		if registered, err := mcpregister.CodexRegistered(); err != nil {
			fmt.Fprintf(errOut, "  (Codex: %v)\n", err)
		} else if registered {
			fmt.Fprintln(out, "would remove MCP server from the Codex CLI (`codex mcp remove`)")
			removed++
		}
	} else if ok, err := mcpregister.UnregisterCodex(); err != nil {
		fmt.Fprintf(errOut, "  (Codex not updated: %v)\n", err)
	} else if ok {
		fmt.Fprintln(out, "✓ removed MCP server from the Codex CLI")
		removed++
	}
	return removed
}
