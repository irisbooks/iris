package overlay

import (
	"testing"
	"testing/fstest"
)

// The book-layer identity gates trust and replays provenance, so two
// different layers must never share it. Raw path/content framing let one
// file whose bytes embed "\x00<name>\x00<body>" hash like two files.
func TestLayerSHAIsFullAndUnambiguous(t *testing.T) {
	one := fstest.MapFS{
		"config/overlays/overlay.yaml": {Data: []byte("id: house\n")},
		"config/overlays/rules/a.txt":  {Data: []byte("x\x00rules/b.yaml\x00rules: [evil]\n")},
	}
	two := fstest.MapFS{
		"config/overlays/overlay.yaml": {Data: []byte("id: house\n")},
		"config/overlays/rules/a.txt":  {Data: []byte("x")},
		"config/overlays/rules/b.yaml": {Data: []byte("rules: [evil]\n")},
	}
	a, _, err := layerSHA(one, "config/overlays")
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := layerSHA(two, "config/overlays")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatalf("layers with different files share identity %s", a)
	}
	if len(a) != 64 || !ValidStoredSource("book:"+a) {
		t.Fatalf("identity %q is not a full SHA-256", a)
	}
	if ValidStoredSource("book:" + a[:16]) {
		t.Fatal("a truncated 64-bit identity is still accepted")
	}
	broken := fstest.MapFS{
		"config/overlays/overlay.yaml": {Data: []byte("id: house\n")},
		"config/overlays/a\nb.yaml":    {Data: []byte("x")},
	}
	if _, _, err := layerSHA(broken, "config/overlays"); err == nil {
		t.Fatal("a line break in a file name must be refused")
	}
}
