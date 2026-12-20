package book

import (
	"fmt"
	"os"
	"path/filepath"
)

// AGENTS.md at the book root is the source of truth for AI-agent
// working instructions inside a book. CLAUDE.md ships by default as a
// short forward (auto-installed by `iris init`), so Claude Code is
// covered. A "shim" is an extra per-tool file for tools that use a
// different file name (e.g. Cursor, Copilot); each shim forwards
// directly to AGENTS.md.

// ShimID identifies a supported AI tool.
type ShimID string

const (
	ShimCursor  ShimID = "cursor"
	ShimCopilot ShimID = "copilot"
)

// ShimDef describes how to materialize a shim file for one tool.
type ShimDef struct {
	ID    ShimID
	Label string
	Path  string // relative to book root
	Body  string // literal contents written to disk
}

// ShimStatus is what the UI reads: definition + whether the file exists.
type ShimStatus struct {
	ID      ShimID `json:"id"`
	Label   string `json:"label"`
	Path    string `json:"path"`
	Present bool   `json:"present"`
}

// shimDefs is the single source of truth for supported tools.
// Append new entries here; callers stay data-driven.
var shimDefs = []ShimDef{
	{
		ID:    ShimCursor,
		Label: "Cursor",
		Path:  ".cursorrules",
		Body:  "Follow the conventions in AGENTS.md at the book root. Read it before making edits.\n",
	},
	{
		ID:    ShimCopilot,
		Label: "GitHub Copilot",
		Path:  ".github/copilot-instructions.md",
		Body: `Follow the conventions in [AGENTS.md](../AGENTS.md) at the book
root. Read that file before making edits.
`,
	},
}

// ListShims reports which tool shims are currently present in the book.
func ListShims(root string) []ShimStatus {
	out := make([]ShimStatus, 0, len(shimDefs))
	for _, d := range shimDefs {
		_, err := os.Stat(filepath.Join(root, d.Path))
		out = append(out, ShimStatus{
			ID:      d.ID,
			Label:   d.Label,
			Path:    d.Path,
			Present: err == nil,
		})
	}
	return out
}

// WriteShim creates (or overwrites) the tool's shim file.
func WriteShim(root string, id ShimID) error {
	def, ok := lookupShim(id)
	if !ok {
		return fmt.Errorf("unknown shim id: %s", id)
	}
	target := filepath.Join(root, def.Path)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return os.WriteFile(target, []byte(def.Body), 0o644)
}

// RemoveShim deletes the tool's shim file. Already-missing is not an error.
func RemoveShim(root string, id ShimID) error {
	def, ok := lookupShim(id)
	if !ok {
		return fmt.Errorf("unknown shim id: %s", id)
	}
	target := filepath.Join(root, def.Path)
	if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// ShimPath returns the relative path of the shim file for id. The second
// return is false if id is unknown.
func ShimPath(id ShimID) (string, bool) {
	if d, ok := lookupShim(id); ok {
		return d.Path, true
	}
	return "", false
}

func lookupShim(id ShimID) (ShimDef, bool) {
	for _, d := range shimDefs {
		if d.ID == id {
			return d, true
		}
	}
	return ShimDef{}, false
}
