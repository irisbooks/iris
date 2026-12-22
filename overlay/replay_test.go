package overlay

import (
	"errors"
	"math"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

func TestRecipeReplayDispatchesRecordedPrimitiveVersion(t *testing.T) {
	fsys := fstest.MapFS{
		"t/overlay.yaml": {Data: []byte("id: t\nversion: 1\n")},
		"t/recipes/head.yaml": {Data: []byte(`id: head
output: schedule
description: {en: Arithmetic version acceptance}
params:
  - {name: cost, type: int, doc: Explicit basis}
steps:
  - id: head
    call: declining_table
    with: {basis: cost, rate_bp: 5000, periods: 1, start: "'2026-01'", step_months: 1}
result: head
`)},
	}
	o, err := Load(fsys, "t")
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]any{"cost": int64(math.MaxInt64)}
	current, err := o.RunRecipe("t.head", params, RunContext{})
	if err != nil || current.Source.Primitives["declining_table"] != 2 || current.Rows[0].Amount != math.MaxInt64/2 {
		t.Fatal("new recipe did not use v2", current, err)
	}
	old, err := o.runRecipe("t.head", params, RunContext{primitiveVersions: map[string]int{"declining_table": 1}}, false)
	if err != nil || old.Source.Primitives["declining_table"] != 1 || old.Rows[0].Amount != 0 {
		t.Fatal("historical arithmetic was replaced", old, err)
	}
	// This isolates integrity replay from the independent structural total
	// check: a historical overflow result must never be reinterpreted as v2.
	a := book.Asset{FilePath: "assets/head.md", Schedule: old.Rows, ScheduleSource: &old.Source}
	if issues := o.replayAsset(book.Config{}, a); len(issues) != 0 {
		t.Fatal("v1 record did not replay", issues)
	}
	a.Schedule = current.Rows
	if issues := o.replayAsset(book.Config{}, a); len(issues) != 1 || issues[0].MsgCode != bookmsg.OverlayReplayMismatch {
		t.Fatal("v2 rows accepted as v1 output", issues)
	}
	a.Schedule = old.Rows
	a.ScheduleSource.Primitives = map[string]int{"declining_table": 99}
	if issues := o.replayAsset(book.Config{}, a); len(issues) != 1 || issues[0].MsgCode != bookmsg.OverlayReplayUnavailable {
		t.Fatal("unknown version guessed", issues)
	}
	a.ScheduleSource.Primitives = nil
	if issues := o.replayAsset(book.Config{}, a); len(issues) != 1 || issues[0].MsgCode != bookmsg.OverlayRecipeError {
		t.Fatal("missing version guessed", issues)
	}
	budget := newExecutionBudget()
	budget.limit = uint64(book.MaxAssetScheduleRows) * 8
	fsys["t/recipes/head.yaml"].Data = []byte(strings.Replace(string(fsys["t/recipes/head.yaml"].Data), "periods: 1", `periods: "'1tail'"`, 1))
	legacy, err := Load(fsys, "t")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.runRecipe("t.head", params, RunContext{budget: budget, primitiveVersions: map[string]int{"declining_table": 1}}, false); !errors.Is(err, errExecutionLimit) {
		t.Fatal("historical native work bypassed the shared budget", err)
	}
}

func replayCodes(issues []book.Issue) []bookmsg.Code {
	var out []bookmsg.Code
	for _, i := range issues {
		switch i.MsgCode {
		case bookmsg.OverlayReplayMismatch, bookmsg.OverlayReplayUnavailable, bookmsg.OverlayRecipeError:
			out = append(out, i.MsgCode)
		}
	}
	return out
}

// A recipe computes the full life, so a disposed asset's table — which
// stops at disposal with a partial disposal-period row — must still
// replay: rows before the disposal month are compared, the disposal row
// is not. Tampering with an earlier row is still caught.
func TestReplay_DisposedAssetReplaysRowsBeforeDisposal(t *testing.T) {
	ov := Embedded()["jp-declining-balance"]
	if ov == nil {
		t.Fatal("embedded jp overlay missing")
	}
	res, err := ov.RunRecipe("jp-declining-balance.teiritsu", ov.Recipe("jp-declining-balance.teiritsu").FillOnlyValues(map[string]any{
		"cost": 1000000.0, "life": 8.0, "rate": 0.25, "guarantee": 0.07909, "revised": 0.334, "start": "2027-03",
	}), RunContext{})
	if err != nil {
		t.Fatalf("run recipe: %v", err)
	}
	if len(res.Rows) < 3 {
		t.Fatalf("recipe produced %d rows, want at least 3", len(res.Rows))
	}
	src := res.Source
	a := book.Asset{
		Name:                           "Lathe",
		FilePath:                       "assets/2026/lathe.md",
		AcquisitionDate:                book.NewDate(2026, 4, 1),
		AcquisitionCost:                1_000_000,
		SalvageValue:                   1,
		UsefulLifeMonths:               96,
		Method:                         book.AssetMethodDecliningBalance,
		AssetAccount:                   "資産:工具器具備品",
		DepreciationExpenseAccount:     "費用:減価償却費",
		AccumulatedDepreciationAccount: "資産:減価償却累計額",
		Schedule:                       res.Rows,
		ScheduleSource:                 &src,
	}
	if got := replayCodes(ov.ValidateAsset(book.Config{}, a)); len(got) > 0 {
		t.Fatalf("undisposed recipe table should replay clean, got %v", got)
	}

	// Disposed in the third fiscal year: the two full-year rows stay, the
	// third becomes the owner's 7/12 disposal-period row.
	a.Disposal = &book.Disposal{Date: book.NewDate(2028, 10, 31), Proceeds: 100_000}
	a.Schedule = []book.ScheduleRow{
		res.Rows[0],
		res.Rows[1],
		{Period: book.NewMonth(2028, 10), Amount: res.Rows[2].Amount * 7 / 12},
	}
	if got := replayCodes(ov.ValidateAsset(book.Config{}, a)); len(got) > 0 {
		t.Fatalf("disposed table should replay its pre-disposal rows clean, got %v", got)
	}

	a.Schedule[1].Amount++
	got := replayCodes(ov.ValidateAsset(book.Config{}, a))
	if len(got) != 1 || got[0] != bookmsg.OverlayReplayMismatch {
		t.Fatalf("tampered pre-disposal row: want replay mismatch, got %v", got)
	}
}
