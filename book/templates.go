package book

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
)

// TemplatesFS exposes the embedded template filesystem so callers
// outside this package (e.g. cmd/iris, cmd/desktop) can read starter
// files without each maintaining its own copy. `all:` ensures dotfiles
// like .gitignore are included.
//
// Paths look like:
//
//	templates/charts/JP-ja.yaml
//	templates/config/rules.yaml
//	templates/lang/en/CLAUDE.md
//	templates/AGENTS.md
//	templates/lang/en/README.md
//	templates/lang/en/notes/workflow.md
//	templates/.gitignore
//
//go:embed all:templates
var TemplatesFS embed.FS

// AgentGuide is the English AGENTS.md every new book starts with. It only
// points to the manual bundled with iris and the connector, so it stays true
// across releases; the rules themselves are in the working-in-a-book chapter.
// Human README files follow the book language; agent reference stays English.
func AgentGuide() ([]byte, error) {
	guide, err := ReadTemplate(FileAgents)
	if err != nil {
		return nil, err
	}
	return Canonicalize(guide), nil
}

// ReadTemplate reads a single file from the embedded template FS. The
// path is relative to the templates root (e.g. "lang/en/CLAUDE.md").
func ReadTemplate(relPath string) ([]byte, error) {
	return TemplatesFS.ReadFile("templates/" + relPath)
}

// WriteClaudeMD writes the language-matched CLAUDE.md template to the book
// root. Claude Code auto-reads this when launched from the book directory;
// overwriting is the desired behavior (the file is a short forward that
// doesn't carry user-specific content).
func WriteClaudeMD(root, language string) error {
	return writeLangStub(root, language, "CLAUDE.md", FileClaude)
}

func writeLangStub(root, language, srcName, destRel string) error {
	b, err := readLangFile(language, srcName)
	if err != nil {
		return fmt.Errorf("load %s template: %w", srcName, err)
	}
	target := filepath.Join(root, destRel)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return os.WriteFile(target, b, 0o644)
}

// readLangFile pulls a lang/<language>/<path> file, falling back to lang/en.
func readLangFile(language, path string) ([]byte, error) {
	if b, err := TemplatesFS.ReadFile(fmt.Sprintf("templates/lang/%s/%s", language, path)); err == nil {
		return b, nil
	}
	return TemplatesFS.ReadFile("templates/lang/en/" + path)
}
