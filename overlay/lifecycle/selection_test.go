package lifecycle

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
)

func TestSelectRetainsTheLayerAndReportsMissingOriginalParents(t *testing.T) {
	b, _, _ := reviewBook(t, true, true)
	identity, err := LayerIdentity(b.Root)
	if err != nil || identity == "" {
		t.Fatal(identity, err)
	}
	p, err := PreviewSelect(b, nil)
	if err != nil || !p.CanApply || !p.LocalEnabledBefore || p.LocalEnabledAfter || len(p.AffectedResults) != 2 {
		t.Fatal(p, err)
	}
	applied, err := ApplySelect(b, nil, p.Revision)
	if err != nil || !applied.Applied {
		t.Fatal(applied, err)
	}
	sha := strings.TrimPrefix(identity, "book:")
	retained := filepath.Join(b.Root, book.DirOverlayPackages, "local", sha, manifest)
	if got, err := os.ReadFile(retained); err != nil || !strings.Contains(string(got), "extends: review@1 # Original parent") {
		t.Fatal("the retained layer lost its original extends", string(got), err)
	}
	s, err := capture(b)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.recordedSource(identity, "", map[string]bool{}); got.State != "retained" || len(got.Parents) != 1 || got.Parents[0].State != "retained" {
		t.Fatal("the retained layer isn't available", got)
	}
	// A missing original parent is reported statically, without claiming replay.
	delete(s.tree, book.DirOverlayPackages+"/review@1.tar.gz")
	missing := s.recordedSource(identity, "", map[string]bool{})
	if missing.State != "unavailable" || missing.Parents[0].State != "unavailable" {
		t.Fatal("missing original parent substituted", missing)
	}
}

// A retained layer whose extends is one pin (`extends: id@1`, as an upgrade
// of a one-package book writes it) names its parent like a list does.
func TestRecordedSourceReadsAScalarExtends(t *testing.T) {
	b, _, _ := reviewBook(t, true, false)
	identity, err := LayerIdentity(b.Root)
	if err != nil {
		t.Fatal(err)
	}
	if err := RetainLocal(b, identity); err != nil {
		t.Fatal(err)
	}
	s, err := capture(b)
	if err != nil {
		t.Fatal(err)
	}
	got := s.recordedSource(identity, "", map[string]bool{})
	if got.State != "retained" || len(got.Parents) != 1 || got.Parents[0].Identity != "review@1" {
		t.Fatal(got)
	}
	reference, err := overlay.ReadStoredRetainedBookLayer(s.tree, identity)
	if err != nil || len(reference.Extends) != 1 || reference.Extends[0] != "review@1" {
		t.Fatal("the stored reference refused or lost a scalar extends", reference.Extends, err)
	}
}

func TestStaticAvailabilityDoesNotCompileHistoricalDefinitions(t *testing.T) {
	b, _, key := reviewBook(t, false, true)
	files := t.TempDir()
	mustWrite(t, filepath.Join(files, "past", "overlay.yaml"), "id: past\nversion: 1\nrequires_bindings: 999\n")
	mustWrite(t, filepath.Join(files, "past", "rules", "bad.yaml"), "rules: [{id: past.throw, target: journal, assert: 'not valid CEL !!!'}]\n")
	var buffer bytes.Buffer
	if err := overlay.WriteBundle(&buffer, os.DirFS(files), "past"); err != nil {
		t.Fatal(err)
	}
	// Represent an authentic package made by a future compiler. The current
	// compiler cannot construct it through SignedSnapshot's load check.
	sum := sha256.Sum256(buffer.Bytes())
	snap := overlay.Snapshot{Pin: "past@1", SHA256: fmt.Sprintf("%x", sum), Origin: "signed", Bundle: buffer.Bytes(), Signature: key.SignBundle(buffer.Bytes(), "past@1")}
	if err := Install(b, []overlay.Snapshot{snap}); err != nil {
		t.Fatal(err)
	}
	s, err := capture(b)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.recordedSource("past@1", "", map[string]bool{}); got.State != "retained" {
		t.Fatal("availability compiled incompatible historical code", got)
	}
}

func TestSelectionInventoriesRawViewsAndRefusesIncompleteOutput(t *testing.T) {
	raw := []byte("---\nlines:\n- preparation_source: {tax: {amount: {point: tax.amount, overlay: 'tax-policy@1-dev', owner_overlay: 'tax-policy@1-dev'}}}\nviews:\n- view: tax\n  lines:\n  - preparation_source: {tax: {amount: {point: tax.amount, overlay: 'book:1234567812345678123456781234567812345678123456781234567812345678', owner_overlay: 'tax-policy@1-dev'}}}\n---\n")
	refs, err := recordReferences("journals/source.md", raw)
	if err != nil || len(refs) != 2 || refs[0].View != "" || refs[1].View != "tax" || len(refs[1].Sources) != 2 {
		t.Fatal("raw view inventory lost source provenance", refs, err)
	}
	b, _, _ := reviewBook(t, false, true)
	s, err := capture(b)
	if err != nil {
		t.Fatal(err)
	}
	s.references = make([]recordReference, maxRecordedResults)
	for i := range s.references {
		s.references[i] = recordReference{Path: strings.Repeat("r", 1024), Field: "preparation_source.tax.amount", Sources: []string{"review@1"}}
	}
	if _, err := s.preview(nil, false); err == nil || !strings.Contains(err.Error(), "2 MiB") {
		t.Fatal("oversized output silently returned", err)
	}
	tooMany := "---\nlines:\n" + strings.Repeat("- {}\n", 1000) + "---\n"
	if _, err := recordReferences("journals/large.md", []byte(tooMany)); err == nil {
		t.Fatal("oversized line inventory accepted")
	}
}

// A sealed year refuses a change; the preview says so first.
func TestSelectRefusesASealedYear(t *testing.T) {
	b, _, _ := reviewBook(t, false, true)
	b.Sealed = func(bool) map[int]bool { return map[int]bool{2026: true} }
	p, err := PreviewSelect(b, nil)
	if err != nil || p.CanApply {
		t.Fatal(p, err)
	}
	before := sources(t, b.Root)
	if _, err := ApplySelect(b, nil, p.Revision); err == nil {
		t.Fatal("a sealed year's selection changed")
	}
	if !equalSources(before, sources(t, b.Root)) {
		t.Fatal("a refused selection wrote the book")
	}
}

func TestTrustFileKeysByRealFolder(t *testing.T) {
	store := TrustFile{Path: filepath.Join(t.TempDir(), "config", "trusted-overlays")}
	root, other := t.TempDir(), t.TempDir()
	if got := store.Trusted(root); len(got) != 0 {
		t.Fatal("a missing store trusted", got)
	}
	for _, sha := range []string{"one", "two"} {
		if err := store.Record(root, sha); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Record(other, "one"); err != nil {
		t.Fatal(err)
	}
	if err := store.Record(root, "bad\tsha"); err == nil {
		t.Fatal("malformed sha recorded")
	}
	if link := filepath.Join(t.TempDir(), "link"); os.Symlink(root, link) == nil {
		if got := store.Trusted(link); strings.Join(got, ",") != "one,two" {
			t.Fatal("a symlink to the folder reads another key", got)
		}
	}
	if err := store.Forget(root, "one"); err != nil {
		t.Fatal(err)
	}
	if got := store.Trusted(root); strings.Join(got, ",") != "two" {
		t.Fatal(got)
	}
	if got := store.Trusted(other); strings.Join(got, ",") != "one" {
		t.Fatal("forgetting one folder's record lost another's", got)
	}
	b := Book{Root: root, Trust: store}
	if !b.IsTrusted("two") || b.IsTrusted("one") || b.IsTrusted("") {
		t.Fatal("Book reads its trust wrongly")
	}
	if (Book{Root: root}).RecordTrust("three") == nil {
		t.Fatal("a book without a trust store recorded trust")
	}
}
