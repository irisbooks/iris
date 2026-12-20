package overlay

import (
	"regexp"
	"strings"
)

var (
	readmeLink     = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	readmeEmphasis = regexp.MustCompile("\\*\\*|__|`")
)

// ReadmeHead takes a package README's heading and first paragraph as plain
// text: what the Packages screen and the package index show as its title and
// summary. The language switch under the heading is a line of links, not a
// paragraph.
func ReadmeHead(readme string) (title, summary string) {
	var paragraph []string
	for _, line := range strings.Split(readme, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case title == "" && strings.HasPrefix(line, "# "):
			title = readmePlain(strings.TrimPrefix(line, "# "))
		case title == "":
		case line == "":
			if len(paragraph) > 0 {
				return title, strings.Join(paragraph, " ")
			}
		case strings.HasPrefix(line, "#"), strings.HasPrefix(line, "```"):
			if len(paragraph) > 0 {
				return title, strings.Join(paragraph, " ")
			}
		case strings.Contains(line, "README"):
		default:
			paragraph = append(paragraph, readmePlain(line))
		}
	}
	return title, strings.Join(paragraph, " ")
}

func readmePlain(s string) string {
	return strings.TrimSpace(readmeEmphasis.ReplaceAllString(readmeLink.ReplaceAllString(s, "$1"), ""))
}
