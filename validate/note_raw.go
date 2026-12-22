package validate

import (
	"strings"
	"unicode/utf8"

	"github.com/irisbooks/iris/book/bookmsg"
)

// maxRawFileSize caps a single raw/ upload. Matches the S3 API practical
// limit for non-multipart PUTs and the DSQL sync-path assumption that
// file bodies round-trip through Lambda's 6MB request limit.
const maxRawFileSize = 10 * 1024 * 1024

// validateNote handles notes/**. Notes are coordination markdown —
// todos, decisions, workflow notes. Frontmatter is advisory; plenty of
// notes have no frontmatter at all. We only enforce basic sanity:
// UTF-8, reasonable size, and (for .md) valid frontmatter when present.
func validateNote(path string, body []byte) (*ParsedPayload, error) {
	// Note files must end in .md — same rationale as journals/assets: the
	// sync walker (book.IsSyncable) only enumerates notes/**/*.md, so a
	// non-.md note accepted here would be a server-only ghost. Reject at
	// the write boundary so both definitions agree.
	if !strings.HasSuffix(path, ".md") {
		return nil, &Error{
			Path:   path,
			Issues: []Issue{MsgError("path", "NOTE_EXTENSION", bookmsg.NoteExtension, nil)},
		}
	}

	if len(body) > maxRawFileSize {
		return nil, &Error{
			Path:   path,
			Issues: []Issue{MsgError("body", "", bookmsg.NoteTooLarge, nil)},
		}
	}
	// Allow empty notes — the UI may create them placeholder-first.
	if len(body) > 0 && !utf8.Valid(body) {
		return nil, &Error{
			Path:   path,
			Issues: []Issue{MsgError("body", "", bookmsg.NoteNotUTF8, nil)},
		}
	}

	// Optional frontmatter check: if the file begins with "---\n" we
	// require a closing delimiter so future consumers aren't tripped up
	// by half-written frontmatter.
	if len(body) >= 4 && strings.HasPrefix(string(body[:4]), "---\n") {
		rest := body[4:]
		if !strings.Contains(string(rest), "\n---") {
			return nil, &Error{
				Path:   path,
				Issues: []Issue{MsgError("frontmatter", "", bookmsg.FrontmatterUnterminated, nil)},
			}
		}
	}

	return &ParsedPayload{Kind: KindNote, Path: path, Size: len(body)}, nil
}

// validateRaw handles raw/** — user source documents. Arbitrary bytes
// allowed (PDFs, CSVs, images). Oversized uploads are still rejected
// because they bust Lambda's 6 MB request budget; empty uploads are
// accepted with an EMPTY_RAW warning so a half-finished upload syncs and
// the user can clean it up later.
func validateRaw(path string, body []byte, contentType string) (*ParsedPayload, error) {
	if len(body) > maxRawFileSize {
		return nil, &Error{
			Path:   path,
			Issues: []Issue{MsgError("body", "", bookmsg.RawTooLarge, nil)},
		}
	}
	pp := &ParsedPayload{
		Kind:        KindRaw,
		Path:        path,
		Size:        len(body),
		ContentType: contentType,
	}
	if len(body) == 0 {
		pp.Warnings = append(pp.Warnings, MsgWarning(
			"body", "EMPTY_RAW", bookmsg.EmptyRaw, nil,
		))
	}
	return pp, nil
}
