package book

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/irisbooks/iris/book/bookmsg"
)

// TestIssuesNameFilesWithSlashes keeps every path validate reports
// book-relative and slash-separated, as journals and evidence name files,
// whatever the system's separator. On Windows, filepath.Rel gives
// backslashes; this is the check that sees them.
func TestIssuesNameFilesWithSlashes(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		FileBook:                         "schema_version: 1\nbook_id: lb_paths000000000000000000000\nname: Paths\nregion: US\nlanguage: en\ncurrency: USD\nscale: 2\nfiscal_start_month: 1\nfiscal_year: 2026\n",
		FileChart:                        "schema_version: 1\naccounts:\n  - {path: 'Assets:Bank', type: asset}\n  - {path: 'Expenses:Rent', type: expense}\n",
		"journals/2026-01/unreadable.md": "no frontmatter\n",
		"journals/2025-12/early.md":      "---\nschema_version: 1\ndate: 2025-12-31\nstatus: posted\nlines:\n  - account: Expenses:Rent\n    debit: 1\n  - account: Assets:Bank\n    credit: 1\n---\n",
		"assets/2026/unreadable.md":      "no frontmatter\n",
		"assets/2026/laptop.md":          "---\nschema_version: 1\nname: Laptop\nacquisition_date: 2026-03-15\nacquisition_cost: 2400\nsalvage_value: 0\nuseful_life_months: 36\nmethod: straight_line\nasset_account: Assets:Bank\ndepreciation_expense_account: Expenses:Rent\naccumulated_depreciation_account: Assets:Bank\n---\n",
		"filings/2026/unreadable.md":     "no frontmatter\n",
	}
	for rel, body := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Validators that name the file as they found it, absolute, as the
	// asset validators do.
	named := func(a Asset) []Issue { return []Issue{NewIssue("hint", a.FilePath, bookmsg.AssetParseError, nil)} }
	rep, err := ValidateBook(root,
		WithAssetValidator(named),
		WithBookAssetsValidator(func(as []Asset) []Issue { return named(as[0]) }),
		WithJournalValidator(func(j Journal, rel string) []Issue {
			if rel != "journals/2025-12/early.md" {
				t.Errorf("the journal validator got %q", rel)
			}
			return nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, issue := range rep.Issues {
		got = append(got, issue.FilePath)
	}
	slices.Sort(got)
	got = slices.Compact(got)
	want := []string{"assets/2026/laptop.md", "assets/2026/unreadable.md", "filings/2026/unreadable.md", "journals/2025-12/early.md", "journals/2026-01/unreadable.md"}
	if !slices.Equal(got, want) {
		t.Fatalf("issues name %q, want %q", got, want)
	}
}
