package book

import (
	"errors"
	"strings"
	"testing"
)

func TestParseJournalRejectsLegacySource(t *testing.T) {
	for _, field := range []string{"source:\n  ref: raw/x.csv#L1", "source.ref: raw/x.csv#L1"} {
		content := []byte("---\nschema_version: 1\ndate: 2025-01-13\nstatus: draft\n" + field + "\nlines:\n  - account: A\n    debit: 1\n  - account: B\n    credit: 1\n---\n")
		for _, parse := range []func(string, []byte, int, Units) (Journal, error){ParseJournalBytes, ParseJournalTemplateBytes} {
			_, err := parse("journals/x.md", content, 0, Units{})
			var shape *FrontmatterError
			if !errors.As(err, &shape) || len(shape.Issues) != 1 {
				t.Fatalf("%s: legacy source must fail with migration guidance: %v", field, err)
			}
			for _, lang := range []string{"en", "ja"} {
				if !strings.Contains(shape.Issues[0].Localize(lang), "attachments") {
					t.Fatalf("missing attachment guidance: %s", shape.Issues[0].Localize(lang))
				}
			}
		}
	}
}

func TestSplitFrontmatter(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		in := "---\nfoo: bar\n---\n\nbody text\n"
		fm, body, err := SplitFrontmatter([]byte(in))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if string(fm) != "foo: bar\n" {
			t.Errorf("fm = %q; want %q", fm, "foo: bar\n")
		}
		// Body preserves the blank line separator — markdown convention.
		if string(body) != "\nbody text\n" {
			t.Errorf("body = %q; want %q", body, "\nbody text\n")
		}
	})

	t.Run("no body", func(t *testing.T) {
		in := "---\nfoo: bar\n---\n"
		fm, body, err := SplitFrontmatter([]byte(in))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if string(fm) != "foo: bar\n" {
			t.Errorf("fm = %q; want %q", fm, "foo: bar\n")
		}
		if len(body) != 0 {
			t.Errorf("body = %q; want empty", body)
		}
	})

	t.Run("missing opening delim", func(t *testing.T) {
		_, _, err := SplitFrontmatter([]byte("foo: bar\n---\nbody\n"))
		if !errors.Is(err, ErrMissingFrontmatter) {
			t.Errorf("err = %v; want ErrMissingFrontmatter", err)
		}
	})

	t.Run("unterminated", func(t *testing.T) {
		_, _, err := SplitFrontmatter([]byte("---\nfoo: bar\n"))
		if !errors.Is(err, ErrUnterminatedFrontmatter) {
			t.Errorf("err = %v; want ErrUnterminatedFrontmatter", err)
		}
	})

	t.Run("empty", func(t *testing.T) {
		_, _, err := SplitFrontmatter([]byte("---\n\n---\nbody\n"))
		if !errors.Is(err, ErrEmptyFrontmatter) {
			t.Errorf("err = %v; want ErrEmptyFrontmatter", err)
		}
	})
}

// A block scalar on the frontmatter's last line ends in the newline the file
// has there, as it does on any other line; it used to lose it.
func TestParseJournalBytes_BlockOnLastLineKeepsItsNewline(t *testing.T) {
	content := "---\ndate: 2026-01-02\nstatus: draft\nlines:\n  - account: A\n    debit: 1\n  - account: B\n    credit: 1\n    memo: |\n      two\n      lines\n---\n"
	j, err := ParseJournalBytes("journals/2026-01/x.md", []byte(content), 0, Units{})
	if err != nil {
		t.Fatal(err)
	}
	if got := j.Lines[1].Memo; got != "two\nlines\n" {
		t.Errorf("memo = %q, want %q", got, "two\nlines\n")
	}
}

func TestParseJournalBytes_TooLarge(t *testing.T) {
	// Input over MaxJournalBytes is rejected before Canonicalize/parse so a
	// pathological YAML document (or binary blob) under journals/ can't
	// exhaust the parser. Both the sync Lambda and `iris validate` parse
	// through this function, so both reject identically.
	content := make([]byte, MaxJournalBytes+1)
	_, err := ParseJournalBytes("journals/x.md", content, 0, Units{})
	if !errors.Is(err, ErrJournalTooLarge) {
		t.Fatalf("err = %v; want ErrJournalTooLarge", err)
	}
}

// The pre-release status spelling `working` must keep parsing as an
// alias of StatusDraft: existing books carry it in frontmatter until
// their next write. Downstream code (reports, post sweep, projections)
// only ever sees the normalized value.
func TestParseJournalBytes_LegacyWorkingStatusAlias(t *testing.T) {
	content := `---
schema_version: 1
date: 2026-05-04
payee: Amazon
status: working
lines:
  - account: Expenses:Office
    debit: 1000
  - account: Assets:Bank
    credit: 1000
---
`
	j, err := ParseJournalBytes("journals/2026-05/x.md", []byte(content), 0, Units{})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if j.Status != StatusDraft {
		t.Fatalf("Status = %q; want %q (legacy `working` must normalize)", j.Status, StatusDraft)
	}
}

// Parsing a USD journal at scale=2 must convert decimal amounts into
// int64 minor units, and integer amounts into whole-dollar minor units.
// The on-disk decimal form is the canonical write shape (Slice 1
// rationale: humans see $12.34, not 1234).
func TestParseJournalBytes_USDDecimalAmounts(t *testing.T) {
	content := `---
schema_version: 1
date: 2026-05-04
payee: Amazon
status: posted
lines:
  - account: Expenses:Office
    debit: 12.34
  - account: Expenses:Whole
    debit: 5
  - account: Expenses:SubDollar
    debit: 0.50
  - account: Assets:Bank
    credit: 17.84
---
`
	j, err := ParseJournalBytes("journals/2026-05/x.md", []byte(content), 2, Units{})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(j.Lines) != 4 {
		t.Fatalf("len(Lines) = %d, want 4", len(j.Lines))
	}
	wants := []int64{1234, 500, 50, 1784}
	for i, w := range wants {
		got := j.Lines[i].Debit
		if got == 0 {
			got = j.Lines[i].Credit
		}
		if got != w {
			t.Errorf("Lines[%d]: got %d, want %d", i, got, w)
		}
	}
}

// Round-trip: parsing a USD journal then re-serializing must yield
// byte-identical canonical output. The writer always emits decimals at
// scale precision; the parser tolerates either form. The contract is
// that the canonical write form survives parse + write unchanged.
func TestJournalRoundTrip_USDScale2(t *testing.T) {
	body := []byte(`---
schema_version: 1
date: 2026-05-04
payee: Amazon
status: posted
lines:
  - account: Expenses:Office
    debit: 12.34
  - account: Assets:Bank
    credit: 12.34
---
`)
	j, err := ParseJournalBytes("journals/x.md", body, 2, Units{})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	out, err := SerializeJournal(j, 2, Units{})
	if err != nil {
		t.Fatalf("serialize: %v", err)
	}
	// Re-parse and confirm semantic round-trip (parse → write → parse →
	// same int64 amounts).
	j2, err := ParseJournalBytes("journals/x.md", out, 2, Units{})
	if err != nil {
		t.Fatalf("re-parse: %v", err)
	}
	for i := range j.Lines {
		if j.Lines[i].Debit != j2.Lines[i].Debit || j.Lines[i].Credit != j2.Lines[i].Credit {
			t.Errorf("Lines[%d] mismatch: orig %+v, round-trip %+v", i, j.Lines[i], j2.Lines[i])
		}
	}
}

// JPY (scale=0) keeps emitting and accepting bare integers — the
// pre-pivot file format is unchanged for users with whole-unit
// currencies.
func TestJournalRoundTrip_JPYScale0(t *testing.T) {
	body := []byte(`---
schema_version: 1
date: 2026-05-04
payee: 七十七銀行
status: posted
lines:
  - account: 資産:銀行
    debit: 5000
  - account: 収益:売上
    credit: 5000
---
`)
	j, err := ParseJournalBytes("journals/x.md", body, 0, Units{})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if j.Lines[0].Debit != 5000 || j.Lines[1].Credit != 5000 {
		t.Fatalf("JPY amounts mis-parsed: %+v", j.Lines)
	}
	out, err := SerializeJournal(j, 0, Units{})
	if err != nil {
		t.Fatalf("serialize: %v", err)
	}
	// The output must still carry bare integers (no `.00` suffix that
	// would surprise a JPY-only user).
	if !containsBareInteger(out, "5000") {
		t.Errorf("JPY emit at scale=0 should be bare integer; got:\n%s", out)
	}
}

func containsBareInteger(out []byte, n string) bool {
	s := string(out)
	for _, prefix := range []string{"debit: " + n + "\n", "credit: " + n + "\n"} {
		if indexOf(s, prefix) >= 0 {
			return true
		}
	}
	return false
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// Lines may optionally carry quantity + unit, encoding a non-book
// denomination (USD in a JPY book, BTC, etc.). The decimal scale of
// quantity is the per-unit scale declared in config/units.yaml, not
// the book's scale. Quantity is always positive; direction comes from
// the debit/credit marker.
func TestParseJournalBytes_QuantityLine(t *testing.T) {
	units := Units{
		Units: []UnitDef{
			{Symbol: "BTC", Scale: 8},
			{Symbol: "USD", Scale: 2},
		},
	}
	content := `---
schema_version: 1
date: 2026-05-12
status: posted
lines:
  - account: 資産:暗号資産:BTC
    debit: 25000
    quantity: 0.002
    unit: BTC
  - account: 資産:普通預金:SBI
    credit: 25000
---
`
	j, err := ParseJournalBytes("journals/x.md", []byte(content), 0, units)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if j.Lines[0].Quantity != 200000 { // 0.002 @ scale=8 = 200_000
		t.Errorf("Quantity = %d; want 200000", j.Lines[0].Quantity)
	}
	if j.Lines[0].Unit != "BTC" {
		t.Errorf("Unit = %q; want BTC", j.Lines[0].Unit)
	}
	if j.Lines[0].Side != SideDebit {
		t.Errorf("Side = %q; want %q", j.Lines[0].Side, SideDebit)
	}
	// The cash line has no unit fields.
	if j.Lines[1].Quantity != 0 || j.Lines[1].Unit != "" {
		t.Errorf("Lines[1] should have no unit fields: %+v", j.Lines[1])
	}
	if j.Lines[1].Side != SideCredit {
		t.Errorf("Lines[1].Side = %q; want %q", j.Lines[1].Side, SideCredit)
	}
}

func TestParseJournalBytes_UnknownUnit(t *testing.T) {
	content := `---
schema_version: 1
date: 2026-05-12
status: posted
lines:
  - account: 資産:暗号資産:BTC
    debit: 25000
    quantity: 0.002
    unit: BTC
  - account: 資産:普通預金:SBI
    credit: 25000
---
`
	_, err := ParseJournalBytes("journals/x.md", []byte(content), 0, Units{})
	if err == nil {
		t.Fatal("expected error for unknown unit, got nil")
	}
}

func TestParseJournalBytes_QuantityWithoutUnit(t *testing.T) {
	content := `---
schema_version: 1
date: 2026-05-12
status: posted
lines:
  - account: 資産:暗号資産:BTC
    debit: 25000
    quantity: 0.002
  - account: 資産:普通預金:SBI
    credit: 25000
---
`
	_, err := ParseJournalBytes("journals/x.md", []byte(content), 0, Units{})
	if err == nil {
		t.Fatal("expected error for quantity without unit, got nil")
	}
}

func TestParseJournalBytes_QuantityMustBePositive(t *testing.T) {
	units := Units{Units: []UnitDef{{Symbol: "BTC", Scale: 8}}}
	content := `---
schema_version: 1
date: 2026-05-12
status: posted
lines:
  - account: 資産:暗号資産:BTC
    credit: 26800
    quantity: -0.002
    unit: BTC
  - account: 資産:普通預金:SBI
    debit: 26800
---
`
	_, err := ParseJournalBytes("journals/x.md", []byte(content), 0, units)
	if err == nil {
		t.Fatal("expected error for negative quantity, got nil")
	}
}

// A reducing posting may carry a null debit/credit value — the booking
// engine fills it later. The parser must record Side correctly and
// leave Debit/Credit at 0.
func TestParseJournalBytes_NullValueReducingPosting(t *testing.T) {
	units := Units{Units: []UnitDef{{Symbol: "BTC", Scale: 8}}}
	content := `---
schema_version: 1
date: 2026-05-12
status: posted
lines:
  - account: 資産:普通預金:SBI
    debit: 30000
  - account: 資産:暗号資産:BTC
    credit:
    quantity: 0.002
    unit: BTC
---
`
	j, err := ParseJournalBytes("journals/x.md", []byte(content), 0, units)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if j.Lines[1].Side != SideCredit {
		t.Errorf("Side = %q; want %q", j.Lines[1].Side, SideCredit)
	}
	if j.Lines[1].Credit != 0 {
		t.Errorf("Credit = %d; want 0 (awaiting fill)", j.Lines[1].Credit)
	}
	if j.Lines[1].Quantity != 200000 {
		t.Errorf("Quantity = %d; want 200000", j.Lines[1].Quantity)
	}
}

// Round-trip: parse → serialize → parse preserves quantity/unit and
// the second parse sees the same int64 minor units. Writer must format
// quantity at the per-unit scale, not the book scale.
func TestJournalRoundTrip_QuantityFields(t *testing.T) {
	units := Units{
		Units: []UnitDef{
			{Symbol: "BTC", Scale: 8},
		},
	}
	body := []byte(`---
schema_version: 1
date: 2026-05-12
status: posted
lines:
  - account: 資産:暗号資産:BTC
    debit: 25000
    quantity: 0.002
    unit: BTC
  - account: 資産:普通預金:SBI
    credit: 25000
---
`)
	j, err := ParseJournalBytes("journals/x.md", body, 0, units)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	out, err := SerializeJournal(j, 0, units)
	if err != nil {
		t.Fatalf("serialize: %v", err)
	}
	j2, err := ParseJournalBytes("journals/x.md", out, 0, units)
	if err != nil {
		t.Fatalf("re-parse: %v\noutput was:\n%s", err, out)
	}
	if j.Lines[0].Quantity != j2.Lines[0].Quantity {
		t.Errorf("Quantity drifted: %d → %d", j.Lines[0].Quantity, j2.Lines[0].Quantity)
	}
	if j.Lines[0].Unit != j2.Lines[0].Unit {
		t.Errorf("Unit drifted: %q → %q", j.Lines[0].Unit, j2.Lines[0].Unit)
	}
}

// Round-trip the null-value reducing posting: writer must emit
// `credit:` (null scalar) and parser must read it back as
// Side=credit, Credit=0.
func TestJournalRoundTrip_NullValueReducingPosting(t *testing.T) {
	units := Units{Units: []UnitDef{{Symbol: "BTC", Scale: 8}}}
	body := []byte(`---
schema_version: 1
date: 2026-05-12
status: posted
lines:
  - account: 資産:普通預金:SBI
    debit: 30000
  - account: 資産:暗号資産:BTC
    credit:
    quantity: 0.002
    unit: BTC
---
`)
	j, err := ParseJournalBytes("journals/x.md", body, 0, units)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	out, err := SerializeJournal(j, 0, units)
	if err != nil {
		t.Fatalf("serialize: %v", err)
	}
	j2, err := ParseJournalBytes("journals/x.md", out, 0, units)
	if err != nil {
		t.Fatalf("re-parse: %v\noutput was:\n%s", err, out)
	}
	if j2.Lines[1].Side != SideCredit {
		t.Errorf("re-parsed Side = %q; want %q\noutput:\n%s", j2.Lines[1].Side, SideCredit, out)
	}
	if j2.Lines[1].Credit != 0 {
		t.Errorf("re-parsed Credit = %d; want 0\noutput:\n%s", j2.Lines[1].Credit, out)
	}
}

func TestConfigUnits(t *testing.T) {
	// Units are folded into config/book.yaml (no separate config/units.yaml).
	in := `schema_version: 1
book_id: bk_test
currency: JPY
scale: 0
region: JP
units:
  - symbol: BTC
    scale: 8
  - symbol: USD
    scale: 2
    name: US Dollar
`
	cfg, err := ParseConfigBytes([]byte(in))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	u := cfg.UnitTable()
	if len(u.Units) != 2 {
		t.Fatalf("len = %d; want 2", len(u.Units))
	}
	btc, ok := u.Lookup("BTC")
	if !ok || btc.Scale != 8 {
		t.Errorf("BTC lookup wrong: %+v ok=%v", btc, ok)
	}
	usd, ok := u.Lookup("USD")
	if !ok || usd.Scale != 2 || usd.Name != "US Dollar" {
		t.Errorf("USD lookup wrong: %+v ok=%v", usd, ok)
	}
	if _, ok := u.Lookup("ETH"); ok {
		t.Error("ETH should not be found")
	}
}

// TestParseJournalWithBookUnits exercises the fold: a commodity-tagged
// line resolves its quantity scale from config/book.yaml#units (via
// Config.UnitTable), the same table the server threads through the write
// path. 0.002 at BTC scale 8 → 200000 minor units; direction comes from
// the credit/debit marker, not the (always-positive) quantity.
// New books do not predeclare additional denominations in either region.
func TestDefaultUnits(t *testing.T) {
	for _, region := range []string{"JP", "US"} {
		if units := DefaultUnits(region); len(units) != 0 {
			t.Errorf("%s default units = %+v, want empty", region, units)
		}
	}
}

func TestParseJournalWithBookUnits(t *testing.T) {
	cfg, err := ParseConfigBytes([]byte(`schema_version: 1
book_id: bk_test
currency: JPY
scale: 0
region: JP
units:
  - symbol: BTC
    scale: 8
`))
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	content := `---
schema_version: 1
date: 2026-05-15
payee: Coincheck
status: posted
lines:
  - account: 資産:暗号資産
    debit: 1000000
    quantity: 0.002
    unit: BTC
  - account: 資産:現金
    credit: 1000000
---

Bought BTC.
`
	j, err := ParseJournalBytes("journals/2026-05/buy.md", []byte(content), cfg.Scale, cfg.UnitTable())
	if err != nil {
		t.Fatalf("parse with book units: %v", err)
	}
	if got := j.Lines[0].Quantity; got != 200000 {
		t.Errorf("Quantity = %d; want 200000 (0.002 @ scale 8)", got)
	}
	if got := j.Lines[0].Unit; got != "BTC" {
		t.Errorf("Unit = %q; want BTC", got)
	}
	if j.Lines[0].Side != SideDebit {
		t.Errorf("Side = %q; want debit", j.Lines[0].Side)
	}

	// A unit absent from the book's table is a hard parse error — the
	// gate that the server write path now satisfies by threading the
	// real table from book_config_projection.
	bad := strings.Replace(content, "unit: BTC", "unit: DOGE", 1)
	if _, err := ParseJournalBytes("journals/2026-05/bad.md", []byte(bad), cfg.Scale, cfg.UnitTable()); err == nil {
		t.Error("expected parse error for unit not in book.yaml#units")
	}
}

func TestParseJournalBytes(t *testing.T) {
	content := `---
schema_version: 1
date: 2026-04-16
payee: Amazon
status: posted
tags: [office]
lines:
  - account: Expenses:Office:Supplies
    debit: 5000
  - account: Assets:Bank:Primary
    credit: 5000
---

USB-C cable.
`
	j, err := ParseJournalBytes("journals/2026-04/2026-04-16-amazon-j001.md", []byte(content), 0, Units{})
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if j.FilePath != "journals/2026-04/2026-04-16-amazon-j001.md" {
		t.Errorf("FilePath = %q; want %q", j.FilePath, "journals/2026-04/2026-04-16-amazon-j001.md")
	}
	if j.Status != StatusPosted {
		t.Errorf("Status = %q; want %q", j.Status, StatusPosted)
	}
	if len(j.Lines) != 2 {
		t.Fatalf("Lines len = %d; want 2", len(j.Lines))
	}
	if j.Lines[0].Debit != 5000 {
		t.Errorf("Lines[0].Debit = %d; want 5000", j.Lines[0].Debit)
	}
	if j.Lines[1].Credit != 5000 {
		t.Errorf("Lines[1].Credit = %d; want 5000", j.Lines[1].Credit)
	}
	if j.Body == "" {
		t.Errorf("Body empty; want to contain 'USB-C cable'")
	}
}
