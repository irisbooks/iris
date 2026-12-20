// Package bundleddocs provides the manual shipped with this executable,
// plus the list of packages in its embedded package index as a separate,
// marked topic (see overlay.go). It never reads a book, downloads content,
// or writes a local cache.
package bundleddocs

import (
	"embed"
	"fmt"
	"slices"
	"strings"

	"github.com/irisbooks/iris/bundleddocs/source"

	"gopkg.in/yaml.v3"
)

//go:generate go run generate.go

//go:embed content/index.yaml content/en/*.md
var content embed.FS

type Query struct {
	Topic   string
	Section string
	Outline bool
	Full    bool
}

type Topic struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Kind is "manual" for the core manual (region-agnostic) or "overlay"
	// for the package list.
	Kind  string `json:"kind"`
	Words int    `json:"words"`
}

type Section struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Level int    `json:"level"`
	Words int    `json:"words"`
	start int
	end   int
}

type Result struct {
	Language string    `json:"language"`
	Topics   []Topic   `json:"topics,omitempty"`
	Topic    string    `json:"topic,omitempty"`
	Title    string    `json:"title,omitempty"`
	Kind     string    `json:"kind,omitempty"`
	Words    int       `json:"words,omitzero"`
	Sections []Section `json:"sections,omitempty"`
	Section  string    `json:"section,omitempty"`
	Markdown string    `json:"markdown,omitempty"`
}

// Outline and SectionText share the manual's heading selectors with package
// guides. Fenced examples never become selectable headings.
func Outline(text string) []Section { return sectionsOf(text) }
func SectionText(text, id string) (string, error) {
	for _, section := range sectionsOf(text) {
		if section.ID == id {
			return text[section.start:section.end], nil
		}
	}
	return "", fmt.Errorf("unknown section %q", id)
}

// Read defaults to an index or outline. Full chapters require explicit opt-in.
// Topic and section IDs come from the index/outline, never filesystem paths.
func Read(q Query) (Result, error) {
	out := Result{Language: "en"}
	if q.Full && (q.Outline || q.Section != "") || q.Outline && q.Section != "" {
		return out, fmt.Errorf("choose an outline, a section or full chapter, not multiple modes")
	}
	if q.Topic == "" && q.Full {
		return out, fmt.Errorf("a full chapter requires a topic")
	}
	if q.Topic == "" && q.Section != "" {
		return out, fmt.Errorf("a section requires a topic")
	}
	topics, texts, packages, err := catalog()
	if err != nil {
		return out, err
	}
	if q.Topic == "" {
		out.Topics = topics
		return out, nil
	}
	i := slices.IndexFunc(topics, func(t Topic) bool { return t.ID == q.Topic })
	if i < 0 {
		var ids []string
		for _, topic := range topics {
			ids = append(ids, topic.ID)
		}
		// Package and region docs live in the overlays repository. A package
		// ID, or a topic ID shaped overlay/<id> or region/<cc> (in older
		// skills and notes), gets the address instead of a spelling guess.
		if target, shaped := packageDocsTarget(q.Topic); shaped || slices.Contains(packages, target) {
			if !listed(target, packages) {
				return out, fmt.Errorf("package docs are not bundled, and %q names nothing in this iris's package index (iris docs %s); the complete and latest list is at %s. A book whose region has no packages gets the universal checks only", q.Topic, PackageListTopic, source.OverlayURL("en", ""))
			}
			return out, fmt.Errorf("package docs are not bundled: %q is documented at %s; iris docs %s lists the packages in this iris's package index, and in a book iris overlay guide reads the guides of the versions it pins", q.Topic, source.OverlayURL("en", target), PackageListTopic)
		}
		return out, fmt.Errorf("unknown docs topic %q%s; run iris docs to list topics", q.Topic, suggest(q.Topic, ids))
	}
	selected := topics[i]
	out.Topic, out.Title, out.Kind = selected.ID, selected.Title, selected.Kind
	text := texts[i]
	out.Words = len(strings.Fields(text))
	sections := sectionsOf(text)
	if q.Section != "" {
		for _, section := range sections {
			if section.ID == q.Section {
				out.Section = section.ID
				out.Words = section.Words
				out.Markdown = text[section.start:section.end]
				return out, nil
			}
		}
		var ids []string
		for _, section := range sections {
			ids = append(ids, section.ID)
		}
		return out, fmt.Errorf("unknown section %q%s; run iris docs %s for the outline", q.Section, suggest(q.Section, ids), q.Topic)
	}
	if !q.Full {
		out.Sections = sections
		return out, nil
	}
	out.Markdown = text
	return out, nil
}

// catalog lists every topic in reading order — the manual's chapters,
// then the package list — with each topic's Markdown at the same index,
// and the package IDs the list names. Topic IDs select from this list;
// they are never paths.
func catalog() ([]Topic, []string, []string, error) {
	var index struct {
		Pages []struct {
			Slug string `yaml:"slug"`
			EN   string `yaml:"title_en"`
		} `yaml:"pages"`
	}
	raw, err := content.ReadFile("content/index.yaml")
	if err != nil {
		return nil, nil, nil, err
	}
	if err := yaml.Unmarshal(raw, &index); err != nil {
		return nil, nil, nil, err
	}
	var topics []Topic
	var texts []string
	for _, page := range index.Pages {
		body, err := content.ReadFile("content/en/" + page.Slug + ".md")
		if err != nil {
			return nil, nil, nil, err
		}
		topics = append(topics, Topic{ID: page.Slug, Title: page.EN, Kind: KindManual, Words: len(strings.Fields(string(body)))})
		texts = append(texts, string(body))
	}
	docs, packages, err := overlayDocs()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("package list: %w", err)
	}
	for _, doc := range docs {
		topics = append(topics, doc.topic)
		texts = append(texts, doc.markdown)
	}
	return topics, texts, packages, nil
}

// packageDocsTarget is the `overlay:` target ("<id>" or "region/<cc>") a
// topic names, and whether it is shaped overlay/<id> or region/<cc>; any
// other topic is returned as a candidate package ID.
func packageDocsTarget(topic string) (string, bool) {
	if id, ok := strings.CutPrefix(topic, "overlay/"); ok && id != "" && !strings.Contains(id, "/") {
		return id, true
	}
	if cc, ok := strings.CutPrefix(topic, "region/"); ok && len(cc) == 2 {
		return "region/" + strings.ToLower(cc), true
	}
	return topic, false
}

// listed reports whether an `overlay:` target names a package the index
// lists, or a region one of them is for.
func listed(target string, packages []string) bool {
	if cc, ok := strings.CutPrefix(target, "region/"); ok {
		return slices.ContainsFunc(packages, func(id string) bool { return strings.HasPrefix(id, cc+"-") })
	}
	return slices.Contains(packages, target)
}

// suggest names up to three IDs the unknown one was probably after, best
// first: the command of that name ("sync" → "iris-sync"), IDs it prefixes,
// IDs containing it as whole dash-separated words, then near-misses by
// spelling ("cli-refrence" → "cli-reference"). "" when none match.
func suggest(unknown string, ids []string) string {
	var hits []string
	for _, match := range []func(string) bool{
		func(id string) bool { return id == "iris-"+unknown },
		func(id string) bool { return strings.HasPrefix(id, unknown) },
		func(id string) bool { return strings.Contains("-"+id+"-", "-"+unknown+"-") },
	} {
		for _, id := range ids {
			if len(hits) < 3 && match(id) && !slices.Contains(hits, id) {
				hits = append(hits, id)
			}
		}
	}
	// A typo: at most two edits, and few enough that a short ID is not
	// "near" every other short ID.
	type near struct {
		id   string
		dist int
	}
	var typos []near
	for _, id := range ids {
		if d := editDistance(unknown, id); d <= 2 && d*3 <= len(unknown) && !slices.Contains(hits, id) {
			typos = append(typos, near{id, d})
		}
	}
	slices.SortStableFunc(typos, func(a, b near) int { return a.dist - b.dist })
	for _, n := range typos {
		if len(hits) < 3 {
			hits = append(hits, n.id)
		}
	}
	if len(hits) == 0 {
		return ""
	}
	return " (did you mean " + strings.Join(hits, ", ") + "?)"
}

// editDistance is the Levenshtein distance between two IDs (ASCII).
func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// ATX headings inside fenced examples are data, not sections. A section ends
// at the next sibling/ancestor heading and includes its nested subsections.
func sectionsOf(text string) []Section {
	var headings []Section
	ids := map[string]bool{}
	fence := byte(0)
	width := 0
	offset := 0
	for _, line := range strings.SplitAfter(text, "\n") {
		trimmed := strings.TrimLeft(line, " ")
		if len(line)-len(trimmed) <= 3 {
			if len(trimmed) > 0 && (trimmed[0] == '`' || trimmed[0] == '~') {
				n := 0
				for n < len(trimmed) && trimmed[n] == trimmed[0] {
					n++
				}
				if n >= 3 {
					if fence == 0 {
						fence, width = trimmed[0], n
					} else if trimmed[0] == fence && n >= width && strings.TrimSpace(trimmed[n:]) == "" {
						fence, width = 0, 0
					}
					offset += len(line)
					continue
				}
			}
			if fence == 0 {
				n := 0
				for n < len(trimmed) && trimmed[n] == '#' {
					n++
				}
				if n >= 1 && n <= 6 && (n == len(trimmed) || trimmed[n] == ' ' || trimmed[n] == '\t' || trimmed[n] == '\n') {
					title := strings.TrimSpace(trimmed[n:])
					// Optional closing hashes are part of Markdown syntax.
					withoutHashes := strings.TrimRight(title, "#")
					if len(withoutHashes) < len(title) && (withoutHashes == "" || strings.HasSuffix(withoutHashes, " ") || strings.HasSuffix(withoutHashes, "\t")) {
						title = strings.TrimSpace(withoutHashes)
					}
					base := source.SectionID(title)
					id := base
					for n := 2; ids[id]; n++ {
						id = fmt.Sprintf("%s-%d", base, n)
					}
					ids[id] = true
					headings = append(headings, Section{ID: id, Title: title, Level: n, start: offset, end: len(text)})
				}
			}
		}
		offset += len(line)
	}
	out := []Section{}
	for i, heading := range headings {
		if heading.Level == 1 {
			continue
		}
		for _, next := range headings[i+1:] {
			if next.Level <= heading.Level {
				heading.end = next.start
				break
			}
		}
		heading.Words = len(strings.Fields(text[heading.start:heading.end]))
		out = append(out, heading)
	}
	return out
}
