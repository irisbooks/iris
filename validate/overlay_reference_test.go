package validate

import (
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
)

func TestLocalOverlayGuideIsBoundedReferenceData(t *testing.T) {
	guide := []byte("# Help\n\nunknown_function() is reference text.\n")
	out, err := ValidatePath(book.DirOverlays+"/guides/help.md", guide, "text/markdown", 0)
	if err != nil || out.Kind != KindOpaque {
		t.Fatal("local guide unavailable as inert data", out, err)
	}
	for _, path := range []string{book.DirOverlays + "/help.md", book.DirOverlays + "/rules/help.md", book.DirOverlays + "/guides/nested/help.md", book.DirOverlays + "/guides/execute.js"} {
		if _, err := ValidatePath(path, guide, "text/plain", 0); err == nil {
			t.Fatal("unscoped reference extension accepted", path)
		}
	}
	if _, err := ValidatePath(book.DirOverlays+"/guides/help.md", []byte(strings.Repeat("x", maxOverlayFileBytes+1)), "text/markdown", 0); err == nil {
		t.Fatal("unbounded guide accepted")
	}
}
