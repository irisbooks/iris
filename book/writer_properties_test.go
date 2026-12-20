package book_test

// Round-trip properties for the writers beside the journal's (TESTING.md
// I7): assets, config/book.yaml, filings and the prior-year file. Each
// generates a record, writes it as iris does, reads it back and expects the
// same record, then writes what it read and expects the same bytes.

import (
	"bytes"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/testgen"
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
		Scale:            s.Intn(book.MaxAmountScale + 1),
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
		u := book.UnitDef{Symbol: name("BTC", "SHARE", "FUND-A")(s), Scale: s.Intn(book.MaxAmountScale + 1), Name: maybe(s, testgen.Text)}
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
		carried, err := book.WithOpeningInventory(written, next)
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
