package validate

import (
	"fmt"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
)

func TestSourceViewsValidateAllNativeVariantsWithoutCompilingPolicy(t *testing.T) {
	config := []byte("schema_version: 1\nbook_id: source\nname: Native views\nregion: JP\ncurrency: JPY\nfiscal_year: 2026\nfiscal_start_month: 1\nviews:\n- view: management\n  default: true\n  overlays: [missing@999]\n- view: tax\n  overlay_settings: {throwing: 'unknown_function()'}\n")
	parsed, err := ValidateSourcePathWithUnits(book.FileBook, config, "", 0, book.Units{}, "", booktext.ViewSet{})
	if err != nil || parsed.SourceViews == nil || parsed.SourceViews.Default != "management" {
		t.Fatal(parsed, err)
	}
	set, err := SourceViewSet(parsed.Book.Extra)
	if err != nil {
		t.Fatal(err)
	}
	source := []byte("---\ndate: 2026-10-24\nstatus: draft # shared\nviews:\n- view: management\n  lines:\n  - {account: Assets:Cash, debit: 100, evidence: 1e-400}\n  - {account: Equity:Owner, credit: 100}\n- view: tax\n  lines:\n  - {account: Assets:Cash, debit: 90}\n  - {account: Equity:Owner, credit: 90}\n---\nShared body.\n")
	before := string(source)
	journal, err := ValidateSourcePathWithUnits("journals/2026-10/source.md", source, "", 0, book.Units{}, "", set)
	if err != nil || journal.Journal.Lines[0].Debit != 100 || len(journal.JournalViews) != 2 || journal.JournalViews[1].Journal.Lines[0].Debit != 90 || string(source) != before {
		t.Fatal(journal, err)
	}
	metadata, err := journal.JournalViewMetadata()
	if err != nil || !strings.Contains(metadata, "2026-10-24") {
		t.Fatal(metadata, err)
	}
	bad := strings.Replace(before, "credit: 90", "credit: bad", 1)
	if _, err := ValidateSourcePathWithUnits("journals/2026-10/source.md", []byte(bad), "", 0, book.Units{}, "", set); err == nil {
		t.Fatal("unselected invalid variant was ignored")
	}
	bad = strings.Replace(before, "- view: tax", "- view: unknown", 1)
	if _, err := ValidateSourcePathWithUnits("journals/2026-10/source.md", []byte(bad), "", 0, book.Units{}, "", set); err == nil {
		t.Fatal("undeclared selector was accepted")
	}
	bad = strings.Replace(before, "- view: tax", "- view: tax\n  status: posted", 1)
	if _, err := ValidateSourcePathWithUnits("journals/2026-10/source.md", []byte(bad), "", 0, book.Units{}, "", set); err == nil {
		t.Fatal("view acquired independent lifecycle authority")
	}
	if _, err := ValidateSourcePathWithUnits("journals/2026-10/source.md", source, "", 0, book.Units{}, "", booktext.ViewSet{}); err == nil {
		t.Fatal("view source resolved without Book declarations")
	}
	changedIdentity := strings.Replace(string(config), "- view: tax", "- view: tax\n  currency: USD\n  scale: 2", 1)
	if _, err := ValidateSourcePathWithUnits(book.FileBook, []byte(changedIdentity), "", 0, book.Units{}, "", booktext.ViewSet{}); err == nil {
		t.Fatal("view changed the Book monetary identity")
	}
}

func TestSourceViewsBoundResolutionAndHostIdentity(t *testing.T) {
	base := "schema_version: 1\nbook_id: source\nname: Shared\nregion: JP\ncurrency: JPY\nfiscal_year: 2026\n"
	for _, tc := range []struct{ root, patch string }{
		{"strict_accounts: true\n", "strict_accounts: false"},
		{"archive: {locked: true}\n", "archive: {locked: false}"},
		{"", "region: US"},
		{"units: [{symbol: CUSTOM, scale: 2}]\n", "units: [{symbol: CUSTOM, scale: 3}]"},
		{"", "units: [{symbol: CUSTOM, scale: 2}, {symbol: CUSTOM, scale: 2}]"},
	} {
		raw := base + tc.root + "views: {view: management, " + tc.patch + "}\n"
		if _, err := ValidateSourcePathWithUnits(book.FileBook, []byte(raw), "", 0, book.Units{}, "", booktext.ViewSet{}); err == nil {
			t.Fatal("view source changed host identity/settings", raw)
		}
	}
	raw := base + "views:\n"
	for i := 0; i <= MaxSourceViews; i++ {
		raw += fmt.Sprintf("- view: v%d\n", i)
		if i == 0 {
			raw += "  default: true\n"
		}
	}
	if _, err := ValidateSourcePathWithUnits(book.FileBook, []byte(raw), "", 0, book.Units{}, "", booktext.ViewSet{}); err == nil {
		t.Fatal("source resolution accepted too many variants")
	}
}
