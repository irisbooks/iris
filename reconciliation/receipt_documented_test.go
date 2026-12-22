package reconciliation

import (
	"os"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book/booktext"
)

func TestDocumentedReceiptDetailExamples(t *testing.T) {
	for _, manual := range []string{"../../manual/en/cli-and-llm.md", "../../manual/ja/cli-and-llm.md"} {
		raw, err := os.ReadFile(manual)
		if os.IsNotExist(err) {
			t.Skip("canonical manual is outside a standalone iris source release")
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range []struct {
			id, language, path string
			frontmatter        bool
		}{
			{"receipt-business-source", "csv", "business/raw/receipts/stationery.csv", false},
			{"receipt-business-journal", "yaml", "business/journals/2026-01/2026-01-05-stationery.md", true},
			{"receipt-business-review", "csv", "business/raw/statement-review.csv", false},
			{"receipt-business-no-receipt", "yaml", "business/journals/2026-01/2026-01-18-no-receipt.md", true},
			{"receipt-personal-interview", "csv", "personal/raw/interview.csv", false},
			{"receipt-personal-summary", "yaml", "personal/journals/2026-01/2026-01-31-category-summary.md", true},
			{"receipt-personal-large-source", "csv", "personal/raw/receipts/sofa.csv", false},
			{"receipt-personal-large-journal", "yaml", "personal/journals/2026-01/2026-01-15-sofa.md", true},
			{"receipt-personal-card", "csv", "personal/raw/cards/2026-01.csv", false},
			{"receipt-personal-card-summary", "yaml", "personal/journals/2026-01/2026-01-31-card-summary.md", true},
			{"receipt-personal-parse-note", "markdown", "personal/notes/raw/cards/2026-01.csv.md", false},
			{"receipt-personal-cash-count", "csv", "personal/raw/cash-count.csv", false},
			{"receipt-personal-backfill-source", "csv", "personal/raw/receipts/backfill.csv", false},
			{"receipt-personal-backfill-journal", "yaml", "personal/journals/2026-01/2026-01-29-backfill.md", true},
			{"receipt-personal-observations", "yaml", "personal/config/balance-assertions.yaml", false},
		} {
			want, err := os.ReadFile("testdata/receipt-detail/" + spec.path)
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
				t.Fatal("checked receipt source removed", manual, spec.id)
			}
			_, example, ok = strings.Cut(example, "```"+spec.language+"\n")
			example, _, closed := strings.Cut(example, "\n```")
			if !ok || !closed || strings.TrimSpace(example) != strings.TrimSpace(string(want)) {
				t.Fatal("manual differs from complete receipt Book", manual, spec.id)
			}
		}
	}
}
