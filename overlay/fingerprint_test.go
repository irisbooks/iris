package overlay

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
)

func TestEmbeddedFingerprintsMatchExistingVendorLock(t *testing.T) {
	if embeddedFingerprintError != nil {
		t.Fatal(embeddedFingerprintError)
	}
	entries, err := fs.ReadDir(CatalogFS(), ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() || !ValidPin(entry.Name()) {
			continue
		}
		want := embeddedFingerprints[entry.Name()]
		actual, err := packageFingerprint(CatalogFS(), entry.Name())
		if err != nil || actual != want || want == "" {
			t.Fatalf("%s source disagrees with trusted vendor fingerprint: %s != %s: %v", entry.Name(), actual, want, err)
		}
		// The bounded copied bundle must carry that same full source tree.
		snapshot, err := EmbeddedSnapshot(entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		tree, err := snapshot.Tree()
		if err != nil {
			t.Fatal(err)
		}
		id, _ := ParsePin(entry.Name())
		actual, err = packageFingerprint(tree, id)
		if err != nil || actual != want {
			t.Fatal("copy omitted or changed source bytes", entry.Name(), err)
		}
	}
}

func TestBookCopyExecutesWhenBinaryRetainsOnlyTrustedFingerprint(t *testing.T) {
	const pin = "retired-fixture@1"
	const id = "retired-fixture"
	sources := fstest.MapFS{
		id + "/overlay.yaml":         {Data: []byte("id: " + id + "\nversion: '1'\nrequires_bindings: 1\n")},
		id + "/recipes/example.yaml": {Data: []byte("id: example\noutput: figures\ndescription: {en: Retained source}\nresult: \"{'amount': 42}\"\n")},
	}
	fingerprint, err := packageFingerprint(sources, id)
	if err != nil {
		t.Fatal(err)
	}
	// Model another compatible distribution which knows the old fingerprint
	// but has no embedded definition body. The catalog is trusted binary
	// metadata; it is never accepted from a Book or caller-controlled file.
	embeddedFingerprints[pin] = fingerprint
	t.Cleanup(func() { delete(embeddedFingerprints, pin) })
	if _, err := EmbeddedSnapshot(pin); !errors.Is(err, ErrPinUnavailable) {
		t.Fatal("fixture unexpectedly supplied binary definitions", err)
	}
	var buffer bytes.Buffer
	if err := WriteBundle(&buffer, sources, id); err != nil {
		t.Fatal(err)
	}
	// Another compatible binary may use a different archive encoder. Source
	// identity stays exact; each Book still binds its own stored byte hash.
	reader, err := gzip.NewReader(bytes.NewReader(buffer.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	tarBytes, err := io.ReadAll(reader)
	reader.Close()
	if err != nil {
		t.Fatal(err)
	}
	var repacked bytes.Buffer
	writer, err := gzip.NewWriterLevel(&repacked, gzip.BestSpeed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write(tarBytes); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(buffer.Bytes(), repacked.Bytes()) {
		t.Fatal("archive variation did not exercise a different encoder")
	}
	snapshot := Snapshot{Pin: pin, Origin: "embedded", SHA256: digest(repacked.Bytes()), Bundle: repacked.Bytes()}
	files, err := snapshot.Files()
	if err != nil {
		t.Fatal(err)
	}
	tree := fstest.MapFS{}
	for _, file := range files {
		tree[file.Path] = &fstest.MapFile{Data: file.Content}
	}
	source := BookSource{FS: tree}
	o, err := source.Lookup(pin)
	if err != nil {
		t.Fatal("Book depended on the binary's old definition tree", err)
	}
	result, err := o.RunRecipe(id+".example", nil, RunContext{})
	if err != nil || result.Figures["amount"] != int64(42) || result.Source.Overlay != pin {
		t.Fatal("retained Book source did not execute", err)
	}
	delete(tree, book.DirOverlayPackages+"/"+pin+".tar.gz")
	if _, err := source.Lookup(pin); err == nil {
		t.Fatal("fingerprint metadata became a hidden definition fallback")
	}
}

func TestReleaseFingerprintCatalogRejectsAmbiguousEntries(t *testing.T) {
	hash := strings.Repeat("a", 64)
	for _, catalog := range []string{
		"not-a-pin commit " + hash,
		"example@1 commit " + strings.Repeat("a", 63),
		"example@1 commit " + strings.Repeat("A", 64),
		"example@1 commit " + hash + "\nexample@1 commit " + hash,
		"example@1 commit " + hash + " unexpected",
	} {
		if _, err := parseFingerprints(catalog); err == nil {
			t.Fatal("ambiguous trust metadata accepted", catalog)
		}
	}
}
