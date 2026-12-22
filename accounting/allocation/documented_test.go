package allocation

import (
	"os"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book/booktext"
)

func TestDocumentedAllocationExamples(t *testing.T) {
	for _, manual := range []string{"../../../manual/en/book-format-reference.md", "../../../manual/ja/book-format-reference.md"} {
		raw, err := os.ReadFile(manual)
		if os.IsNotExist(err) {
			t.Skip("canonical manual is outside a standalone iris source release")
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range []struct {
			id, language, scenario, file string
			frontmatter                  bool
		}{
			{"allocation-source", "csv", "dual-books", "personal/raw/rent.csv", false},
			{"allocation-basis", "csv", "dual-books", "personal/raw/area.csv", false},
			{"allocation-personal-payment", "yaml", "dual-books", "personal/journals/2026-01/2026-01-10-rent.md", true},
			{"allocation-business-payment", "yaml", "dual-books", "business/journals/2026-01/2026-01-10-rent.md", true},
			{"equipment-allocation-asset", "yaml", "mixed-equipment", "business/assets/2026/equipment.md", true},
			{"equipment-allocation-gross", "csv", "mixed-equipment", "business/raw/gross-depreciation.csv", false},
			{"equipment-allocation-use", "csv", "mixed-equipment", "business/raw/use.csv", false},
			{"equipment-allocation-reclassification", "yaml", "mixed-equipment", "business/journals/2026-12/2026-12-31-private-use.md", true},
			{"equipment-allocation-personal", "yaml", "mixed-equipment", "personal/journals/2026-12/2026-12-31-equipment-use.md", true},
			{"basis-update-area", "csv", "home-office-basis", "personal/raw/area-april.csv", false},
			{"basis-update-rent", "csv", "home-office-basis", "personal/raw/rent-april.csv", false},
			{"basis-update-personal-rent", "yaml", "home-office-basis", "personal/journals/2026-04/2026-04-10-rent.md", true},
			{"basis-update-business-rent", "yaml", "home-office-basis", "business/journals/2026-04/2026-04-10-rent.md", true},
			{"household-agreement", "csv", "shared-household", "ari/raw/agreement.csv", false},
			{"household-settlement", "csv", "shared-household", "ari/raw/settlement.csv", false},
			{"household-ari-bank", "csv", "shared-household", "ari/raw/bank.csv", false},
			{"household-kei-bank", "csv", "shared-household", "kei/raw/bank.csv", false},
			{"household-ari-deposit", "yaml", "shared-household", "ari/journals/2026-05/2026-05-01-deposit.md", true},
			{"household-kei-deposit", "yaml", "shared-household", "kei/journals/2026-05/2026-05-01-deposit.md", true},
			{"household-ari-refund", "yaml", "shared-household", "ari/journals/2026-12/2026-12-28-refund.md", true},
			{"household-kei-refund", "yaml", "shared-household", "kei/journals/2026-12/2026-12-28-refund.md", true},
		} {
			want, err := os.ReadFile("testdata/" + spec.scenario + "/" + spec.file)
			if err != nil {
				t.Fatal(err)
			}
			if spec.frontmatter {
				want, _, err = booktext.SplitFrontmatter(booktext.Canonicalize(want))
				if err != nil {
					t.Fatal(err)
				}
			}
			_, example, ok := strings.Cut(string(raw), "<!-- executable-example: "+spec.id+" -->")
			if !ok {
				t.Fatal("missing checked example", manual, spec.id)
			}
			_, example, ok = strings.Cut(example, "```"+spec.language+"\n")
			if !ok {
				t.Fatal("missing example fence", manual, spec.id)
			}
			example, _, ok = strings.Cut(example, "\n```")
			if !ok || strings.TrimSpace(example) != strings.TrimSpace(string(want)) {
				t.Fatal("manual differs from executable source", manual, spec.id)
			}
		}
	}
}
