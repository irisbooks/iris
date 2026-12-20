package book_test

// Property-based tests and fuzz targets for reading and writing book files
// (TESTING.md I7 and I10). Plain `go test` runs every seed; `go test
// -fuzz=FuzzX ./book` searches further, and a failing input saved under
// testdata/fuzz/ becomes a regression case.

import (
	"bytes"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/testgen"
	"github.com/irisbooks/iris/jsonx"
)

const seedCount = 200

var (
	journalFile = regexp.MustCompile(`/journals/\d{4}-\d{2}/[^/]+\.md$`)
	bookFile    = regexp.MustCompile(`/(config|assets|filings|notes)/.+\.(md|yaml)$|/book/testdata/views/[^/]+\.yaml$`)
)

// scales are the minor-unit exponents the round trips use: whole units,
// cents, and three places.
var scales = []int{0, 2, 3}

// FuzzJournalRoundTrip checks I7 on generated journals: writing then reading
// gives the same journal, the written bytes are canonical, and writing what
// was read gives the same bytes.
func FuzzJournalRoundTrip(f *testing.F) {
	for _, seed := range testgen.Seeds(seedCount) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		s := testgen.NewSource(data)
		scale := testgen.Pick(s, scales)
		j := testgen.NewJournal(s, testgen.Chart(s), 0)
		testgen.Quantities(s, &j)
		written, err := book.SerializeJournal(j, scale, testgen.Units)
		if err != nil {
			t.Fatalf("write: %v", err)
		}
		if !book.IsCanonical(written) {
			t.Fatalf("written bytes aren't canonical:\n%s", written)
		}
		read, err := book.ParseJournalBytes(j.FilePath, written, scale, testgen.Units)
		if err != nil {
			t.Fatalf("read back: %v\n%s", err, written)
		}
		if diff := journalDifference(j, read); diff != "" {
			t.Fatalf("read back a different journal: %s\n%s", diff, written)
		}
		again, err := book.SerializeJournal(read, scale, testgen.Units)
		if err != nil {
			t.Fatalf("rewrite: %v", err)
		}
		if !bytes.Equal(again, written) {
			t.Fatalf("rewriting changed the file:\n%s\n---- became ----\n%s", written, again)
		}
	})
}

// journalDifference names the first field where read differs from what was
// written. The body is compared in canonical form, without the blank line
// that separates it from the frontmatter.
func journalDifference(want, got book.Journal) string {
	switch {
	case !want.Date.Equal(got.Date.Time):
		return "date " + got.Date.Format("2006-01-02")
	case want.Payee != got.Payee:
		return "payee " + quote(want.Payee) + " → " + quote(got.Payee)
	case want.Status != got.Status:
		return "status " + string(got.Status)
	case !reflect.DeepEqual(want.Tags, got.Tags):
		return "tags"
	case canonicalBody(want.Body) != canonicalBody(got.Body):
		return "body " + quote(want.Body) + " → " + quote(got.Body)
	case extraJSON(want.Extra) != extraJSON(got.Extra):
		return "keys iris doesn't name " + extraJSON(want.Extra) + " → " + extraJSON(got.Extra)
	}
	return linesDifference(want.Lines, got.Lines)
}

// extraJSON is Extra as JSON, to compare its meaning: a value of `08` reads
// as a float and `8` as an int, the same number. A map's keys may be numbers
// or booleans, which JSON writes as text, so each key other than a string
// keeps its type in the text: 0 and 0.0 are two keys.
func extraJSON(extra map[string]any) string {
	b, err := jsonx.Marshal(textKeys(extra))
	if err != nil {
		return "unencodable: " + err.Error()
	}
	return string(b)
}

func textKeys(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			out[k] = textKeys(e)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			key, ok := k.(string)
			if !ok {
				key = fmt.Sprintf("%T %v", k, k)
			}
			out[key] = textKeys(e)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = textKeys(e)
		}
		return out
	}
	return v
}

func canonicalBody(body string) string {
	return strings.Trim(string(book.Canonicalize([]byte(body))), "\n")
}

func quote(s string) string { return "\"" + strings.ReplaceAll(s, "\n", `\n`) + "\"" }

// FuzzAmountRoundTrip checks I7 for amounts: an amount written at a scale
// reads back as itself.
func FuzzAmountRoundTrip(f *testing.F) {
	for _, minor := range []int64{0, 1, -1, 5, -5, 50, 1234, -1234, 100_000, math.MaxInt64, math.MinInt64, math.MinInt64 + 1} {
		for _, scale := range []uint8{0, 2, 3, 18} {
			f.Add(minor, scale)
		}
	}
	f.Fuzz(func(t *testing.T, minor int64, rawScale uint8) {
		scale := int(rawScale) % (book.MaxAmountScale + 1)
		text := book.FormatDecimalAmount(minor, scale)
		got, err := book.ParseDecimalAmount(text, scale)
		if err != nil || got != minor {
			t.Fatalf("%d at scale %d wrote %q, read back %d (%v)", minor, scale, text, got, err)
		}
	})
}

// FuzzAmountText checks I7 and I10 for amount text: reading never panics,
// and whatever reads writes back in a form that reads as the same amount.
func FuzzAmountText(f *testing.F) {
	for _, text := range []string{"", "0", "12", "12.3", "12.34", "12.345", "-0.05", "+7", ".5", "5.", "1e3", "١٢", " 9 ",
		"99999999999999999999", "9223372036854775807", "-9223372036854775808", "0.000000000000000001"} {
		for _, scale := range []uint8{0, 2, 3, 18} {
			f.Add(text, scale)
		}
	}
	f.Fuzz(func(t *testing.T, text string, rawScale uint8) {
		scale := int(rawScale) % (book.MaxAmountScale + 1)
		minor, err := book.ParseDecimalAmount(text, scale)
		if err != nil {
			return
		}
		written := book.FormatDecimalAmount(minor, scale)
		if again, err := book.ParseDecimalAmount(written, scale); err != nil || again != minor {
			t.Fatalf("%q at scale %d read as %d, wrote %q, read back %d (%v)", text, scale, minor, written, again, err)
		}
	})
}

// FuzzReadJournal checks I10 for journal files: any bytes either read or are
// refused, never a panic. A journal that reads also writes, and the written
// file reads back with the same lines (I7).
func FuzzReadJournal(f *testing.F) {
	for _, seed := range testgen.Seeds(20) {
		s := testgen.NewSource(seed)
		scale := testgen.Pick(s, scales)
		j := testgen.NewJournal(s, testgen.Chart(s), 0)
		testgen.Quantities(s, &j)
		if written, err := book.SerializeJournal(j, scale, testgen.Units); err == nil {
			f.Add(written, uint8(scale))
		}
	}
	for _, path := range fixtures(f, journalFile) {
		f.Add(readFile(f, path), uint8(2))
		f.Add(readFile(f, path), uint8(0))
	}
	// A line naming both sides, and a negative amount: both read, so a
	// rewrite must keep them for validate to refuse.
	f.Add([]byte("---\nlines:\n  - account: Assets:Cash\n    debit: 5\n    credit: 5\n  - account: Income\n    credit: -5\n---\n"), uint8(2))
	f.Add([]byte("---\nlines: [\n---\n"), uint8(2))
	f.Add([]byte("---\n---\n"), uint8(2))
	f.Add([]byte("no frontmatter"), uint8(2))
	f.Fuzz(func(t *testing.T, content []byte, rawScale uint8) {
		scale := int(rawScale) % (book.MaxAmountScale + 1)
		const path = "journals/2026-01/fuzz.md"
		j, err := book.ParseJournalBytes(path, content, scale, testgen.Units)
		if err != nil {
			return
		}
		written, err := book.SerializeJournal(j, scale, testgen.Units)
		if err != nil {
			t.Fatalf("a journal that reads doesn't write: %v", err)
		}
		again, err := book.ParseJournalBytes(path, written, scale, testgen.Units)
		if err != nil {
			t.Fatalf("a written journal doesn't read: %v\n%s", err, written)
		}
		if diff := linesDifference(j.Lines, again.Lines); diff != "" {
			t.Fatalf("%s changed through a write:\n%s", diff, written)
		}
		if extraJSON(j.Extra) != extraJSON(again.Extra) {
			t.Fatalf("keys iris doesn't name changed through a write: %s → %s\n%s", extraJSON(j.Extra), extraJSON(again.Extra), written)
		}
	})
}

// linesDifference names the first line that differs, comparing Extra as
// JSON.
func linesDifference(want, got []book.JournalLine) string {
	if len(want) != len(got) {
		return "the line count"
	}
	for i := range want {
		w, g := want[i], got[i]
		wantExtra, gotExtra := extraJSON(w.Extra), extraJSON(g.Extra)
		w.Extra, g.Extra = nil, nil
		if !reflect.DeepEqual(w, g) || wantExtra != gotExtra {
			return fmt.Sprintf("line %d: %+v %s → %+v %s", i+1, w, wantExtra, g, gotExtra)
		}
	}
	return ""
}

// readers are the book's other file readers, chosen by the fuzz input's
// first byte. A reader may refuse its input but must never panic (I10). A
// file iris also writes must, once read, write and read back the same (I7):
// rewrite returns what changed, or "".
var readers = []struct {
	name    string
	read    func([]byte) error
	rewrite func(*testing.T, []byte) string
}{
	{"config/book.yaml", func(b []byte) error { _, err := book.ParseConfigBytes(b); return err }, rewriteConfig},
	{"config/chart-of-accounts.yaml", func(b []byte) error { _, err := book.ParseChartBytes(b); return err }, nil},
	{"config/rules.yaml", func(b []byte) error { _, err := book.ParseRulesBytes(b); return err }, nil},
	{"assets", func(b []byte) error { _, err := book.ParseAssetBytes("assets/2026/fuzz.md", b, 2); return err }, rewriteAsset},
	{"filings", func(b []byte) error { _, err := book.ParseFilingBytes("filings/2026/fuzz.yaml", b); return err }, rewriteFiling},
	{"prior year", func(b []byte) error { _, err := book.ParsePriorYearBytes(b, 2); return err }, rewritePriorYear},
	{"balance assertions", func(b []byte) error { _, err := book.ParseBalanceAssertionsBytes(b); return err }, nil},
	{"statement layout", func(b []byte) error { _, err := book.ParseStatementLayout(b); return err }, nil},
	{"transport config", func(b []byte) error { _, err := book.ParseTransportConfigBytes(b); return err }, nil},
	{"document", func(b []byte) error { _, err := book.ParseDocument("journals/2026-01/fuzz.md", b); return err }, nil},
	{"frontmatter", func(b []byte) error { _, _, err := book.SplitFrontmatter(b); return err }, nil},
}

// FuzzReadBookFiles checks I10 for the book's other files.
func FuzzReadBookFiles(f *testing.F) {
	chart, err := yaml.Marshal(testgen.Chart(testgen.NewSource(nil)))
	if err != nil {
		f.Fatal(err)
	}
	seeds := [][]byte{
		[]byte("schema_version: 1\nname: Example\nregion: US\ncurrency: USD\nscale: 2\nfiscal_start_month: 1\nfiscal_year: 2026\n"),
		chart,
		[]byte("schema_version: 1\ncategorization: []\n"),
		[]byte("a: &x [*x, *x]\n"),
		[]byte("- - - - - - - -\n"),
		{},
	}
	for _, path := range fixtures(f, bookFile) {
		seeds = append(seeds, readFile(f, path))
	}
	for i := range readers {
		for _, seed := range seeds {
			f.Add(uint8(i), seed)
		}
	}
	f.Fuzz(func(t *testing.T, which uint8, content []byte) {
		r := readers[int(which)%len(readers)]
		defer func() {
			if p := recover(); p != nil {
				t.Fatalf("%s reader panicked: %v", r.name, p)
			}
		}()
		if r.read(content) != nil || r.rewrite == nil {
			return
		}
		if diff := r.rewrite(t, content); diff != "" {
			t.Fatalf("%s changed through a write: %s", r.name, diff)
		}
	})
}

func rewriteConfig(t *testing.T, content []byte) string {
	c, _ := book.ParseConfigBytes(content)
	written := configFile(t, c)
	again, err := book.ParseConfigBytes(written)
	if err != nil {
		return fmt.Sprintf("the written file doesn't read: %v\n%s", err, written)
	}
	return differs(c, again)
}

func rewriteAsset(t *testing.T, content []byte) string {
	a, _ := book.ParseAssetBytes("assets/2026/fuzz.md", content, 2)
	written, err := book.SerializeAsset(a, 2)
	if err != nil {
		return "it doesn't write: " + err.Error()
	}
	again, err := book.ParseAssetBytes("assets/2026/fuzz.md", written, 2)
	if err != nil {
		return fmt.Sprintf("the written file doesn't read: %v\n%s", err, written)
	}
	return assetDifference(a, again)
}

func rewriteFiling(t *testing.T, content []byte) string {
	f, _ := book.ParseFilingBytes("filings/2026/fuzz.yaml", content)
	written, err := book.SerializeFiling(f)
	if err != nil {
		return "it doesn't write: " + err.Error()
	}
	again, err := book.ParseFilingBytes("filings/2026/fuzz.yaml", written)
	if err != nil {
		return fmt.Sprintf("the written file doesn't read: %v\n%s", err, written)
	}
	return filingDifference(f, again)
}

func rewritePriorYear(t *testing.T, content []byte) string {
	p, _ := book.ParsePriorYearBytes(content, 2)
	written, err := book.MarshalPriorYear(p, 2)
	if err != nil {
		return "it doesn't write: " + err.Error()
	}
	again, err := book.ParsePriorYearBytes(written, 2)
	if err != nil {
		return fmt.Sprintf("the written file doesn't read: %v\n%s", err, written)
	}
	// An earlier version's file is written at the current one.
	p.SchemaVersion = again.SchemaVersion
	return differs(p, again)
}

// fixtures returns the files of this module's test books whose path below
// a testdata folder matches pattern, as seeds. The vendored packages and
// saved fuzz inputs are left out.
func fixtures(f *testing.F, pattern *regexp.Regexp) []string {
	var out []string
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && (path == "../overlays" || d.Name() == "fuzz" || d.Name() == "node_modules"):
			return filepath.SkipDir
		case !d.IsDir() && strings.Contains(filepath.ToSlash(path), "/testdata/") && pattern.MatchString(filepath.ToSlash(path)):
			out = append(out, path)
		}
		return nil
	})
	if err != nil {
		f.Fatal(err)
	}
	return out
}

func readFile(f *testing.F, path string) []byte {
	b, err := os.ReadFile(path)
	if err != nil {
		f.Fatal(err)
	}
	return b
}
