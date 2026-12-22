package book

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book/booktext"
)

func TestAssetReaderAndRecordedTableBounds(t *testing.T) {
	for _, rows := range []int{MaxAssetScheduleRows, MaxAssetScheduleRows + 1} {
		raw := []byte("---\nschedule:\n" + strings.Repeat("- {period: 2026-01, amount: 0}\n", rows) + "---\n")
		if len(raw) > booktext.MaxConfigBytes {
			t.Fatal("test must exercise row count inside the byte bound")
		}
		parsed, err := ParseAssetBytes("assets/table.md", raw, 0)
		if rows == MaxAssetScheduleRows && (err != nil || len(parsed.Schedule) != rows) {
			t.Fatal("valid row boundary refused", err)
		}
		if rows > MaxAssetScheduleRows && (err == nil || !strings.Contains(err.Error(), "4096 rows")) {
			t.Fatal("oversized recorded table accepted", err)
		}
	}
	path := filepath.Join(t.TempDir(), "large.md")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(16 << 20); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseAssetFile(path, 0); !errors.Is(err, ErrConfigTooLarge) {
		t.Fatal("large source not rejected by bounded read", err)
	}
}

func TestParseAssetBytes_JPY_Minimal(t *testing.T) {
	content := `---
schema_version: 1
name: "MacBook Pro 16 (M4 Max)"
category: equipment.computer
acquisition_date: 2026-04-15
acquisition_cost: 480000
salvage_value: 1
useful_life_months: 48
method: straight_line
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
acquisition_journal: "[[2026-04-15-macbook-acq]]"
---

MacBook serial ABC123, primary dev machine.
`
	a, err := ParseAssetBytes("assets/2026/macbook.md", []byte(content), 0)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if a.Name != "MacBook Pro 16 (M4 Max)" {
		t.Errorf("Name = %q", a.Name)
	}
	if a.AcquisitionCost != 480000 {
		t.Errorf("AcquisitionCost = %d, want 480000", a.AcquisitionCost)
	}
	if a.SalvageValue != 1 {
		t.Errorf("SalvageValue = %d, want 1", a.SalvageValue)
	}
	if a.UsefulLifeMonths != 48 {
		t.Errorf("UsefulLifeMonths = %d, want 48", a.UsefulLifeMonths)
	}
	if a.Method != AssetMethodStraightLine {
		t.Errorf("Method = %q, want straight_line", a.Method)
	}
	if a.AssetAccount != "資産:工具器具備品" {
		t.Errorf("AssetAccount = %q", a.AssetAccount)
	}
	if a.AcquisitionJournal != "[[2026-04-15-macbook-acq]]" {
		t.Errorf("AcquisitionJournal = %q", a.AcquisitionJournal)
	}
	if a.Disposal != nil {
		t.Errorf("Disposal should be nil before disposal, got %+v", a.Disposal)
	}
	if !strings.Contains(a.Body, "MacBook serial ABC123") {
		t.Errorf("Body missing markdown content: %q", a.Body)
	}
}

func TestParseAssetBytes_USD_DecimalCost(t *testing.T) {
	content := `---
schema_version: 1
name: "Dell Monitor"
acquisition_date: 2026-04-15
acquisition_cost: 499.99
salvage_value: 0.00
useful_life_months: 60
method: straight_line
asset_account: "Assets:Equipment"
depreciation_expense_account: "Expenses:Depreciation"
accumulated_depreciation_account: "Assets:AccumulatedDepreciation"
---
`
	a, err := ParseAssetBytes("assets/2026/monitor.md", []byte(content), 2)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if a.AcquisitionCost != 49999 {
		t.Errorf("AcquisitionCost = %d, want 49999 (USD scale=2)", a.AcquisitionCost)
	}
	if a.SalvageValue != 0 {
		t.Errorf("SalvageValue = %d, want 0", a.SalvageValue)
	}
}

// TestParseAssetBytes_RejectsSubScaleAmount guards that asset money fields are
// validated against the book's scale at parse time — the only layer where the
// decimal precision still exists (downstream the value is an int64 in minor
// units). A JPY (scale 0) book must reject any fractional cost/salvage/
// proceeds; a USD (scale 2) book must reject a third fractional digit.
// Without this, a sub-scale amount would silently truncate and the recorded
// cost would differ from what the user wrote.
func TestParseAssetBytes_RejectsSubScaleAmount(t *testing.T) {
	cases := []struct {
		name  string
		scale int
		body  string
	}{
		{
			name:  "jpy_fractional_cost",
			scale: 0,
			body: `---
schema_version: 1
name: x
acquisition_date: 2026-01-01
acquisition_cost: 480000.5
useful_life_months: 12
method: straight_line
---
`,
		},
		{
			name:  "usd_third_frac_digit",
			scale: 2,
			body: `---
schema_version: 1
name: x
acquisition_date: 2026-01-01
acquisition_cost: 12.345
useful_life_months: 12
method: straight_line
---
`,
		},
		{
			name:  "jpy_fractional_disposal_proceeds",
			scale: 0,
			body: `---
schema_version: 1
name: x
acquisition_date: 2026-01-01
acquisition_cost: 480000
useful_life_months: 12
method: straight_line
disposal:
  date: 2026-06-01
  proceeds: 100.5
---
`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseAssetBytes("assets/x.md", []byte(tc.body), tc.scale); err == nil {
				t.Fatalf("expected scale rejection, got nil error")
			}
		})
	}
}

func TestParseAssetBytes_WithDisposal(t *testing.T) {
	content := `---
schema_version: 1
name: "Old laptop"
acquisition_date: 2024-05-01
acquisition_cost: 300000
salvage_value: 1
useful_life_months: 48
method: straight_line
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
disposal:
  date: 2026-03-31
  proceeds: 50000
  journal: "[[2026-03-31-laptop-disposal]]"
---
`
	a, err := ParseAssetBytes("assets/2024/laptop.md", []byte(content), 0)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if a.Disposal == nil {
		t.Fatal("Disposal is nil")
	}
	if a.Disposal.Proceeds != 50000 {
		t.Errorf("Disposal.Proceeds = %d, want 50000", a.Disposal.Proceeds)
	}
	if a.Disposal.Date.Format("2006-01-02") != "2026-03-31" {
		t.Errorf("Disposal.Date = %s, want 2026-03-31", a.Disposal.Date.Format("2006-01-02"))
	}
	if a.Disposal.Journal != "[[2026-03-31-laptop-disposal]]" {
		t.Errorf("Disposal.Journal = %q", a.Disposal.Journal)
	}
}

func TestParseAssetBytes_LocaleBlockPreserved(t *testing.T) {
	content := `---
schema_version: 1
name: Server
acquisition_date: 2026-04-15
acquisition_cost: 1200000
salvage_value: 1
useful_life_months: 60
method: straight_line
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
yotaikai_class: "器具備品 / 電子計算機 / サーバー用"
betsu_hyou: 16-1
toku_rei: null
shoukyaku_shisanzei:
  municipality_code: "13104"
  exempt: false
---
`
	a, err := ParseAssetBytes("assets/2026/server.md", []byte(content), 0)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if a.Extra == nil {
		t.Fatal("Extra is nil — jurisdiction concern fields were not captured")
	}
	if a.Extra["yotaikai_class"] != "器具備品 / 電子計算機 / サーバー用" {
		t.Errorf("yotaikai_class = %v", a.Extra["yotaikai_class"])
	}
	ss, ok := a.Extra["shoukyaku_shisanzei"].(map[string]any)
	if !ok {
		t.Fatalf("shoukyaku_shisanzei type %T", a.Extra["shoukyaku_shisanzei"])
	}
	if ss["municipality_code"] != "13104" {
		t.Errorf("municipality_code = %v", ss["municipality_code"])
	}
	if ss["exempt"] != false {
		t.Errorf("exempt = %v, want false", ss["exempt"])
	}
}

func TestParseAssetBytes_MissingFrontmatter(t *testing.T) {
	_, err := ParseAssetBytes("assets/x.md", []byte("just body text\n"), 0)
	if err == nil {
		t.Fatal("expected error for missing frontmatter")
	}
}
