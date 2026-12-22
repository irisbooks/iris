package booktext

import (
	"bytes"
)

// frontmatterDelim is the fenced delimiter for YAML frontmatter blocks.
const frontmatterDelim = "---"

// utf8BOM is the byte order mark Notepad and other Windows editors put at
// the start of a UTF-8 file.
var utf8BOM = []byte("\xef\xbb\xbf")

// SplitFrontmatter splits a markdown+frontmatter file into (frontmatter YAML, body).
// Expects a leading "---\n" delimiter, a closing "---\n" delimiter, and
// everything after as body. A byte order mark before the first delimiter is
// skipped, as the YAML reader skips one at the start of a config file; the
// file's hash still covers it.
//
// Operates on canonicalized content — use Canonicalize first.
func SplitFrontmatter(content []byte) (frontmatter []byte, body []byte, err error) {
	content = bytes.TrimPrefix(content, utf8BOM)
	if !bytes.HasPrefix(content, []byte(frontmatterDelim+"\n")) {
		return nil, nil, ErrMissingFrontmatter
	}
	rest := content[len(frontmatterDelim)+1:] // skip "---\n"

	// Find the closing "\n---\n" or "\n---" at end of file. The frontmatter
	// keeps the newline that ends its last line: YAML reads a block scalar
	// there (`memo: |`) with that newline, as it does on every other line.
	closeIdx := bytes.Index(rest, []byte("\n"+frontmatterDelim+"\n"))
	if closeIdx == -1 {
		// Check for "\n---" at end of file (no body, no trailing newline after delim)
		if bytes.HasSuffix(rest, []byte("\n"+frontmatterDelim)) {
			return rest[:len(rest)-len(frontmatterDelim)], nil, nil
		}
		return nil, nil, ErrUnterminatedFrontmatter
	}

	if closeIdx == 0 {
		return nil, nil, ErrEmptyFrontmatter
	}
	frontmatter = rest[:closeIdx+1]

	body = rest[closeIdx+len("\n"+frontmatterDelim+"\n"):]
	return frontmatter, body, nil
}

// MaxJournalBytes bounds the raw input ParseJournalBytes accepts before it
// parses. The write-boundary line cap (MaxJournalLines) counts
// j.Lines *after* the YAML parse, so it does not shield the parser itself
// from an adversarial document (deeply nested maps, anchor/alias fan-out)
// dropped under journals/.
//
// MEASURED: a journal at the full 999-line cap is 45 KB when lines carry
// only an account and an amount, and 216 KB at the most verbose shape the
// format allows (long account paths, memos, a per-line JP tax block). So
// the LINE cap binds first, by roughly 5x — reaching 1 MiB would take
// ~4,900 lines, which MaxJournalLines refuses long before. This
// limit is therefore not a bound on legitimate journals; it is purely the
// guard against an adversarial document, and it stays an order of
// magnitude below the ~6 MB sync transport limit. Enforced here so every
// caller — the sync Lambda and `iris validate` both parse through this
// function — rejects oversized input identically.
const MaxJournalBytes = 1 << 20 // 1 MiB

// MaxConfigBytes bounds the raw input the config parsers accept, the
// symmetric guard to MaxJournalBytes.
//
// Journals had a pre-parse cap and the config files did not, even though both
// arrive over the same sync write path and both reach yaml.Unmarshal. The
// exposure is narrower than it looks — yaml.v3 already refuses billion-laughs
// alias fan-out and caps nesting depth, so this is resource exhaustion, not
// RCE — but "the parser is bounded" should not depend on which filename the
// bytes were delivered under.
//
// 256 KB is far above anything legitimate: the largest of these is
// chart-of-accounts.yaml, and a 1000-account chart is well under 100 KB.
const MaxConfigBytes = 256 << 10 // 256 KiB
