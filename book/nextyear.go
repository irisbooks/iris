package book

import (
	"fmt"
	"time"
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
	return setTopLevelScalars(body,
		topLevelScalar{key: "book_id", text: yamlQuoteIfNeeded(bookID), after: "schema_version"},
		topLevelScalar{key: "fiscal_year", text: fmt.Sprint(fiscalYear), after: "fiscal_start_month"},
		topLevelScalar{key: "created_at", text: `"` + createdAt.UTC().Format(time.RFC3339) + `"`},
	)
}
