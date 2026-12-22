package validate

import (
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/book/booktext"
)

// validateFiling parses a filings/*.md record and checks its shape: a
// recipe id, a complete source (overlay + recipe) and at least one
// figure. Whether the figures still follow from the ledger is the
// overlay's replay, which needs the journals — the CLI runs it; the
// server stores the result without replaying Overlay definitions.
func validateFiling(path string, body []byte) (*ParsedPayload, error) {
	if !strings.HasSuffix(path, ".md") {
		return nil, &Error{Path: path, Issues: []Issue{MsgError("path", "FILING_EXTENSION", bookmsg.FilingExtension, nil)}}
	}
	if len(body) == 0 {
		return nil, &Error{Path: path, Issues: []Issue{MsgError("body", "", bookmsg.BodyEmptyFiling, nil)}}
	}
	f, err := book.ParseFilingBytes(path, body)
	if err != nil {
		return nil, &Error{Path: path, Issues: []Issue{{Field: "yaml", Message: booktext.PathlessMessage(err)}}}
	}
	var issues []Issue
	if strings.TrimSpace(f.Filing) == "" {
		issues = append(issues, MsgError("frontmatter.filing", "PARSE_ERROR", bookmsg.FieldRequired, nil))
	}
	if strings.TrimSpace(f.Source.Overlay) == "" || strings.TrimSpace(f.Source.Recipe) == "" {
		issues = append(issues, MsgError("frontmatter.source", "PARSE_ERROR", bookmsg.FilingSourceIncomplete, nil))
	}
	if len(f.Figures) == 0 {
		issues = append(issues, MsgError("frontmatter.figures", "PARSE_ERROR", bookmsg.FilingFiguresEmpty, nil))
	}
	if len(issues) > 0 {
		return nil, &Error{Path: path, Issues: issues}
	}
	return &ParsedPayload{Kind: KindFiling, Path: path, Size: len(body), Filing: &f}, nil
}

// validateOverlayFile admits bounded YAML definitions and Markdown guides.
// Compilation of the complete layer is a local-client operation.
func validateOverlayFile(path string, body []byte, contentType string) (*ParsedPayload, error) {
	guide := strings.HasPrefix(path, book.DirOverlays+"/guides/") && strings.HasSuffix(path, ".md") && !strings.Contains(strings.TrimPrefix(path, book.DirOverlays+"/guides/"), "/")
	if !strings.HasSuffix(path, ".yaml") && !guide {
		return nil, &Error{Path: path, Issues: []Issue{MsgError("path", "OVERLAY_EXTENSION", bookmsg.OverlayExtension, nil)}}
	}
	if len(body) > maxOverlayFileBytes {
		return nil, &Error{Path: path, Issues: []Issue{MsgError("body", "OVERLAY_INVALID", bookmsg.OverlayFileTooLarge,
			map[string]any{"max": maxOverlayFileBytes})}}
	}
	if guide {
		return &ParsedPayload{Kind: KindOpaque, Path: path, Size: len(body), ContentType: contentType}, nil
	}
	var top map[string]any
	if err := yaml.Unmarshal(body, &top); err != nil {
		return nil, &Error{Path: path, Issues: []Issue{{Field: "yaml", Message: err.Error(), Class: "OVERLAY_INVALID"}}}
	}
	return &ParsedPayload{Kind: KindOverlay, Path: path, Size: len(body), ContentType: contentType, Body: body}, nil
}

// maxOverlayFileBytes mirrors the book-layer cap in package overlay.
const maxOverlayFileBytes = 64 * 1024
