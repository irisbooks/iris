package overlay

import (
	"fmt"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"github.com/irisbooks/iris/accounting/holdings"
)

func inventoryBindings() []cel.EnvOption {
	return []cel.EnvOption{
		cel.Function("inventory_basis_v1", cel.Overload("inventory_basis_v1_journals", []*cel.Type{cel.DynType, cel.StringType, cel.TimestampType, cel.TimestampType}, mapT, cel.FunctionBinding(inventoryBasisBinding))),
		cel.Function("ledger_snapshot_v1", cel.Overload("ledger_snapshot_v1_journals", []*cel.Type{cel.DynType, cel.TimestampType, cel.TimestampType}, mapT, cel.FunctionBinding(ledgerSnapshotBinding))),
	}
}

func nativeLedger(js journalSet, name string) error {
	if len(js.selectors) != 0 {
		return fmt.Errorf("%s requires an unfiltered complete local ledger", name)
	}
	if js.sums != nil {
		return fmt.Errorf("%s requires complete local journal inputs; streaming sums cannot supply ledger facts", name)
	}
	if js.primitiveVersions != nil && js.primitiveVersions[name] != holdings.Version {
		return fmt.Errorf("recorded primitive %s version is missing or unsupported", name)
	}
	if js.budget != nil {
		before := js.budget.inputBytes
		if err := inventorySourceBudget(js); err != nil {
			return err
		}
		if err := js.budget.charge(uint64(js.lines)*256 + uint64(js.inputBytes+js.budget.inputBytes-before) + 1); err != nil {
			return err
		}
	}
	if js.usedPrimitives != nil {
		js.usedPrimitives[name] = holdings.Version
	}
	return nil
}

// Local ledger primitives hash structured source facts, unlike sums(). Check
// the additional source fields before any hashing/encoding can allocate them.
func inventorySourceBudget(js journalSet) error {
	b := js.budget
	amount := func(value *int64) any {
		if value == nil {
			return nil
		}
		return *value
	}
	if len(js.book.Units) > 256 || len(js.book.OpeningInventory) > 256 {
		return b.fail("inventory unit/opening count")
	}
	for _, unit := range js.book.Units {
		if err := b.input(map[string]any{"symbol": unit.Symbol, "scale": unit.Scale}); err != nil {
			return err
		}
	}
	for _, opening := range js.book.OpeningInventory {
		if len(opening.Lots) > 256 {
			return b.fail("inventory opening lot count")
		}
		lots := make([]any, 0, len(opening.Lots))
		for _, lot := range opening.Lots {
			lots = append(lots, map[string]any{"id": lot.ID, "date": lot.Date, "quantity": lot.Quantity, "cost": lot.CostMinor})
		}
		if err := b.input(map[string]any{"account": opening.Account, "unit": opening.Unit, "method": opening.Method, "policy": opening.AllocationPolicy, "lots": lots, "quantity": opening.Quantity, "carrying": amount(opening.CarryingValueMinor), "acquisition": amount(opening.AcquisitionCostMinor), "allocation": amount(opening.AllocationCostMinor)}); err != nil {
			return err
		}
	}
	for _, journal := range js.journals {
		if len(journal.Attachments) > 256 {
			return b.fail("inventory evidence reference count")
		}
		attachments := make([]any, 0, len(journal.Attachments))
		for _, a := range journal.Attachments {
			attachments = append(attachments, map[string]any{"path": a.Path, "type": string(a.Type), "locator": a.Locator})
		}
		if err := b.input(map[string]any{"path": journal.FilePath, "payee": journal.Payee, "body": journal.Body, "tags": journal.Tags, "attachments": attachments}); err != nil {
			return err
		}
	}
	return nil
}

func inventoryBasisBinding(args ...ref.Val) ref.Val {
	js, ok := args[0].(journalSet)
	if !ok || js.policy == nil {
		return types.NewErr("inventory_basis_v1 requires a local recipe ledger")
	}
	if err := nativeLedger(js, "inventory_basis_v1"); err != nil {
		return types.NewErr("%v", err)
	}
	p, err := js.policy(string(args[1].(types.String)))
	if err != nil {
		return types.NewErr("%v", err)
	}
	result, err := holdings.Calculate(js.book, js.journals, p, args[2].(types.Timestamp).Time, args[3].(types.Timestamp).Time)
	if err != nil {
		return types.NewErr("%v", err)
	}
	figures := result.Figures()
	if js.budget != nil {
		if err := js.budget.input(figures); err != nil {
			return types.WrapErr(err)
		}
	}
	return types.DefaultTypeAdapter.NativeToValue(figures)
}
