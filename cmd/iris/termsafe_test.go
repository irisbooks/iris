package main

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/irisbooks/iris/amountjson"
)

// hostile carries the sequences a collaborator could plant in a file name or
// a journal field: OSC 52 (clipboard), cursor-up + erase-line, a C1 CSI, DEL
// and a stray invalid byte.
const hostile = "a\x1b]52;c;ZWNobyBwd25lZA==\x07b\x1b[1A\x1b[2Kc\u009b2Jd\x7fe\xfff"

func assertInert(t *testing.T, where, out string) {
	t.Helper()
	for i := 0; i < len(out); {
		r, size := utf8.DecodeRuneInString(out[i:])
		if r == utf8.RuneError && size == 1 {
			t.Errorf("%s: invalid UTF-8 byte at %d in %q", where, i, out)
		}
		if (r < 0x20 && r != '\n' && r != '\t') || (r >= 0x7f && r <= 0x9f) {
			t.Errorf("%s: raw control %U at %d in %q", where, r, i, out)
		}
		i += size
	}
}

func TestTermSafe(t *testing.T) {
	cases := []struct{ in, multi, line string }{
		{"plain 領収書.pdf", "plain 領収書.pdf", "plain 領収書.pdf"},
		{"a\x1b[2Kb", `a\x1b[2Kb`, `a\x1b[2Kb`},
		{"bell\x07", `bell\x07`, `bell\x07`},
		{"del\x7f", `del\u007f`, `del\u007f`},
		{"csi\u009bx", `csi\u009bx`, `csi\u009bx`},
		{"bad\xffbyte", `bad\xffbyte`, `bad\xffbyte`},
		{"cr\rline", `cr\x0dline`, `cr\x0dline`},
		{"two\nlines\tok", "two\nlines\tok", `two\x0alines\x09ok`},
	}
	for _, c := range cases {
		if got := termSafe(c.in); got != c.multi {
			t.Errorf("termSafe(%q) = %q, want %q", c.in, got, c.multi)
		}
		if got := termSafeLine(c.in); got != c.line {
			t.Errorf("termSafeLine(%q) = %q, want %q", c.in, got, c.line)
		}
	}
	assertInert(t, "termSafe", termSafe(hostile))
	assertInert(t, "termSafeLine", termSafeLine(hostile))
}

// The generic text renderer prints every string member of a result, so the
// escape happens there once for every command that uses emitOutput.
func TestTextRendererEscapesControls(t *testing.T) {
	type row struct {
		Path  string `json:"path"`
		Payee string `json:"payee"`
	}
	type result struct {
		Name string   `json:"name"`
		Memo string   `json:"memo"`
		Rows []row    `json:"rows"`
		Tags []string `json:"tags"`
	}
	v := result{Name: hostile, Memo: "line1\n" + hostile, Rows: []row{{Path: "raw/" + hostile, Payee: hostile}}, Tags: []string{hostile}}
	raw, err := marshalOutputJSONAt(v, amountjson.Scope{})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := writeTextResult(&out, raw, v, textOptions{}); err != nil {
		t.Fatal(err)
	}
	assertInert(t, "textRenderer", out.String())
	if !strings.Contains(out.String(), `\x1b]52;c;`) {
		t.Errorf("escaped sequence not visible in output:\n%s", out.String())
	}
}

// However the output is cut into writes, a character stays whole and a
// control character is spelled out.
func TestInertWriterAtAnyCut(t *testing.T) {
	text := "領収書 😀 " + hostile + "\n\u009b é"
	for size := 1; size <= len(text); size++ {
		var out strings.Builder
		w := &inertWriter{w: &out}
		for rest := text; rest != ""; {
			n := min(size, len(rest))
			if got, err := w.Write([]byte(rest[:n])); got != n || err != nil {
				t.Fatalf("Write = %d, %v; want %d", got, err, n)
			}
			rest = rest[n:]
		}
		w.flush()
		if out.String() != termSafe(text) {
			t.Fatalf("in writes of %d: %q; want %q", size, out.String(), termSafe(text))
		}
	}
	var out strings.Builder
	w := &inertWriter{w: &out}
	_, _ = w.Write([]byte("a\xe9\xa0"))
	w.flush()
	if out.String() != `a\xe9\xa0` {
		t.Errorf("an unfinished character came out as %q", out.String())
	}
}
