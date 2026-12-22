package lifecycle

import (
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
)

func TestSetTopLevelStringPreservesMappingAndComments(t *testing.T) {
	in := "region: JP\noverlay: jp-small-asset-deduction@2026.09.1  # pinned\nnested:\n  overlay: keep\n"
	got, err := setTopLevelString([]byte(in), "overlay", "jp-small-asset-deduction@2026.10.1")
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"overlay: jp-small-asset-deduction@2026.10.1", "# pinned", "overlay: keep", "region: JP"} {
		if !strings.Contains(string(got), text) {
			t.Fatal("YAML edit lost fact/comment", string(got))
		}
	}
	for _, in := range []string{"region: JP", "{region: JP, nested: {overlay: keep}}"} {
		got, err := setTopLevelString([]byte(in), "overlay", "jp-small-asset-deduction@1")
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := book.ParseConfigBytes(got)
		if err != nil || cfg.Overlay != "jp-small-asset-deduction@1" || cfg.Region != "JP" {
			t.Fatal(string(got), err)
		}
	}
}
