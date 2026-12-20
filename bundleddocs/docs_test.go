package bundleddocs

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestAllBundledChaptersAndSectionsReadable(t *testing.T) {
	index, err := Read(Query{})
	if err != nil || len(index.Topics) == 0 || index.Language != "en" {
		t.Fatalf("index: %+v %v", index, err)
	}
	chapters, err := fs.Glob(content, "content/*/*.md")
	manual := 0
	for _, topic := range index.Topics {
		if topic.Kind == KindManual {
			manual++
		}
	}
	if err != nil || len(chapters) != manual {
		t.Fatalf("unexpected bundled chapters: %v %v", chapters, err)
	}
	for _, path := range chapters {
		if !strings.HasPrefix(path, "content/en/") {
			t.Fatalf("non-English chapter bundled: %s", path)
		}
	}
	for _, topic := range index.Topics {
		chapter, err := Read(Query{Topic: topic.ID, Full: true})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(chapter.Markdown, "# ") || strings.Contains(chapter.Markdown, "<!--") || strings.Contains(chapter.Markdown, "https://irisbooks.jp") {
			t.Fatalf("unpublished source leaked into %s", topic.ID)
		}
		outline, err := Read(Query{Topic: topic.ID})
		if err != nil || outline.Markdown != "" || len(outline.Sections) == 0 || topic.Words != chapter.Words {
			t.Fatal("outline returned full chapter", err)
		}
		seen := map[string]bool{}
		for _, section := range outline.Sections {
			if seen[section.ID] {
				t.Fatalf("duplicate section: %s/%s", topic.ID, section.ID)
			}
			seen[section.ID] = true
			part, err := Read(Query{Topic: topic.ID, Section: section.ID})
			if err != nil || part.Markdown == "" || part.Words != section.Words || !strings.Contains(chapter.Markdown, part.Markdown) {
				t.Fatalf("missing section %s/%s: %v", topic.ID, section.ID, err)
			}
		}
	}
}

func TestSectionSelectionExcludesSiblingsAndFencedHeadings(t *testing.T) {
	text := "# Guide\n## First\nintro\n### Child\nchild\n````markdown\n```\n## Fake\n````\n~~~\n## Also fake\n~~~\n## Second\nnext\n## First\nagain\n## First-2\nlast\n"
	sections := sectionsOf(text)
	if len(sections) != 5 {
		t.Fatalf("fenced headings indexed: %+v", sections)
	}
	first := text[sections[0].start:sections[0].end]
	if !strings.Contains(first, "### Child") || strings.Contains(first, "## Second") {
		t.Fatal("incorrect section boundary", first)
	}
	seen := map[string]bool{}
	for _, section := range sections {
		if seen[section.ID] {
			t.Fatal("colliding ID", section.ID)
		}
		seen[section.ID] = true
	}
	part, err := Read(Query{Topic: "cli-reference", Section: "iris-sync"})
	if err != nil || !strings.HasPrefix(part.Markdown, "### iris sync") || strings.Contains(part.Markdown, "### iris yearend") {
		t.Fatalf("unrelated command returned: %v", err)
	}
}

func TestInvalidSelectorsDoNotFallBackToFullManual(t *testing.T) {
	for _, query := range []Query{{Topic: "../private"}, {Section: "iris-sync"}, {Full: true}, {Topic: "cli-reference", Full: true, Outline: true}, {Topic: "cli-reference", Full: true, Section: "iris-sync"}, {Topic: "cli-reference", Section: "missing"}, {Topic: "cli-reference", Section: "iris-sync", Outline: true}} {
		result, err := Read(query)
		if err == nil || result.Markdown != "" {
			t.Fatalf("invalid selector returned docs: %+v %v", query, err)
		}
	}
}

func TestOfflineReferencesResolveAndMCPWorkflowsAreFocused(t *testing.T) {
	index, _ := Read(Query{})
	links := regexp.MustCompile("`iris docs ([a-z0-9/-]+)(?: --section ([a-z0-9-]+))?`")
	for _, topic := range index.Topics {
		chapter, err := Read(Query{Topic: topic.ID, Full: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, link := range links.FindAllStringSubmatch(chapter.Markdown, -1) {
			if _, err := Read(Query{Topic: link[1], Section: link[2]}); err != nil {
				t.Errorf("%s: offline reference %s: %v", topic.ID, link[0], err)
			}
		}
	}
	outline, _ := Read(Query{Topic: "cli-reference"})
	focused := 0
	for _, section := range outline.Sections {
		if section.Level == 4 {
			focused++
			if section.Words > 350 {
				t.Errorf("MCP workflow %s grew to %d words", section.ID, section.Words)
			}
		}
	}
	if focused < 6 {
		t.Fatal("MCP workflows are not independently selectable")
	}
}

func TestBundleMatchesCanonicalManual(t *testing.T) {
	if _, err := os.Stat(filepath.Join("..", "..", "..", "manual", "_index.yaml")); os.IsNotExist(err) {
		t.Skip("canonical sources live outside the standalone iris module")
	}
	cmd := exec.Command("go", "run", "generate.go", "-check")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("stale bundle: %v\n%s", err, output)
	}
}
