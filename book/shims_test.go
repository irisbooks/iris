package book

import (
	"os"
	"path/filepath"
	"testing"
)

func TestShimLifecycle(t *testing.T) {
	root := t.TempDir()

	// Initial list: all defined shims, none present.
	before := ListShims(root)
	if len(before) == 0 {
		t.Fatal("expected at least one shim def")
	}
	for _, s := range before {
		if s.Present {
			t.Errorf("fresh book should have no shims, but %s reports present", s.ID)
		}
	}

	// Writing an unknown id must error.
	if err := WriteShim(root, ShimID("bogus")); err == nil {
		t.Fatal("expected error writing unknown shim id")
	}

	// Write every known shim; confirm file exists and ListShims reflects it.
	for _, def := range shimDefs {
		if err := WriteShim(root, def.ID); err != nil {
			t.Fatalf("WriteShim(%s): %v", def.ID, err)
		}
		if _, err := os.Stat(filepath.Join(root, def.Path)); err != nil {
			t.Errorf("%s not on disk after WriteShim: %v", def.Path, err)
		}
	}
	after := ListShims(root)
	for _, s := range after {
		if !s.Present {
			t.Errorf("expected %s to be present after write", s.ID)
		}
	}

	// Remove them all; confirm gone. Removing again must be a no-op.
	for _, def := range shimDefs {
		if err := RemoveShim(root, def.ID); err != nil {
			t.Fatalf("RemoveShim(%s): %v", def.ID, err)
		}
		if err := RemoveShim(root, def.ID); err != nil {
			t.Errorf("RemoveShim(%s) second call should be no-op, got %v", def.ID, err)
		}
		if _, err := os.Stat(filepath.Join(root, def.Path)); !os.IsNotExist(err) {
			t.Errorf("%s still present after RemoveShim: err=%v", def.Path, err)
		}
	}
}
