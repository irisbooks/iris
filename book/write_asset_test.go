package book

import (
	"bytes"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book/booktext"
)

// TestSerializeAsset_RoundTrip ensures parsing a serialized asset
// yields the same struct (modulo FilePath, which the writer doesn't
// embed). Locale ordering: yaml.v3 alphabetizes inline map keys on
// emit, which is what makes the round-trip stable regardless of
// authoring order.
func TestSerializeAsset_RoundTrip_JPY(t *testing.T) {
	in := Asset{
		SchemaVersion:                  1,
		Name:                           "MacBook Pro 16",
		Category:                       "equipment.computer",
		AcquisitionDate:                NewDate(2026, 4, 15),
		AcquisitionCost:                480000,
		SalvageValue:                   1,
		UsefulLifeMonths:               48,
		Method:                         AssetMethodStraightLine,
		AssetAccount:                   "資産:工具器具備品",
		DepreciationExpenseAccount:     "費用:減価償却費",
		AccumulatedDepreciationAccount: "資産:減価償却累計額",
		AcquisitionJournal:             "[[2026-04-15-macbook-acq]]",
		Extra: map[string]any{
			"yotaikai_class": "器具備品 / 電子計算機 / サーバー以外",
			"betsu_hyou":     "16-1",
		},
	}
	b, err := SerializeAsset(in, 0)
	if err != nil {
		t.Fatalf("serialize: %v", err)
	}
	if !booktext.IsCanonical(b) {
		t.Errorf("output is not canonical")
	}
	out, err := ParseAssetBytes("assets/2026/macbook.md", b, 0)
	if err != nil {
		t.Fatalf("re-parse: %v", err)
	}
	if out.AcquisitionCost != in.AcquisitionCost {
		t.Errorf("AcquisitionCost round-trip mismatch: got %d, want %d", out.AcquisitionCost, in.AcquisitionCost)
	}
	if out.SalvageValue != in.SalvageValue {
		t.Errorf("SalvageValue round-trip mismatch")
	}
	if out.Method != in.Method {
		t.Errorf("Method round-trip mismatch")
	}
	if out.AcquisitionJournal != in.AcquisitionJournal {
		t.Errorf("AcquisitionJournal round-trip mismatch: %q vs %q", out.AcquisitionJournal, in.AcquisitionJournal)
	}
	if out.Extra["yotaikai_class"] != "器具備品 / 電子計算機 / サーバー以外" {
		t.Errorf("yotaikai_class lost in round-trip: %v", out.Extra["yotaikai_class"])
	}
}

// TestSerializeAsset_USD_DecimalEmit ensures cost emits as "499.99",
// not "49999", when scale=2.
func TestSerializeAsset_USD_DecimalEmit(t *testing.T) {
	in := Asset{
		SchemaVersion:                  1,
		Name:                           "Monitor",
		AcquisitionDate:                NewDate(2026, 4, 15),
		AcquisitionCost:                49999,
		SalvageValue:                   0,
		UsefulLifeMonths:               60,
		Method:                         AssetMethodStraightLine,
		AssetAccount:                   "Assets:Equipment",
		DepreciationExpenseAccount:     "Expenses:Depreciation",
		AccumulatedDepreciationAccount: "Assets:AccumulatedDepreciation",
	}
	b, err := SerializeAsset(in, 2)
	if err != nil {
		t.Fatalf("serialize: %v", err)
	}
	if !bytes.Contains(b, []byte("acquisition_cost: 499.99")) {
		t.Errorf("USD cost not emitted as decimal:\n%s", b)
	}
	if !bytes.Contains(b, []byte("salvage_value: 0.00")) {
		t.Errorf("USD zero salvage not emitted at scale=2:\n%s", b)
	}
}

// TestSerializeAsset_DisposalRoundTrip ensures the disposal block
// survives a write/read cycle.
func TestSerializeAsset_DisposalRoundTrip(t *testing.T) {
	in := Asset{
		SchemaVersion:                  1,
		Name:                           "Old laptop",
		AcquisitionDate:                NewDate(2024, 5, 1),
		AcquisitionCost:                300000,
		SalvageValue:                   1,
		UsefulLifeMonths:               48,
		Method:                         AssetMethodStraightLine,
		AssetAccount:                   "資産:工具器具備品",
		DepreciationExpenseAccount:     "費用:減価償却費",
		AccumulatedDepreciationAccount: "資産:減価償却累計額",
		Disposal: &Disposal{
			Date:     NewDate(2026, 3, 31),
			Proceeds: 50000,
			Journal:  "[[2026-03-31-laptop-disposal]]",
		},
	}
	b, err := SerializeAsset(in, 0)
	if err != nil {
		t.Fatalf("serialize: %v", err)
	}
	out, err := ParseAssetBytes("assets/2024/laptop.md", b, 0)
	if err != nil {
		t.Fatalf("re-parse: %v", err)
	}
	if out.Disposal == nil {
		t.Fatal("Disposal nil after round-trip")
	}
	if out.Disposal.Proceeds != 50000 || out.Disposal.Date.Format("2006-01-02") != "2026-03-31" {
		t.Errorf("Disposal round-trip mismatch: %+v", out.Disposal)
	}
}

// TestSerializeAsset_BodyPreserved confirms the markdown body lands
// after the closing frontmatter delimiter.
func TestSerializeAsset_BodyPreserved(t *testing.T) {
	in := Asset{
		SchemaVersion:                  1,
		Name:                           "Server",
		AcquisitionDate:                NewDate(2026, 4, 15),
		AcquisitionCost:                1200000,
		SalvageValue:                   1,
		UsefulLifeMonths:               60,
		Method:                         AssetMethodStraightLine,
		AssetAccount:                   "資産:工具器具備品",
		DepreciationExpenseAccount:     "費用:減価償却費",
		AccumulatedDepreciationAccount: "資産:減価償却累計額",
		Body:                           "# Server\n\nSerial number ABC-12345.\n",
	}
	b, err := SerializeAsset(in, 0)
	if err != nil {
		t.Fatalf("serialize: %v", err)
	}
	s := string(b)
	if !strings.Contains(s, "Serial number ABC-12345") {
		t.Errorf("body content missing:\n%s", s)
	}
	if !strings.Contains(s, "---\n\n# Server") {
		t.Errorf("body not appended after frontmatter:\n%s", s)
	}
}

// TestAssetScheduleRoundTrip pins that a recorded table survives
// write → parse unchanged, including the scale-aware amount rendering
// every other amount on the record goes through.
func TestAssetScheduleRoundTrip(t *testing.T) {
	a := Asset{
		SchemaVersion:                  1,
		Name:                           "Lathe",
		AcquisitionDate:                NewDate(2026, 4, 1),
		AcquisitionCost:                1_000_000,
		SalvageValue:                   1,
		UsefulLifeMonths:               96,
		Method:                         AssetMethodDecliningBalance,
		AssetAccount:                   "資産:工具器具備品",
		DepreciationExpenseAccount:     "費用:減価償却費",
		AccumulatedDepreciationAccount: "資産:減価償却累計額",
		Schedule: []ScheduleRow{
			{Period: NewMonth(2027, 3), Amount: 600_000},
			{Period: NewMonth(2028, 3), Amount: 399_999},
		},
	}

	b, err := SerializeAsset(a, 0)
	if err != nil {
		t.Fatalf("SerializeAsset: %v", err)
	}
	if !bytes.Contains(b, []byte("period: \"2027-03\"")) && !bytes.Contains(b, []byte("period: 2027-03")) {
		t.Errorf("serialized frontmatter missing a YYYY-MM period:\n%s", b)
	}

	got, err := ParseAssetBytes("assets/2026/lathe.md", b, 0)
	if err != nil {
		t.Fatalf("ParseAssetBytes: %v", err)
	}
	if len(got.Schedule) != 2 {
		t.Fatalf("round-tripped %d rows, want 2", len(got.Schedule))
	}
	for i, want := range a.Schedule {
		if got.Schedule[i].Amount != want.Amount {
			t.Errorf("row %d amount = %d, want %d", i, got.Schedule[i].Amount, want.Amount)
		}
		if !got.Schedule[i].Period.Equal(want.Period.Time) {
			t.Errorf("row %d period = %s, want %s",
				i, got.Schedule[i].Period.Format("2006-01"), want.Period.Format("2006-01"))
		}
	}
	// schedule must NOT have leaked into the opaque passthrough map.
	if _, leaked := got.Extra["schedule"]; leaked {
		t.Error("schedule landed in Extra — the named field is not being decoded")
	}
}

// TestAssetScheduleScaleAware proves a scale-2 book renders and reads
// schedule amounts as decimals, like every other amount on the record.
func TestAssetScheduleScaleAware(t *testing.T) {
	a := Asset{
		SchemaVersion:                  1,
		Name:                           "Server",
		AcquisitionDate:                NewDate(2026, 1, 1),
		AcquisitionCost:                120_000, // $1,200.00
		SalvageValue:                   0,
		UsefulLifeMonths:               24,
		Method:                         AssetMethodStraightLine,
		AssetAccount:                   "Assets:Equipment",
		DepreciationExpenseAccount:     "Expenses:Depreciation",
		AccumulatedDepreciationAccount: "Assets:AccumDep",
		Schedule: []ScheduleRow{
			{Period: NewMonth(2026, 12), Amount: 60_000},
			{Period: NewMonth(2027, 12), Amount: 60_000},
		},
	}
	b, err := SerializeAsset(a, 2)
	if err != nil {
		t.Fatalf("SerializeAsset: %v", err)
	}
	if !bytes.Contains(b, []byte("amount: 600.00")) {
		t.Errorf("scale-2 amount not rendered as decimal:\n%s", b)
	}
	got, err := ParseAssetBytes("assets/2026/server.md", b, 2)
	if err != nil {
		t.Fatalf("ParseAssetBytes: %v", err)
	}
	if got.Schedule[0].Amount != 60_000 {
		t.Errorf("round-tripped amount = %d, want 60000 minor units", got.Schedule[0].Amount)
	}
}
