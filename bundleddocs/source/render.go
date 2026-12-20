// Package source prepares the canonical manual for agent reference: the
// offline `iris docs` bundle and the online /llms-full.txt feed.
package source

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

var (
	humanOnly    = regexp.MustCompile(`(?s)<!-- human-only:start -->.*?<!-- human-only:end -->`)
	comments     = regexp.MustCompile(`(?s)<!--.*?-->`)
	blankLines   = regexp.MustCompile(`\n{3,}`)
	hosts        = regexp.MustCompile(`https://[[:alnum:].-]+`)
	chapterLinks = regexp.MustCompile(`\[([^\]\n]+)\]\(([a-z0-9-]+)\.md(?:#([^\s)]+))?\)`)
	// overlayLinks point at the packages' own docs in the overlays
	// repository, where region rules live: `overlay:` (its README, the
	// catalog), `overlay:<id>`, `overlay:region/<cc>` (see OverlayURL).
	overlayLinks = regexp.MustCompile(`\[([^\]\n]+)\]\(overlay:((?:region/[a-z]{2})|[a-z0-9-]+)?\)`)
	// A complete audience marker, or the start of a malformed one.
	audienceMarkers = regexp.MustCompile(`<!-- (?:human-only|agent-only):(?:start|end) -->|<!-- (?:human-only|agent-only):`)
)

// Render keeps human navigation online and turns chapter links into offline
// selectors. The input remains the shared source for the human manual.
func Render(text, productionOrigin string) (string, error) {
	text, err := prepare(text, productionOrigin)
	if err != nil {
		return "", err
	}
	text = chapterLinks.ReplaceAllStringFunc(text, func(link string) string {
		parts := chapterLinks.FindStringSubmatch(link)
		command := "iris docs " + parts[2]
		if parts[3] != "" {
			command += " --section " + SectionID(parts[3])
		}
		return parts[1] + " (`" + command + "`)"
	})
	text = overlayLinks.ReplaceAllStringFunc(text, func(link string) string {
		parts := overlayLinks.FindStringSubmatch(link)
		out := "[" + parts[1] + "](" + OverlayURL("en", parts[2]) + ")"
		if parts[2] == "" {
			out += " (offline: `iris docs " + PackageListTopic + "`)"
		}
		return out
	})
	return finish(text), nil
}

// PackageListTopic is the `iris docs` topic listing the packages in the
// package index the executable embeds.
const PackageListTopic = "package-list"

// RenderWeb is Render for the online feed: the same text, with chapter links
// pointing at the published English pages instead of `iris docs` selectors.
func RenderWeb(text, productionOrigin string) (string, error) {
	text, err := prepare(text, productionOrigin)
	if err != nil {
		return "", err
	}
	text = chapterLinks.ReplaceAllStringFunc(text, func(link string) string {
		parts := chapterLinks.FindStringSubmatch(link)
		url := PageURL(productionOrigin, parts[2])
		if parts[3] != "" {
			url += "#" + parts[3]
		}
		return "[" + parts[1] + "](" + url + ")"
	})
	text = overlayLinks.ReplaceAllStringFunc(text, func(link string) string {
		parts := overlayLinks.FindStringSubmatch(link)
		return "[" + parts[1] + "](" + OverlayURL("en", parts[2]) + ")"
	})
	return finish(text), nil
}

// OverlayRepo is the overlays repository's main branch, where every package
// and region guide documents itself.
const OverlayRepo = "https://github.com/irisbooks/overlays/blob/main/"

// regionalID matches a regional package ID. The repository keeps common
// packages at <id>/ and a region's at <CC>/<id>/, and requires a regional ID
// to start with the region's lowercase code and a hyphen (its CONTRIBUTING,
// "Find the file to change").
var regionalID = regexp.MustCompile(`^([a-z]{2})-`)

// PackageRegion is the region code (JP) of a regional package ID, "" for a
// common package.
func PackageRegion(id string) string {
	if m := regionalID.FindStringSubmatch(id); m != nil {
		return strings.ToUpper(m[1])
	}
	return ""
}

// OverlayURL is the README in the overlays repository for an `overlay:` link
// target: "" for the repository's own (the catalog), "<id>" for a package,
// "region/<cc>" for a region guide. Japanese ("ja") reads README.ja.md. The
// site (astro.config.mjs, src/lib/overlay-docs.mjs) and the docs mirror
// (scripts/publish-docs.sh) resolve the same targets the same way.
func OverlayURL(lang, target string) string {
	readme := "README.md"
	if lang == "ja" {
		readme = "README.ja.md"
	}
	if cc, ok := strings.CutPrefix(target, "region/"); ok {
		return OverlayRepo + strings.ToUpper(cc) + "/" + readme
	}
	if cc := PackageRegion(target); cc != "" {
		return OverlayRepo + cc + "/" + target + "/" + readme
	}
	if target != "" {
		return OverlayRepo + target + "/" + readme
	}
	return OverlayRepo + readme
}

// PageURL is the published English page for a manual slug.
func PageURL(productionOrigin, slug string) string {
	if slug == "index" {
		return productionOrigin + "/docs/en/"
	}
	return productionOrigin + "/docs/en/" + slug + "/"
}

// prepare drops human-only blocks and maintainer comments. Agent-only blocks
// are for agents, so only their markers (comments themselves) go.
func prepare(text, productionOrigin string) (string, error) {
	if err := checkBlocks(text, "human-only"); err != nil {
		return "", err
	}
	if err := checkBlocks(text, "agent-only"); err != nil {
		return "", err
	}
	text = humanOnly.ReplaceAllString(text, "")
	text = comments.ReplaceAllString(text, "")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = hosts.ReplaceAllStringFunc(text, func(host string) string {
		if strings.TrimRight(host, ".") == "https://irisbooks.jp" {
			return productionOrigin + strings.TrimPrefix(host, "https://irisbooks.jp")
		}
		return host
	})
	return text, nil
}

func finish(text string) string {
	return strings.TrimSpace(blankLines.ReplaceAllString(text, "\n\n")) + "\n"
}

// checkBlocks refuses unbalanced, nested or interleaved audience markers,
// which would silently publish or drop the wrong text.
func checkBlocks(text, kind string) error {
	start, end := "<!-- "+kind+":start -->", "<!-- "+kind+":end -->"
	open := false
	for _, marker := range audienceMarkers.FindAllString(text, -1) {
		switch marker {
		case start:
			if open {
				return fmt.Errorf("nested %s marker", kind)
			}
			open = true
		case end:
			if !open {
				return fmt.Errorf("unmatched %s marker", kind)
			}
			open = false
		case "<!-- " + kind + ":":
			return fmt.Errorf("unmatched %s marker", kind)
		default:
			if !strings.HasSuffix(marker, " -->") {
				continue // the other kind's malformed marker; its own check reports it
			}
			if open {
				return fmt.Errorf("%s block contains %s", kind, marker)
			}
		}
	}
	if open {
		return fmt.Errorf("unmatched %s marker", kind)
	}
	return nil
}

// SectionID is shared by offline link rewriting and runtime heading lookup.
// Web anchors may contain adjacent hyphens or underscores that the offline
// heading index normalizes; both paths must select the same section.
func SectionID(title string) string {
	var out strings.Builder
	separator := false
	for _, r := range strings.ToLower(title) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			if separator && out.Len() > 0 {
				out.WriteByte('-')
			}
			out.WriteRune(r)
			separator = false
		} else if unicode.IsSpace(r) || r == '-' || r == '_' {
			separator = true
		}
	}
	if out.Len() == 0 {
		return "section"
	}
	return out.String()
}
