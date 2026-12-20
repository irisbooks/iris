package main

import (
	"bytes"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/overlay"
)

func TestRegionGroupingPreservesBundleBytes(t *testing.T) {
	var want []byte
	for _, prefix := range []string{"", "JP/"} {
		files := fstest.MapFS{
			prefix + "jp-example/overlay.yaml": {Data: []byte("id: jp-example\nversion: 2026.10.1\nrequires_bindings: 5\n")},
			prefix + "jp-example/README.md":    {Data: []byte("# Example\n")},
		}
		fsys, err := sourceFS(files, "jp-example")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := overlay.Load(fsys, "jp-example"); err != nil {
			t.Fatal(err)
		}
		var got bytes.Buffer
		if err := overlay.WriteBundle(&got, fsys, "jp-example"); err != nil {
			t.Fatal(err)
		}
		if prefix == "" {
			want = got.Bytes()
		} else if !bytes.Equal(want, got.Bytes()) {
			t.Fatal("source grouping changed the deterministic release bundle")
		}
	}
}

func TestSourceFSRefusesMissingOrAmbiguousID(t *testing.T) {
	for _, files := range []fstest.MapFS{
		{},
		{"jp-example/overlay.yaml": {}, "JP/jp-example/overlay.yaml": {}},
	} {
		if _, err := sourceFS(files, "jp-example"); err == nil {
			t.Fatal("expected source lookup to fail")
		}
	}
}
