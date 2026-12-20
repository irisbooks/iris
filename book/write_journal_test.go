package book

import (
	"strings"
	"testing"
)

// TestSerializeJournal_BodyRoundTripStable pins that a parse → serialize
// round trip does not grow the body. The writer used to add its blank
// separator line on top of the one the parsed body already carried, so
// every rewrite added a line and showed as
// a change in the audit history.
func TestSerializeJournal_BodyRoundTripStable(t *testing.T) {
	const fm = "---\nschema_version: 1\ndate: 2026-06-03\npayee: X\nstatus: draft\nlines:\n  - account: A\n    debit: 5\n  - account: B\n    credit: 5\n---\n"
	cases := map[string]string{
		"one blank line":  fm + "\nBody text.\n",
		"two blank lines": fm + "\n\nBody text.\n",
		"no blank line":   fm + "Body text.\n",
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			first := roundTrip(t, []byte(in))
			second := roundTrip(t, first)
			if string(first) != string(second) {
				t.Fatalf("second round trip changed the file:\n--- first\n%s\n--- second\n%s", first, second)
			}
			if name != "no blank line" && strings.Count(string(first), "\n") != strings.Count(in, "\n") {
				t.Errorf("line count changed on the first round trip:\n--- in\n%s\n--- out\n%s", in, first)
			}
			if !strings.Contains(string(first), "---\n\n") {
				t.Errorf("frontmatter and body not separated by a blank line:\n%s", first)
			}
		})
	}
}

func roundTrip(t *testing.T, content []byte) []byte {
	t.Helper()
	j, err := ParseJournalBytes("journals/2026/06/x.md", content, 0, Units{})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	out, err := SerializeJournal(j, 0, Units{})
	if err != nil {
		t.Fatalf("serialize: %v", err)
	}
	return out
}

// TestSerializeJournal_KeepsUnknownKeys pins that a rewrite keeps the
// frontmatter keys iris doesn't name, at the top level as on a line, with
// their numbers exact and a quoted number still a string.
func TestSerializeJournal_KeepsUnknownKeys(t *testing.T) {
	in := "---\nschema_version: 1\ndate: 2026-06-03\npayee: X\nstatus: draft\n" +
		"reference: INV-0042\nreviewed_by: [a, b]\nimport: {batch: 7, huge: 1e400, quoted: \"1e400\"}\n" +
		"lines:\n  - account: A\n    debit: 5\n    note: kept\n  - account: B\n    credit: 5\n---\n"
	first := roundTrip(t, []byte(in))
	if second := roundTrip(t, first); string(first) != string(second) {
		t.Fatalf("second round trip changed the file:\n--- first\n%s\n--- second\n%s", first, second)
	}
	j, err := ParseJournalBytes("journals/2026/06/x.md", first, 0, Units{})
	if err != nil {
		t.Fatal(err)
	}
	extra, err := EncodeExtraJSON(j.Extra)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"import":{"batch":7,"huge":1e400,"quoted":"1e400"},"reference":"INV-0042","reviewed_by":["a","b"]}`
	if string(extra) != want {
		t.Errorf("top-level keys after a rewrite = %s, want %s\n%s", extra, want, first)
	}
	if j.Lines[0].Extra["note"] != "kept" {
		t.Errorf("line key lost:\n%s", first)
	}
}
