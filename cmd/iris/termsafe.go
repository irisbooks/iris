package main

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Text output prints strings other people chose: synced file names, journal
// payees and memos, member and book names, server messages. A control
// character in one of them is a terminal command, not text: ESC and the C1
// CSI introduce sequences that move the cursor, erase lines (hiding a row),
// set the clipboard (OSC 52) or plant a link (OSC 8). termSafe makes such a
// string inert by spelling each control character out (\x1b, \u009b) so the
// reader sees that it is there. --json output is unaffected: the JSON
// encoder already escapes control characters.

// termSafe escapes C0 control characters other than newline and tab, DEL,
// C1 control characters and invalid UTF-8 bytes. Use it for multi-line text
// whose line breaks are meant (a note body, a diff line's content).
func termSafe(s string) string { return escapeControls(s, true) }

// termSafeLine is termSafe for a value that must stay on one line (a path, a
// name, a table cell): newline and tab are escaped too, so a value cannot
// fake a following line or break column alignment.
func termSafeLine(s string) string { return escapeControls(s, false) }

func escapeControls(s string, keepLayout bool) string {
	clean := func(r rune, size int) bool {
		if r == utf8.RuneError && size == 1 {
			return false
		}
		if keepLayout && (r == '\n' || r == '\t') {
			return true
		}
		return !(r < 0x20 || (r >= 0x7f && r <= 0x9f))
	}
	i := 0
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if !clean(r, size) {
			break
		}
		i += size
	}
	if i == len(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	b.WriteString(s[:i])
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case clean(r, size):
			b.WriteString(s[i : i+size])
		case r == utf8.RuneError && size == 1, r < 0x80:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
		i += size
	}
	return b.String()
}
