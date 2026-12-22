package validate

import (
	"errors"
	"testing"
)

// validAssetYAML returns a known-good asset frontmatter as bytes for
// reuse across "valid" + "subtly broken" cases.
func validAssetYAML() []byte {
	return []byte(`---
schema_version: 1
name: "MacBook Pro 16"
acquisition_date: 2026-04-15
acquisition_cost: 480000
salvage_value: 1
useful_life_months: 48
method: straight_line
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
---
`)
}

func TestValidateAsset_Valid(t *testing.T) {
	pp, err := validateAsset("assets/2026/macbook.md", validAssetYAML(), 0)
	if err != nil {
		t.Fatalf("expected pass, got %v", err)
	}
	if pp.Kind != KindAsset {
		t.Errorf("Kind = %q, want asset", pp.Kind)
	}
	if pp.Asset == nil {
		t.Error("ParsedPayload.Asset is nil")
	}
}

// TestValidateAsset_RejectsSubScaleAmount proves the book's scale reaches the
// asset write boundary: a fractional amount in a JPY (scale 0) book is
// rejected, not silently truncated. The boundary threads scale into
// ParseAssetBytes, which enforces it.
func TestValidateAsset_RejectsSubScaleAmount(t *testing.T) {
	body := []byte(`---
schema_version: 1
name: "MacBook Pro 16"
acquisition_date: 2026-04-15
acquisition_cost: 480000.5
salvage_value: 1
useful_life_months: 48
method: straight_line
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
---
`)
	_, err := validateAsset("assets/2026/macbook.md", body, 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error for sub-scale amount at scale 0, got %v", err)
	}
}

func TestValidateAsset_WrongExtension(t *testing.T) {
	// Non-.md under assets/ is rejected at the write boundary: assets/ is
	// .md-only per IsSyncable, so accepting it would be a server-only ghost.
	_, err := ValidatePath("assets/2026/macbook.txt", validAssetYAML(), "", 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %v", err)
	}
	found := false
	for _, iss := range ve.Issues {
		if iss.Class == "ASSET_EXTENSION" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected ASSET_EXTENSION error, got %+v", ve.Issues)
	}
}

func TestValidateAsset_MissingName(t *testing.T) {
	body := []byte(`---
schema_version: 1
acquisition_date: 2026-04-15
acquisition_cost: 480000
salvage_value: 1
useful_life_months: 48
method: straight_line
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
---
`)
	_, err := validateAsset("assets/x.md", body, 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %T: %v", err, err)
	}
	if !hasField(ve.Issues, "frontmatter.name") {
		t.Errorf("missing field issue not raised: %+v", ve.Issues)
	}
}

func TestValidateAsset_NonPositiveCost(t *testing.T) {
	body := []byte(`---
schema_version: 1
name: x
acquisition_date: 2026-04-15
acquisition_cost: 0
salvage_value: 0
useful_life_months: 48
method: straight_line
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
---
`)
	_, err := validateAsset("assets/x.md", body, 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %T", err)
	}
	if !hasField(ve.Issues, "frontmatter.acquisition_cost") {
		t.Errorf("non-positive cost not flagged: %+v", ve.Issues)
	}
}

func TestValidateAsset_SalvageExceedsCost(t *testing.T) {
	body := []byte(`---
schema_version: 1
name: x
acquisition_date: 2026-04-15
acquisition_cost: 1000
salvage_value: 2000
useful_life_months: 48
method: straight_line
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
---
`)
	_, err := validateAsset("assets/x.md", body, 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %T", err)
	}
	if !hasField(ve.Issues, "frontmatter.salvage_value") {
		t.Errorf("salvage>cost not flagged: %+v", ve.Issues)
	}
}

func TestValidateAsset_InvalidMethod(t *testing.T) {
	body := []byte(`---
schema_version: 1
name: x
acquisition_date: 2026-04-15
acquisition_cost: 1000
salvage_value: 0
useful_life_months: 48
method: random_method
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
---
`)
	_, err := validateAsset("assets/x.md", body, 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %T", err)
	}
	if !hasField(ve.Issues, "frontmatter.method") {
		t.Errorf("invalid method not flagged: %+v", ve.Issues)
	}
}

func TestValidateAsset_ExpensedDisallowsLife(t *testing.T) {
	body := []byte(`---
schema_version: 1
name: x
acquisition_date: 2026-04-15
acquisition_cost: 250000
salvage_value: 0
useful_life_months: 48
method: expensed
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
---
`)
	_, err := validateAsset("assets/x.md", body, 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %T", err)
	}
	if !hasField(ve.Issues, "frontmatter.useful_life_months") {
		t.Errorf("expensed-with-life not flagged: %+v", ve.Issues)
	}
}

func TestValidateAsset_StraightLineRequiresLife(t *testing.T) {
	body := []byte(`---
schema_version: 1
name: x
acquisition_date: 2026-04-15
acquisition_cost: 480000
salvage_value: 1
method: straight_line
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
---
`)
	_, err := validateAsset("assets/x.md", body, 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %T", err)
	}
	if !hasField(ve.Issues, "frontmatter.useful_life_months") {
		t.Errorf("straight_line missing life not flagged: %+v", ve.Issues)
	}
}

func TestValidateAsset_MissingAccountFields(t *testing.T) {
	body := []byte(`---
schema_version: 1
name: x
acquisition_date: 2026-04-15
acquisition_cost: 480000
salvage_value: 1
useful_life_months: 48
method: straight_line
---
`)
	_, err := validateAsset("assets/x.md", body, 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %T", err)
	}
	wantFields := []string{
		"frontmatter.asset_account",
		"frontmatter.depreciation_expense_account",
		"frontmatter.accumulated_depreciation_account",
	}
	for _, f := range wantFields {
		if !hasField(ve.Issues, f) {
			t.Errorf("missing-account issue not raised for %s: %+v", f, ve.Issues)
		}
	}
}

func TestValidateAsset_DisposalBeforeAcquisition(t *testing.T) {
	body := []byte(`---
schema_version: 1
name: x
acquisition_date: 2026-04-15
acquisition_cost: 480000
salvage_value: 1
useful_life_months: 48
method: straight_line
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
disposal:
  date: 2025-12-31
  proceeds: 50000
---
`)
	_, err := validateAsset("assets/x.md", body, 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %T", err)
	}
	if !hasField(ve.Issues, "frontmatter.disposal.date") {
		t.Errorf("disposal-before-acquisition not flagged: %+v", ve.Issues)
	}
}

func TestValidateAsset_DecliningBalanceRequiresSchedule(t *testing.T) {
	body := []byte(`---
schema_version: 1
name: x
acquisition_date: 2026-04-15
acquisition_cost: 480000
salvage_value: 1
useful_life_months: 48
method: declining_balance
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
---
`)
	_, err := validateAsset("assets/x.md", body, 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %T", err)
	}
	if !hasField(ve.Issues, "frontmatter.schedule") {
		t.Errorf("missing schedule for declining_balance not flagged: %+v", ve.Issues)
	}
}

func TestValidateAsset_DecliningBalance_WithSchedule_Passes(t *testing.T) {
	body := []byte(`---
schema_version: 1
name: "Server"
acquisition_date: 2026-04-15
acquisition_cost: 480000
salvage_value: 1
useful_life_months: 48
method: declining_balance
schedule:
  - period: 2027-03
    amount: 300000
  - period: 2028-03
    amount: 179999
schedule_source:
  overlay: jp-declining-balance@2026.10.1
  recipe: jp-declining-balance.teiritsu
  bindings: 5
  params: {cost: 480000}
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
---
`)
	pp, err := validateAsset("assets/x.md", body, 0)
	if err != nil {
		t.Fatalf("expected pass, got %v", err)
	}
	if pp.Asset.ScheduleSource == nil || pp.Asset.ScheduleSource.Recipe != "jp-declining-balance.teiritsu" || pp.Asset.ScheduleSource.Params["cost"] != 480000 {
		t.Errorf("schedule_source not parsed: %+v", pp.Asset.ScheduleSource)
	}
}

func TestValidateAsset_ScheduleSourceShape(t *testing.T) {
	body := []byte(`---
schema_version: 1
name: x
acquisition_date: 2026-04-15
acquisition_cost: 480000
salvage_value: 1
useful_life_months: 48
method: straight_line
schedule_source:
  overlay: jp-declining-balance@2026.10.1
  params: {}
asset_account: "資産:工具器具備品"
depreciation_expense_account: "費用:減価償却費"
accumulated_depreciation_account: "資産:減価償却累計額"
---
`)
	_, err := validateAsset("assets/x.md", body, 0)
	var ve *Error
	if !errors.As(err, &ve) {
		t.Fatalf("expected *Error, got %T", err)
	}
	if !hasField(ve.Issues, "frontmatter.schedule_source") {
		t.Errorf("schedule_source without schedule / recipe not flagged: %+v", ve.Issues)
	}
}

func TestValidateAsset_USDDecimalCost(t *testing.T) {
	body := []byte(`---
schema_version: 1
name: x
acquisition_date: 2026-04-15
acquisition_cost: 12.34
salvage_value: 0
useful_life_months: 48
method: straight_line
asset_account: "Assets:Equipment"
depreciation_expense_account: "Expenses:Depreciation"
accumulated_depreciation_account: "Assets:AccumulatedDepreciation"
---
`)
	pp, err := validateAsset("assets/x.md", body, 2)
	if err != nil {
		t.Fatalf("expected pass, got %v", err)
	}
	if pp.Asset.AcquisitionCost != 1234 {
		t.Errorf("USD cost = %d, want 1234", pp.Asset.AcquisitionCost)
	}
}

// hasField reports whether any issue's Field matches f.
func hasField(issues []Issue, f string) bool {
	for _, i := range issues {
		if i.Field == f {
			return true
		}
	}
	return false
}
