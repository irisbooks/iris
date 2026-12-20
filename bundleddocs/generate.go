//go:build ignore

// Run from this directory: go run generate.go [-check].
// The committed bundle lets ordinary go builds work without the monorepo manual.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/irisbooks/iris/bundleddocs/source"
	"github.com/irisbooks/iris/internal/cliauth"
	"gopkg.in/yaml.v3"
)

func main() {
	check := flag.Bool("check", false, "Refuse a stale bundle instead of writing it")
	flag.Parse()
	if err := generate(*check); err != nil {
		fmt.Fprintln(os.Stderr, "bundled docs:", err)
		os.Exit(1)
	}
}

// feedPath is relative to this directory, like the manual root.
var feedPath = filepath.Join("..", "..", "site", "src", "generated", "llms-full.md")

const feedHeader = `# IrisBooks manual for AI assistants

The complete English IrisBooks manual in one file, generated from the pages at
https://irisbooks.io/docs/en/. Each chapter names its page. The installed
` + "`iris docs`" + ` command serves the same text for the running version one section
at a time; prefer it to loading this whole file.
`

func generate(check bool) error {
	root := filepath.Join("..", "..", "manual")
	manifest, err := os.ReadFile(filepath.Join(root, "_index.yaml"))
	if err != nil {
		return err
	}
	var index struct {
		Pages []struct {
			Slug    string `yaml:"slug"`
			TitleEN string `yaml:"title_en"`
		} `yaml:"pages"`
	}
	if err := yaml.Unmarshal(manifest, &index); err != nil {
		return err
	}
	if len(index.Pages) == 0 {
		return fmt.Errorf("manual manifest has no pages")
	}
	seen := map[string]bool{}
	slugPattern := regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	for _, page := range index.Pages {
		if !slugPattern.MatchString(page.Slug) || seen[page.Slug] || page.TitleEN == "" {
			return fmt.Errorf("invalid or duplicate manual page %q", page.Slug)
		}
		seen[page.Slug] = true
	}
	manifest, err = yaml.Marshal(index)
	if err != nil {
		return err
	}
	expected := map[string][]byte{"content/index.yaml": manifest}
	// The bundle is an English reference for LLMs. Translations remain online.
	// The site serves the same chapters as one file at /llms-full.txt (and the
	// releases mirror as docs/llm.md), linking chapters to the published pages.
	var feed bytes.Buffer
	feed.WriteString(feedHeader)
	for _, page := range index.Pages {
		body, err := os.ReadFile(filepath.Join(root, "en", page.Slug+".md"))
		if err != nil {
			return err
		}
		rendered, err := source.Render(string(body), cliauth.DefaultAppBase)
		if err != nil {
			return fmt.Errorf("%s: %w", page.Slug, err)
		}
		expected[filepath.Join("content", "en", page.Slug+".md")] = []byte(rendered)
		web, err := source.RenderWeb(string(body), cliauth.DefaultAppBase)
		if err != nil {
			return fmt.Errorf("%s: %w", page.Slug, err)
		}
		title, rest, _ := bytes.Cut([]byte(web), []byte("\n"))
		fmt.Fprintf(&feed, "\n%s\n\nPage: %s\n%s", title, source.PageURL(cliauth.DefaultAppBase, page.Slug), rest)
	}
	expected[feedPath] = feed.Bytes()
	if err := filepath.WalkDir("content", func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && expected[path] == nil {
			if check {
				return fmt.Errorf("unexpected %s; run go generate ./bundleddocs", path)
			}
			return os.Remove(path)
		}
		return nil
	}); err != nil {
		return err
	}
	for path, body := range expected {
		old, err := os.ReadFile(path)
		if err == nil && bytes.Equal(old, body) {
			continue
		}
		if check {
			return fmt.Errorf("%s is stale; run go generate ./bundleddocs from iris/", path)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, body, 0o644); err != nil {
			return err
		}
	}
	mode := "generated"
	if check {
		mode = "verified"
	}
	fmt.Printf("bundled docs: %s %d English chapters\n", mode, len(index.Pages))
	return nil
}
