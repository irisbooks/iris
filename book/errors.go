package book

import "errors"

// Sentinel errors used by book parsing and validation.
var (
	errInvalidDate     = errors.New("book: date must be YYYY-MM-DD")
	ErrJournalTooLarge = errors.New("book: journal exceeds maximum size")
	ErrConfigTooLarge  = errors.New("book: config file exceeds maximum size")
)
