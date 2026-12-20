package book

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestIsConflictSidecar(t *testing.T) {
	cases := map[string]bool{
		"journals/2026-05-01.md.conflicted": true,
		"raw/receipt.pdf.conflicted":        true,
		"journals/2026-05-01.md":            false,
		"raw/receipt.pdf":                   false,
		"config/book.yaml":                  false,
	}
	for rel, want := range cases {
		if got := IsConflictSidecar(rel); got != want {
			t.Errorf("IsConflictSidecar(%q) = %v, want %v", rel, got, want)
		}
	}
}

func TestConflictSidecarPath(t *testing.T) {
	if got := ConflictSidecarPath("journals/2026-05-01.md"); got != "journals/2026-05-01.md.conflicted" {
		t.Fatalf("ConflictSidecarPath = %q", got)
	}
}

// A conflict sidecar must never be syncable — including under raw/, where the
// extension filter would otherwise admit any file. This is the guarantee the
// rest of the system relies on to ignore sidecars for free.
func TestIsSyncable_ExcludesConflictSidecars(t *testing.T) {
	syncable := []string{
		"journals/2026-05-01.md",
		"notes/x.md",
		"raw/receipt.pdf",
		"config/book.yaml",
	}
	for _, rel := range syncable {
		if !IsSyncable(rel) {
			t.Errorf("expected %q syncable", rel)
		}
	}
	notSyncable := []string{
		"journals/2026-05-01.md.conflicted",
		"notes/x.md.conflicted",
		"raw/receipt.pdf.conflicted",
	}
	for _, rel := range notSyncable {
		if IsSyncable(rel) {
			t.Errorf("expected %q NOT syncable (conflict sidecar)", rel)
		}
	}
}

func TestFindConflictSidecars(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Sidecars in journals/, raw/ and filings/ (filings/ syncs, so it can
	// conflict), the root AGENTS.md's sidecar beside it, plus normal files
	// that must NOT be reported.
	write("journals/2026-05-01.md", "real journal")
	write("journals/2026-05-01.md.conflicted", "mine")
	write("raw/receipt.pdf.conflicted", "mine bytes")
	write("filings/2026/jp.shouhizei-general.md.conflicted", "mine figures")
	write("AGENTS.md.conflicted", "mine instructions")
	write("notes/x.md", "real note")

	got, err := FindConflictSidecars(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"AGENTS.md.conflicted",
		"filings/2026/jp.shouhizei-general.md.conflicted",
		"journals/2026-05-01.md.conflicted",
		"raw/receipt.pdf.conflicted",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("FindConflictSidecars = %v, want %v", got, want)
	}
}

// OS and editor residue never syncs: raw/ has no extension filter, so this
// predicate is the only thing between Finder / Explorer / Office litter and
// the server's source documents.
func TestIsSyncable_ExcludesLocalNoise(t *testing.T) {
	syncable := []string{
		"raw/receipt.pdf",
		"raw/2026/05/scan 01.jpg",
		"raw/thumbs.db.pdf", // a real document that merely starts like one
		"raw/~receipt.pdf",
		"journals/2026/05/x.md",
	}
	for _, rel := range syncable {
		if !IsSyncable(rel) {
			t.Errorf("expected %q syncable", rel)
		}
	}
	notSyncable := []string{
		"raw/.DS_Store",
		"raw/2026/.DS_Store",
		"raw/._receipt.pdf",
		"raw/.receipt.pdf.tmp.123",
		"raw/Thumbs.db",
		"raw/THUMBS.DB",
		"raw/2026/desktop.ini",
		"raw/Desktop.ini",
		"raw/ehthumbs.db",
		"raw/~$invoice.xlsx",
		"raw/Icon\r",
		"raw/__MACOSX/receipt.pdf",
		"raw/$RECYCLE.BIN/receipt.pdf",
		"raw/.hidden/receipt.pdf",
		"journals/2026/05/.x.md",
		"notes/.DS_Store",
	}
	for _, rel := range notSyncable {
		if IsSyncable(rel) {
			t.Errorf("expected %q NOT syncable (local noise)", rel)
		}
	}
}
