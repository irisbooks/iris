package analytics

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book/booktext"
)

func TestDocumentedFundWorkflowUsesExecutableSourceAndEvidence(t *testing.T) {
	specs := []struct{ marker, path, language string }{
		{"config", "config/book.yaml", "yaml"}, {"chart", "config/chart-of-accounts.yaml", "yaml"},
		{"opening", "journals/2026-01/2026-01-01-opening.md", "yaml"},
		{"purchase", "journals/2026-06/2026-06-01-fund-purchase.md", "yaml"},
		{"sale", "journals/2026-08/2026-08-01-fund-sale.md", "yaml"},
		{"trades", "raw/trades.csv", "csv"}, {"bank", "raw/bank.csv", "csv"},
		{"holdings", "raw/holdings.csv", "csv"}, {"nav", "raw/nav.csv", "csv"},
		{"assertions", "config/balance-assertions.yaml", "yaml"},
	}
	for _, doc := range []string{"../../manual/en/book-format-reference.md", "../../manual/ja/book-format-reference.md"} {
		raw, err := os.ReadFile(doc)
		if os.IsNotExist(err) {
			t.Skip("canonical manual is outside a standalone iris source release")
		}
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "iris report pl --mode comparison --from 2026-01-01 --to 2026-08-31") {
			t.Errorf("%s must expose the checked unapproved comparison command", doc)
		}
		for _, spec := range specs {
			expected, err := os.ReadFile(filepath.Join(fundFixture, spec.path))
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasPrefix(spec.path, "journals/") {
				expected, _, err = booktext.SplitFrontmatter(booktext.Canonicalize(expected))
				if err != nil {
					t.Fatal(err)
				}
			}
			pattern := regexp.MustCompile("(?s)<!-- executable-example: fund-" + regexp.QuoteMeta(spec.marker) + " -->\\n```" + spec.language + "\\n(.*?)\\n```")
			found := pattern.FindAllStringSubmatch(string(raw), -1)
			if len(found) != 1 || strings.TrimSpace(found[0][1]) != strings.TrimSpace(string(expected)) {
				t.Errorf("%s fund-%s diverges from the checked complete Book", doc, spec.marker)
			}
		}
	}
}
