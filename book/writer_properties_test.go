package book_test

// Round-trip properties for the writers beside the journal's (TESTING.md
// I7): assets, config/book.yaml, filings and the prior-year file. Each
// generates a record, writes it as iris does, reads it back and expects the
// same record, then writes what it read and expects the same bytes.

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookedit"
	"github.com/irisbooks/iris/internal/testgen"
	"github.com/irisbooks/iris/jsonx"
)

// maybe returns gen's value about half the time, and the zero value
// otherwise: the optional fields a record leaves out.
func maybe[T any](s *testgen.Source, gen func(*testgen.Source) T) T {
	if s.Chance(2) {
		var zero T
		return zero
	}
	return gen(s)
}

func date(s *testgen.Source) book.Date {
	return book.NewDate(2020+s.Intn(8), time.Month(1+s.Intn(12)), 1+s.Intn(28))
}

// name is a realistic value most of the time, and YAML-hostile text
// otherwise.
func name(realistic ...string) func(*testgen.Source) string {
	return func(s *testgen.Source) string {
		if s.Chance(3) {
			return testgen.Text(s)
		}
		return testgen.Pick(s, realistic)
	}
}

var account = name("Assets:Equipment", "Expenses:Depreciation", "Assets:AccumulatedDepreciation", "資産:工具器具備品")

func amount(s *testgen.Source) int64 {
	if s.Chance(8) {
		return 0
	}
	return testgen.Amount(s)
}

func recipeSource(s *testgen.Source) book.RecipeSource {
	r := book.RecipeSource{
		Overlay:  name("example@2026.1.0", "example-assets@1.2.3")(s),
		Recipe:   name("depreciation", "summary")(s),
		Bindings: s.Intn(4),
		Params:   testgen.Extra(s),
	}
	if s.Chance(2) {
		r.Primitives = map[string]int{testgen.Pick(s, []string{"declining_table", "round"}): 1 + s.Intn(3)}
	}
	if s.Chance(4) {
		r.InventoryPolicies = map[string]map[string]any{testgen.Text(s): testgen.Extra(s)}
	}
	if s.Chance(3) {
		r.JournalPaths = name("by-date", "by-month")(s)
	}
	return r
}

func newAsset(s *testgen.Source) book.Asset {
	a := book.Asset{
		SchemaVersion:                  1,
		Name:                           name("Laptop", "Delivery van", "サンプル機械")(s),
		Category:                       maybe(s, name("equipment.computer", "vehicle")),
		AcquisitionDate:                date(s),
		AcquisitionCost:                amount(s),
		SalvageValue:                   amount(s),
		UsefulLifeMonths:               s.Intn(121),
		Method:                         book.AssetMethod(name("straight_line", "declining_balance", "expensed")(s)),
		AssetAccount:                   maybe(s, account),
		DepreciationExpenseAccount:     maybe(s, account),
		AccumulatedDepreciationAccount: maybe(s, account),
		AcquisitionJournal:             maybe(s, name("[[2026-04-15-laptop]]")),
		Body:                           testgen.Body(s),
		FilePath:                       "assets/2026/generated.md",
	}
	for range s.Intn(4) {
		a.Schedule = append(a.Schedule, book.ScheduleRow{Period: book.NewMonth(2020+s.Intn(8), time.Month(1+s.Intn(12))), Amount: amount(s)})
	}
	if s.Chance(3) {
		source := recipeSource(s)
		a.ScheduleSource = &source
	}
	if s.Chance(3) {
		a.Disposal = &book.Disposal{Date: date(s), Proceeds: amount(s), Journal: maybe(s, name("[[2026-12-01-sale]]"))}
	}
	if s.Chance(4) {
		a.Extra = testgen.Extra(s)
	}
	return a
}

// FuzzAssetRoundTrip checks I7 for assets, which `iris validate --apply`
// rewrites to record a package's schedule.
func FuzzAssetRoundTrip(f *testing.F) {
	for _, seed := range testgen.Seeds(seedCount) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		s := testgen.NewSource(data)
		scale := testgen.Pick(s, scales)
		a := newAsset(s)
		written, err := book.SerializeAsset(a, scale)
		if err != nil {
			t.Fatalf("write: %v", err)
		}
		read, err := book.ParseAssetBytes(a.FilePath, written, scale)
		if err != nil {
			t.Fatalf("read back: %v\n%s", err, written)
		}
		if diff := assetDifference(a, read); diff != "" {
			t.Fatalf("read back a different asset: %s\n%s", diff, written)
		}
		again, err := book.SerializeAsset(read, scale)
		if err != nil {
			t.Fatalf("rewrite: %v", err)
		}
		if !bytes.Equal(again, written) {
			t.Fatalf("rewriting changed the file:\n%s\n---- became ----\n%s", written, again)
		}
	})
}

func assetDifference(want, got book.Asset) string {
	if canonicalBody(want.Body) != canonicalBody(got.Body) {
		return "body " + quote(want.Body) + " → " + quote(got.Body)
	}
	want.Body, got.Body = "", ""
	return differs(want, got)
}

// differs names the first field where got differs from want, or returns "".
// An empty list or map is the same as an absent one (no writer writes
// either), times compare as instants, and maps of keys iris doesn't name
// compare by meaning (extraJSON).
func differs(want, got any) string {
	return difference("", reflect.ValueOf(want), reflect.ValueOf(got))
}

var timeType = reflect.TypeFor[time.Time]()

func difference(path string, w, g reflect.Value) string {
	if !w.IsValid() || !g.IsValid() {
		if w.IsValid() != g.IsValid() {
			return path + ": present on one side only"
		}
		return ""
	}
	if w.Type() == timeType {
		if !w.Interface().(time.Time).Equal(g.Interface().(time.Time)) {
			return fmt.Sprintf("%s: %v → %v", path, w.Interface(), g.Interface())
		}
		return ""
	}
	switch w.Kind() {
	case reflect.Pointer, reflect.Interface:
		if w.IsNil() || g.IsNil() {
			if w.IsNil() != g.IsNil() {
				return fmt.Sprintf("%s: %v → %v", path, w.Interface(), g.Interface())
			}
			return ""
		}
		if w.Kind() == reflect.Interface && w.Elem().Type() != g.Elem().Type() {
			return fmt.Sprintf("%s: %#v → %#v", path, w.Interface(), g.Interface())
		}
		return difference(path, w.Elem(), g.Elem())
	case reflect.Struct:
		for i := range w.NumField() {
			if d := difference(path+"."+w.Type().Field(i).Name, w.Field(i), g.Field(i)); d != "" {
				return d
			}
		}
		return ""
	case reflect.Slice:
		if w.Len() != g.Len() {
			return fmt.Sprintf("%s: %d items → %d", path, w.Len(), g.Len())
		}
		for i := range w.Len() {
			if d := difference(fmt.Sprintf("%s[%d]", path, i), w.Index(i), g.Index(i)); d != "" {
				return d
			}
		}
		return ""
	case reflect.Map:
		if w.Type().Elem().Kind() == reflect.Interface {
			wj, gj := extraJSON(asExtra(w)), extraJSON(asExtra(g))
			if wj != gj {
				return fmt.Sprintf("%s: %s → %s", path, wj, gj)
			}
			return ""
		}
		if w.Len() != g.Len() {
			return fmt.Sprintf("%s: %d keys → %d", path, w.Len(), g.Len())
		}
		for it := w.MapRange(); it.Next(); {
			if d := difference(fmt.Sprintf("%s[%v]", path, it.Key()), it.Value(), g.MapIndex(it.Key())); d != "" {
				return d
			}
		}
		return ""
	}
	if !reflect.DeepEqual(w.Interface(), g.Interface()) {
		return fmt.Sprintf("%s: %q → %q", path, fmt.Sprint(w.Interface()), fmt.Sprint(g.Interface()))
	}
	return ""
}

// asExtra reads a map of values iris doesn't name for extraJSON.
func asExtra(m reflect.Value) map[string]any {
	out := map[string]any{}
	for it := m.MapRange(); it.Next(); {
		out[fmt.Sprint(it.Key())] = it.Value().Interface()
	}
	return out
}

func timestamp(s *testgen.Source) time.Time {
	return time.Date(2020+s.Intn(8), time.Month(1+s.Intn(12)), 1+s.Intn(28), s.Intn(24), s.Intn(60), s.Intn(60), testgen.Pick(s, []int{0, 0, 123_000_000, 1}), time.UTC)
}

func optionalMinor(s *testgen.Source) *int64 {
	if s.Chance(3) {
		return nil
	}
	v := amount(s)
	return &v
}

func opening(s *testgen.Source, units []string) book.InventoryOpening {
	o := book.InventoryOpening{
		Account:              name("Assets:Investments", "Assets:Crypto")(s),
		Unit:                 testgen.Pick(s, units),
		Method:               maybe(s, name("fifo", "specific", "moving-average")),
		Quantity:             1 + s.Int64n(testgen.Pick(s, []int64{10, 1_000_000_000_000})),
		CarryingValueMinor:   optionalMinor(s),
		AcquisitionCostMinor: optionalMinor(s),
	}
	for i := range s.Intn(3) {
		o.Lots = append(o.Lots, book.InventoryOpeningLot{ID: name(fmt.Sprintf("lot-%d", i))(s), Date: date(s), Quantity: 1 + s.Int64n(1000), CostMinor: amount(s)})
	}
	if s.Chance(4) {
		o.AllocationCostMinor = optionalMinor(s)
		o.AllocationPolicy = name("by-quantity")(s)
	}
	return o
}

func newConfig(s *testgen.Source) book.Config {
	c := book.Config{
		SchemaVersion:    1,
		BookID:           maybe(s, name("bk_01JEXAMPLE", "local-2f9c")),
		Name:             name("Example Store", "サンプル商店")(s),
		Region:           name("US", "JP", "GB")(s),
		Language:         name("en", "ja")(s),
		Currency:         name("USD", "JPY", "EUR")(s),
		Scale:            s.Intn(book.MaxCurrencyScale + 1),
		FiscalStartMonth: 1 + s.Intn(12),
		CreatedAt:        timestamp(s),
	}
	if s.Chance(2) {
		c.FiscalYear = 2020 + s.Intn(8)
	}
	switch s.Intn(3) {
	case 1:
		c.Overlay = name("example@2026.1.0")(s)
	case 2:
		for range 1 + s.Intn(2) {
			c.Overlays = append(c.Overlays, name("example@2026.1.0", "example-assets@1.2.3")(s))
		}
	}
	if s.Chance(3) {
		strict := s.Chance(2)
		c.StrictAccounts = &strict
	}
	units := []string{"EUR"}
	for range s.Intn(3) {
		u := book.UnitDef{Symbol: name("BTC", "SHARE", "FUND-A")(s), Scale: s.Intn(book.MaxUnitScale + 1), Name: maybe(s, testgen.Text)}
		c.Units = append(c.Units, u)
		units = append(units, u.Symbol)
	}
	for range s.Intn(3) {
		c.OpeningInventory = append(c.OpeningInventory, opening(s, units))
	}
	if s.Chance(6) {
		c.Archive = &book.ArchiveMarker{ArchivedAt: timestamp(s), SourceBookID: name("bk_01JEXAMPLE")(s), FiscalYear: 2020 + s.Intn(8), Locked: s.Chance(2)}
	}
	if s.Chance(4) {
		c.Extra = testgen.Extra(s)
	}
	return c
}

// configFile is book.yaml as `iris init` and the cloud's new books write
// it.
func configFile(t *testing.T, c book.Config) []byte {
	t.Helper()
	files, err := book.SeedFiles(c, "")
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	for _, file := range files {
		if file.Path == book.FileBook {
			return file.Content
		}
	}
	t.Fatal("no book.yaml written")
	return nil
}

// FuzzConfigRoundTrip checks I7 for config/book.yaml: as `iris init`
// writes it, and with opening_inventory replaced as `iris yearend` writes
// the next book's.
func FuzzConfigRoundTrip(f *testing.F) {
	for _, seed := range testgen.Seeds(seedCount) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		s := testgen.NewSource(data)
		c := newConfig(s)
		written := configFile(t, c)
		read, err := book.ParseConfigBytes(written)
		if err != nil {
			t.Fatalf("read back: %v\n%s", err, written)
		}
		if diff := configDifference(c, read); diff != "" {
			t.Fatalf("read back a different config: %s\n%s", diff, written)
		}
		if again := configFile(t, read); !bytes.Equal(again, written) {
			t.Fatalf("rewriting changed the file:\n%s\n---- became ----\n%s", written, again)
		}

		// The next book's opening inventory, in the decimal form, at the
		// file's own scales.
		units := []string{"EUR"}
		for _, u := range c.Units {
			units = append(units, u.Symbol)
		}
		var next []book.InventoryOpening
		for range s.Intn(3) {
			next = append(next, opening(s, units))
		}
		carried, err := bookedit.WithOpeningInventory(written, next)
		if err != nil {
			t.Fatalf("write opening inventory: %v\n%s", err, written)
		}
		read, err = book.ParseConfigBytes(carried)
		if err != nil {
			t.Fatalf("read back the opening inventory: %v\n%s", err, carried)
		}
		want := c
		want.OpeningInventory = next
		if diff := configDifference(want, read); diff != "" {
			t.Fatalf("read back a different opening inventory: %s\n%s", diff, carried)
		}
	})
}

func configDifference(want, got book.Config) string { return differs(want, got) }

// wholeNumberReaders are the files with whole-number fields, each with its
// reader and the paths of those fields.
var wholeNumberReaders = []struct {
	name  string
	write func(*testing.T, *testgen.Source) []byte
	read  func([]byte) error
	paths []string
}{
	{"config/book.yaml", func(t *testing.T, s *testgen.Source) []byte { return configFile(t, newConfig(s)) },
		func(b []byte) error { _, err := book.ParseConfigBytes(b); return err },
		[]string{"schema_version", "scale", "fiscal_start_month", "fiscal_year", "units.*.scale", "archive.fiscal_year"}},
	{"asset", func(t *testing.T, s *testgen.Source) []byte { return writeAsset(t, s, testgen.Pick(s, scales)) },
		func(b []byte) error { _, err := book.ParseAssetBytes("assets/2026/x.md", b, 3); return err },
		[]string{"schema_version", "useful_life_months", "schedule_source.bindings", "schedule_source.primitives.*"}},
	{"journal", func(t *testing.T, s *testgen.Source) []byte { return writeJournal(t, s, 3) },
		func(b []byte) error {
			_, err := book.ParseJournalTemplateBytes("journals/2026-01/x.md", b, 3, testgen.Units)
			return err
		},
		[]string{"schema_version"}},
	{"filing", func(t *testing.T, s *testgen.Source) []byte {
		written, err := book.SerializeFiling(newFiling(s))
		if err != nil {
			t.Fatal(err)
		}
		return written
	},
		func(b []byte) error { _, err := book.ParseFilingBytes("filings/2026/x.yaml", b); return err },
		[]string{"schema_version", "source.bindings", "source.primitives.*"}},
	{"prior year", func(t *testing.T, s *testgen.Source) []byte { return writePriorYear(t, s, 3) },
		func(b []byte) error { _, err := book.ParsePriorYearBytes(b, 3); return err },
		[]string{"schema_version", "fiscal_year"}},
	{"chart", func(t *testing.T, s *testgen.Source) []byte {
		written, err := yaml.Marshal(testgen.Chart(s))
		if err != nil {
			t.Fatal(err)
		}
		return written
	},
		func(b []byte) error { _, err := book.ParseChartBytes(b); return err },
		[]string{"schema_version"}},
}

// FuzzWholeNumbers checks I10 for whole-number fields (a year, a month, a
// scale, a useful life, a schema version): a fractional number in one is
// refused, never read as the whole number below it.
func FuzzWholeNumbers(f *testing.F) {
	for _, seed := range testgen.Seeds(seedCount) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		s := testgen.NewSource(data)
		r := testgen.Pick(s, wholeNumberReaders)
		written := r.write(t, s)
		if err := r.read(written); err != nil {
			t.Fatalf("%s: the written file doesn't read: %v\n%s", r.name, err, written)
		}
		var was string
		changed, found := editScalar(t, written, r.paths, func(n *yaml.Node) {
			was = n.Value
			n.Value, n.Tag, n.Style = n.Value+testgen.Pick(s, []string{".5", ".9", ".0", ".25"}), "!!float", 0
		}, s)
		if found && r.read(changed) == nil {
			t.Fatalf("%s read %s with a fraction added:\n%s", r.name, was, changed)
		}
	})
}

// FuzzConfigIdentityEdits checks I7 for the edits to a book.yaml a person
// may have written by hand: NextYearConfig (the next book's identity, year
// and creation time) and WithBookID read back as what they set, with every
// other value as it was, whether a key is quoted, a value folded, written
// on the next line or followed by a comment.
func FuzzConfigIdentityEdits(f *testing.F) {
	for _, seed := range testgen.Seeds(seedCount) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		s := testgen.NewSource(data)
		c := newConfig(s)
		written := respell(t, s, configFile(t, c))
		if read, err := book.ParseConfigBytes(written); err != nil || configDifference(c, read) != "" {
			t.Fatalf("respelling changed the file (%v):\n%s", err, written)
		}
		id := name("lb_01jnew", "bk_01JNEW", "local id: 2")(s)
		at := time.Date(2031, time.Month(1+s.Intn(12)), 1+s.Intn(28), s.Intn(24), 0, 0, 0, time.UTC)

		next, err := bookedit.NextYearConfig(written, id, 2031, at)
		if err != nil {
			t.Fatalf("next year: %v\n%s", err, written)
		}
		want := c
		want.BookID, want.FiscalYear, want.CreatedAt = id, 2031, at
		if got, err := book.ParseConfigBytes(next); err != nil || configDifference(want, got) != "" {
			t.Fatalf("the next year's config reads as another (%v, %s):\n%s\n---- became ----\n%s", err, configDifference(want, got), written, next)
		}

		relinked, err := bookedit.WithBookID(written, id)
		if err != nil {
			t.Fatalf("book id: %v\n%s", err, written)
		}
		want = c
		want.BookID = id
		if got, err := book.ParseConfigBytes(relinked); err != nil || configDifference(want, got) != "" {
			t.Fatalf("the relinked config reads as another (%v, %s):\n%s\n---- became ----\n%s", err, configDifference(want, got), written, relinked)
		}
	})
}

// respell writes a book.yaml's top-level entries as a person might: keys
// sometimes quoted, scalars on the next line, text folded, literal or
// quoted across lines, with comments and blank lines between entries and
// after values. Every value reads as before.
func respell(t *testing.T, s *testgen.Source, written []byte) []byte {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal(written, &doc); err != nil {
		t.Fatal(err)
	}
	root := doc.Content[0]
	var b strings.Builder
	for i := 0; i+1 < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		if s.Chance(4) {
			b.WriteString("# a note\n")
		}
		if s.Chance(6) {
			b.WriteString("\n")
		}
		key := testgen.Pick(s, []string{k.Value, `"` + k.Value + `"`, "'" + k.Value + "'", k.Value + " "})
		text := v.Value
		quoted, err := jsonx.Marshal(text)
		if err != nil {
			t.Fatal(err)
		}
		plainText := v.Kind == yaml.ScalarNode && v.ShortTag() == "!!str" && text != "" && text == strings.TrimSpace(text) && !strings.Contains(text, "\n")
		switch {
		case plainText && s.Chance(2):
			switch s.Intn(5) {
			case 0:
				fmt.Fprintf(&b, "%s:\n  %s\n", key, quoted)
			case 1:
				fmt.Fprintf(&b, "%s: >-\n  %s\n", key, text)
			case 2:
				fmt.Fprintf(&b, "%s: |-\n  %s\n", key, text)
			case 3:
				fmt.Fprintf(&b, "%s: %s # a note\n", key, quoted)
			default:
				// A double-quoted line break folds to a space, and the
				// white space around it is dropped.
				first, rest, found := strings.Cut(text, " ")
				if !found || strings.TrimRight(first, " \t") != first || strings.TrimLeft(rest, " \t") != rest {
					fmt.Fprintf(&b, "%s: %s\n", key, quoted)
					break
				}
				a, _ := jsonx.Marshal(first)
				z, _ := jsonx.Marshal(rest)
				fmt.Fprintf(&b, "%s: %s\n  %s\n", key, a[:len(a)-1], z[1:])
			}
		case v.Kind == yaml.ScalarNode && s.Chance(3):
			value, err := yaml.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&b, "%s:\n  %s", key, value)
		default:
			entry, err := yaml.Marshal(&yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!str", Value: "KEY"}, v}})
			if err != nil {
				t.Fatal(err)
			}
			b.WriteString(key + strings.TrimPrefix(string(entry), "KEY"))
		}
	}
	if s.Chance(3) {
		b.WriteString("# the end\n")
	}
	return []byte(b.String())
}

func newFiling(s *testgen.Source) book.Filing {
	from := date(s)
	return book.Filing{
		SchemaVersion: 1,
		Filing:        name("summary", "annual-return")(s),
		Period:        book.FilingPeriod{From: from, To: book.Date{Time: from.AddDate(0, 1+s.Intn(12), -1)}},
		Source:        recipeSource(s),
		Figures:       testgen.Extra(s),
		Body:          testgen.Body(s),
		FilePath:      "filings/2026/generated.md",
	}
}

// FuzzFilingRoundTrip checks I7 for filings, which a package's filing
// recipe writes.
func FuzzFilingRoundTrip(f *testing.F) {
	for _, seed := range testgen.Seeds(seedCount) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		filing := newFiling(testgen.NewSource(data))
		written, err := book.SerializeFiling(filing)
		if err != nil {
			t.Fatalf("write: %v", err)
		}
		read, err := book.ParseFilingBytes(filing.FilePath, written)
		if err != nil {
			t.Fatalf("read back: %v\n%s", err, written)
		}
		if diff := filingDifference(filing, read); diff != "" {
			t.Fatalf("read back a different filing: %s\n%s", diff, written)
		}
		again, err := book.SerializeFiling(read)
		if err != nil {
			t.Fatalf("rewrite: %v", err)
		}
		if !bytes.Equal(again, written) {
			t.Fatalf("rewriting changed the file:\n%s\n---- became ----\n%s", written, again)
		}
	})
}

func filingDifference(want, got book.Filing) string {
	if canonicalBody(want.Body) != canonicalBody(got.Body) {
		return "body " + quote(want.Body) + " → " + quote(got.Body)
	}
	want.Body, got.Body = "", ""
	return differs(want, got)
}

func newPriorYear(s *testgen.Source) book.PriorYear {
	start := 1 + s.Intn(12)
	from := time.Date(2025, time.Month(start), 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(1, 0, -1)
	p := book.PriorYear{SchemaVersion: book.PriorYearSchemaVersion, FiscalYear: 2025, From: book.Date{Time: from}, To: book.Date{Time: to}}
	seen := map[string]bool{}
	for range s.Intn(6) {
		a := book.PriorYearAccount{Account: name("Assets:Cash", "Income:Sales", "Expenses:Rent", "負債:未払金")(s), Type: book.AccountType(maybe(s, name("asset", "income", "expense", "liability", "equity")))}
		if a.Account == "" || seen[a.Account] {
			continue
		}
		seen[a.Account] = true
		if s.Chance(2) {
			a.Opening = book.PriorYearAmounts{Debit: amount(s), Credit: amount(s)}
		}
		for range s.Intn(4) {
			a.Months = append(a.Months, book.PriorYearMonth{Month: from.AddDate(0, s.Intn(12), 0).Format("2006-01"), Debit: amount(s), Credit: amount(s)})
		}
		p.Accounts = append(p.Accounts, a)
	}
	return p
}

// FuzzPriorYearRoundTrip checks I7 for the prior-year file `iris yearend`
// writes into the next book.
func FuzzPriorYearRoundTrip(f *testing.F) {
	for _, seed := range testgen.Seeds(seedCount) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		s := testgen.NewSource(data)
		scale := testgen.Pick(s, scales)
		p := newPriorYear(s)
		written, err := book.MarshalPriorYear(p, scale)
		if err != nil {
			t.Fatalf("write: %v", err)
		}
		read, err := book.ParsePriorYearBytes(written, scale)
		if err != nil {
			t.Fatalf("read back: %v\n%s", err, written)
		}
		if diff := differs(p, read); diff != "" {
			t.Fatalf("read back a different prior year: %s\n%s", diff, written)
		}
		again, err := book.MarshalPriorYear(read, scale)
		if err != nil {
			t.Fatalf("rewrite: %v", err)
		}
		if !bytes.Equal(again, written) {
			t.Fatalf("rewriting changed the file:\n%s\n---- became ----\n%s", written, again)
		}
	})
}
