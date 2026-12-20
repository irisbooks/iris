package book

import (
	"slices"
	"testing"
)

const (
	composedBus   = "raw/バス.pdf"  // バス, as keyboards type it
	decomposedBus = "raw/バス.pdf" // ハ plus a combining ゛, as Mac apps write it
)

func TestPathSpellings(t *testing.T) {
	for in, want := range map[string][]string{
		"raw/receipt.pdf": {"raw/receipt.pdf"},
		composedBus:       {composedBus, decomposedBus},
		decomposedBus:     {decomposedBus, composedBus},
	} {
		if got := PathSpellings(in); !slices.Equal(got, want) {
			t.Errorf("PathSpellings(%q) = %q, want %q", in, got, want)
		}
	}
	if ComposedPath(decomposedBus) != composedBus || !IsComposedPath(composedBus) || IsComposedPath(decomposedBus) {
		t.Fatal("composition")
	}
}

// A citation copied from a Mac's decomposed file name is read composed, the
// spelling the cloud keeps raw/ paths in; the body keeps what was written.
func TestParseJournalComposesAttachmentPaths(t *testing.T) {
	src := "---\ndate: 2026-04-01\nstatus: draft\nattachments:\n  - path: " + decomposedBus + "\n  - path: raw/receipt.pdf\nlines:\n  - account: Expenses:Travel\n    debit: 100\n  - account: Assets:Cash\n    credit: 100\n---\nSee " + decomposedBus + ".\n"
	j, err := ParseJournalBytes("journals/2026-04/x.md", []byte(src), 0, Units{})
	if err != nil {
		t.Fatal(err)
	}
	if len(j.Attachments) != 2 || j.Attachments[0].Path != composedBus || j.Attachments[1].Path != "raw/receipt.pdf" {
		t.Fatalf("attachments %+v", j.Attachments)
	}
	if j.Body != "See "+decomposedBus+".\n" {
		t.Fatalf("body %q", j.Body)
	}
}
