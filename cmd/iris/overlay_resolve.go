package main

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/overlay"
)

// resolveBookOverlay is the one place the CLI turns a book into the
// overlay it validates and computes with: the published overlay the
// book explicitly pins from its own store, with the book's local layer
// (config/overlays/) on top when pins are selected and it is trusted. Every command
// that touches overlays goes through here so `iris validate`, `iris
// asset depreciate`, `iris overlay …` and the MCP server cannot disagree
// about which rules apply.
//
// ask is who a first-seen book layer may be offered to for trust: a person
// at a terminal. Callers that can't ask (nil: the MCP server, --json) get
// the published layer only until `iris overlay trust` records it.
func resolveBookOverlay(bookPath string, cfg book.Config, ask *env) (*overlay.Overlay, []book.Issue) {
	published, warnings := publishedOverlay(bookPath, cfg)
	// An empty selection disables prospective local behavior too. Retained
	// local definitions still resolve independently for historical replay.
	if len(cfg.SelectedPins()) == 0 {
		return published, warnings
	}
	merged, more := loadTrustedBookLayer(bookPath, published, ask)
	issues := append(warnings, more...)
	if merged != nil {
		var err error
		if merged.BookSHA == "" && len(more) > 0 {
			err = merged.ValidatePublishedSettings(cfg)
		} else {
			err = merged.ValidateSettings(cfg)
		}
		// Accounts and units a package's settings name must exist in this book.
		// A chart that can't be read leaves accounts to its own diagnostics.
		if err == nil {
			chart, chartErr := book.ParseChartFile(filepath.Join(bookPath, filepath.FromSlash(book.FileChart)))
			if chartErr != nil {
				err = merged.ValidateReferences(cfg, nil)
			} else {
				err = merged.ValidateReferences(cfg, &chart)
			}
		}
		if err != nil {
			issue := book.NewIssue("error", book.FileBook, bookmsg.OverlayConfigInvalid, map[string]any{"err": err.Error()})
			// A reference problem has its reason in each language; the plain
			// error text would carry the English one into a Japanese book.
			var reference *overlay.ReferenceError
			if errors.As(err, &reference) {
				issue.Texts = map[string]string{}
				for lang, text := range reference.Texts {
					issue.Texts[lang] = bookmsg.Format(bookmsg.OverlayConfigInvalid, map[string]any{"err": reference.Field + ": " + text}, lang)
				}
			}
			issues = append(issues, issue)
		}
	}
	return merged, issues
}

func overlayHasErrors(issues []book.Issue) bool {
	for _, issue := range issues {
		if issue.Severity == "error" {
			return true
		}
	}
	return false
}

func recipeOverlay(path string) (book.Config, *overlay.Overlay, error) {
	cfg, err := book.ParseConfigFile(filepath.Join(path, book.FileBook))
	if err != nil {
		return cfg, nil, err
	}
	ov, issues := resolveBookOverlay(path, cfg, nil)
	if overlayHasErrors(issues) {
		return cfg, nil, fmt.Errorf("recipe packages are unavailable; inspect describe_overlay diagnostics")
	}
	return cfg, ov, nil
}
