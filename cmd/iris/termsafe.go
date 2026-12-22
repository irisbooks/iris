package main

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"unicode/utf8"
)

// Text output prints strings other people chose: synced file names, journal
// payees and memos, member and book names, server messages. A control
// character in one of them is a terminal command, not text: ESC and the C1
// CSI introduce sequences that move the cursor, erase lines (hiding a row),
// set the clipboard (OSC 52) or plant a link (OSC 8). termSafe makes such a
// string inert by spelling each control character out (\x1b, \u009b) so the
// reader sees that it is there.
//
// realMain puts an inertWriter under everything a command prints, so no
// command has to remember this. What the writer can't tell is a line break
// the command meant from one inside a value: a command that prints a value on
// one line passes it through termSafeLine.

// termSafe escapes C0 control characters other than newline and tab, DEL,
// C1 control characters and invalid UTF-8 bytes. Use it for multi-line text
// whose line breaks are meant (a note body, a diff line's content).
func termSafe(s string) string { return escapeControls(s, true) }

// termSafeLine is termSafe for a value that must stay on one line (a path, a
// name, a table cell): newline and tab are escaped too, so a value cannot
// fake a following line or break column alignment.
func termSafeLine(s string) string { return escapeControls(s, false) }

// printIssue prints a finding, `severity: file: message`. A message may have
// several lines, its own or a value's in it. The ones after the first are
// indented, so only the start of a finding stands at the start of a line.
func printIssue(w io.Writer, severity, file, message string) {
	message = strings.ReplaceAll(strings.TrimRight(message, "\n"), "\n", "\n    ")
	fmt.Fprintf(w, "%s: %s: %s\n", severity, termSafeLine(file), termSafe(message))
}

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
		case r == utf8.RuneError && size == 1, r < 0x20:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
		i += size
	}
	return b.String()
}

// inertWriter passes on what is written to it as termSafe text. It is right
// for --json output too: there a raw control character can only be DEL or a C1
// one inside a string, and the \u form they are spelled in means the same
// character to a JSON reader.
type inertWriter struct {
	mu   sync.Mutex
	w    io.Writer
	held []byte // the start of a character whose rest hasn't been written yet
}

func (w *inertWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	text := append(w.held, p...)
	whole := len(text)
	for i := max(0, len(text)-utf8.UTFMax+1); i < len(text); i++ {
		if utf8.RuneStart(text[i]) && !utf8.FullRune(text[i:]) {
			whole = i
			break
		}
	}
	w.held = append([]byte(nil), text[whole:]...)
	if whole > 0 {
		if _, err := io.WriteString(w.w, termSafe(string(text[:whole]))); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

// flush writes a character that was never finished, as the bytes it has.
func (w *inertWriter) flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.held) > 0 {
		_, _ = io.WriteString(w.w, termSafe(string(w.held)))
		w.held = nil
	}
}
