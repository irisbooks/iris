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

// ParseError is a file that couldn't be read as what its place in the book
// says it is. Path is the file as the caller named it.
type ParseError struct {
	Path string
	Err  error
}

func (e *ParseError) Error() string { return e.Path + ": " + e.Err.Error() }
func (e *ParseError) Unwrap() error { return e.Err }

// PathlessMessage is err's text without the file it is about, for a message
// shown beside that file's path. Only the outermost ParseError names it: one
// further in may be about another file.
func PathlessMessage(err error) string {
	if parse, ok := err.(*ParseError); ok {
		return parse.Err.Error()
	}
	return err.Error()
}
