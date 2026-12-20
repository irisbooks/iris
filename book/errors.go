package book

import "errors"

// Sentinel errors used by book parsing and validation.
var (
	errInvalidDate             = errors.New("book: date must be YYYY-MM-DD")
	ErrMissingFrontmatter      = errors.New("book: file missing YAML frontmatter delimiters")
	ErrUnterminatedFrontmatter = errors.New("book: frontmatter block not closed")
	ErrEmptyFrontmatter        = errors.New("book: empty frontmatter")
	ErrJournalTooLarge         = errors.New("book: journal exceeds maximum size")
	ErrConfigTooLarge          = errors.New("book: config file exceeds maximum size")
)
