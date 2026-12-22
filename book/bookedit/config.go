// Package bookedit changes the records in a book's files in place, keeping
// comments, unknown keys, other views and Markdown. Every edit goes through
// booktext.Document's Rewrite or SetScalars, which read what they wrote back
// before returning it.
package bookedit

import (
	"fmt"
	"slices"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
)

// NextYearConfig renders the next fiscal year's config/book.yaml from this
// book's bytes, for the book `iris yearend` copies out: book_id,
// fiscal_year and created_at are replaced, and everything else — comments,
// key order, jurisdiction blocks such as consumption_tax — is kept, so the
// new book starts with the settings the owner already chose and can change
// them for the new year without touching the old one.
//
// A key the source lacks is inserted — book_id after schema_version,
// fiscal_year after fiscal_start_month, created_at at the end.
func NextYearConfig(body []byte, bookID string, fiscalYear int, createdAt time.Time) ([]byte, error) {
	return setConfigScalars(body,
		booktext.Scalar{Key: "book_id", Text: booktext.QuoteText(bookID), After: "schema_version"},
		booktext.Scalar{Key: "fiscal_year", Text: fmt.Sprint(fiscalYear), After: "fiscal_start_month"},
		booktext.Scalar{Key: "created_at", Text: `"` + createdAt.UTC().Format(time.RFC3339) + `"`},
	)
}

// WithBookID sets the top-level book_id in book.yaml's text, after
// schema_version when the file has none.
func WithBookID(body []byte, id string) ([]byte, error) {
	return setConfigScalars(body, booktext.Scalar{Key: "book_id", Text: booktext.QuoteText(id), After: "schema_version"})
}

func setConfigScalars(body []byte, sets ...booktext.Scalar) ([]byte, error) {
	doc, err := booktext.ParseDocument(book.FileBook, body)
	if err != nil {
		return nil, err
	}
	next, err := doc.SetScalars(sets...)
	if err != nil {
		return nil, err
	}
	return next.Bytes(), nil
}

// WithOpeningInventory changes one root field while preserving other YAML
// values/comments. Cost state travels with the new book, not a hidden cache.
// The entries are written in the decimal form at the book's own scales.
func WithOpeningInventory(body []byte, opening []book.InventoryOpening) ([]byte, error) {
	cfg, err := book.ParseConfigBytes(body)
	if err != nil {
		return nil, err
	}
	value, err := book.OpeningInventoryNode(opening, cfg.Scale, cfg.UnitTable())
	if err != nil {
		return nil, err
	}
	return rewriteConfig(body, func(r *booktext.Revision) error {
		if len(opening) > 0 || booktext.MappingValue(r.Root, "opening_inventory") != nil {
			r.Set("opening_inventory", value)
		}
		return nil
	})
}

// WithPackages selects the packages pins name, as the overlays list, sorted.
func WithPackages(body []byte, pins []string) ([]byte, error) {
	return rewriteConfig(body, func(r *booktext.Revision) error {
		r.Set("overlays", booktext.StringListNode(slices.Sorted(slices.Values(pins))))
		r.Remove("overlay")
		return nil
	})
}

// WithPackage selects one package under the overlay key, as a book that names
// its package there keeps doing.
func WithPackage(body []byte, pin string) ([]byte, error) {
	return rewriteConfig(body, func(r *booktext.Revision) error {
		r.Set("overlay", booktext.StringNode(pin))
		return nil
	})
}

func rewriteConfig(body []byte, edit func(*booktext.Revision) error) ([]byte, error) {
	doc, err := booktext.ParseDocument(book.FileBook, body)
	if err != nil {
		return nil, err
	}
	next, err := doc.Rewrite(edit)
	if err != nil {
		return nil, err
	}
	return next.Bytes(), nil
}
