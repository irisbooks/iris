package overlay

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

func TestResolveSaysWhichPackagesNeedANewerIris(t *testing.T) {
	carried := EmbeddedPins()[0]
	id, _ := ParsePin(carried)
	newer := id + "@2999.1.1"
	if got := NewerThanCarried([]string{carried, newer, "not-carried@2999.1.1"}); len(got) != 1 || got[0] != newer {
		t.Fatal("newer than carried", got)
	}
	cfg := book.Config{Region: "JP", Overlays: []string{newer}}
	_, issues := ResolveFrom(cfg, BookSource{FS: fstest.MapFS{}})
	if len(issues) != 1 || issues[0].MsgCode != bookmsg.OverlayNeedsNewerIris || !strings.Contains(issues[0].Message, newer) {
		t.Fatal("no needs-newer-iris issue", issues)
	}
	// A package this iris has never heard of may just be missing its copy.
	cfg.Overlays = []string{"not-carried@2999.1.1"}
	if _, issues = ResolveFrom(cfg, BookSource{FS: fstest.MapFS{}}); len(issues) != 1 || issues[0].MsgCode != bookmsg.OverlayConfigInvalid {
		t.Fatal("blamed the iris version for an unknown package", issues)
	}
}
