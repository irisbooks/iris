package book

import (
	"embed"
	"fmt"

	"github.com/irisbooks/iris/book/booktext"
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
	return booktext.Canonicalize(guide), nil
}

// ReadTemplate reads a single file from the embedded template FS. The
// path is relative to the templates root (e.g. "lang/en/CLAUDE.md").
func ReadTemplate(relPath string) ([]byte, error) {
	return TemplatesFS.ReadFile("templates/" + relPath)
}

// readLangFile pulls a lang/<language>/<path> file, falling back to lang/en.
func readLangFile(language, path string) ([]byte, error) {
	if b, err := TemplatesFS.ReadFile(fmt.Sprintf("templates/lang/%s/%s", language, path)); err == nil {
		return b, nil
	}
	return TemplatesFS.ReadFile("templates/lang/en/" + path)
}
