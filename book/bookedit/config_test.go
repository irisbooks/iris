package bookedit

import (
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
)

func TestWithPackagePreservesMappingAndComments(t *testing.T) {
	in := "region: JP\noverlay: jp-small-asset-deduction@2026.09.1  # pinned\nnested:\n  overlay: keep\n"
	got, err := WithPackage([]byte(in), "jp-small-asset-deduction@2026.10.1")
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"overlay: jp-small-asset-deduction@2026.10.1", "# pinned", "overlay: keep", "region: JP"} {
		if !strings.Contains(string(got), text) {
			t.Fatal("YAML edit lost fact/comment", string(got))
		}
	}
	for _, in := range []string{"region: JP", "{region: JP, nested: {overlay: keep}}"} {
		got, err := WithPackage([]byte(in), "jp-small-asset-deduction@1")
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := book.ParseConfigBytes(got)
		if err != nil || cfg.Overlay != "jp-small-asset-deduction@1" || cfg.Region != "JP" {
			t.Fatal(string(got), err)
		}
	}
}

// The rest of book.yaml is written again from what was read. A block a
// person wrote that starts with blank lines reads, but yaml.v3 writes it
// back with one fewer.
func TestOpeningInventoryKeepsTheRestReadable(t *testing.T) {
	source := strings.Replace(openingBookYAML, "name: Opening\n", "name: |-\n\n\n  leading breaks\n", 1)
	before, err := book.ParseConfigBytes([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := WithOpeningInventory([]byte(source), nil)
	if err != nil {
		t.Fatal(err)
	}
	after, err := book.ParseConfigBytes(raw)
	if err != nil {
		t.Fatalf("the edited book.yaml doesn't read: %v\n%s", err, raw)
	}
	if after.Name != before.Name {
		t.Fatalf("name %q → %q", before.Name, after.Name)
	}
}
