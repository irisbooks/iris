package overlay

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/holdings"
	"github.com/irisbooks/iris/book"
)

// journalSet is the book's journals as an opaque CEL value: a recipe
// cannot look inside it, only hand it to explicit host helpers. Bindings 6 adds
// bounded ledger_snapshot_v1 for local evidence interpretation. Keeping the ledger
// opaque means the engine's SumBy — the one exact implementation of the
// grouping — is what every recipe sums with, rather than a CEL
// re-derivation over thousands of bound maps.
type journalSet struct {
	journals          []book.Journal
	selectors         []map[string]any
	sums              func([]string, time.Time, time.Time, []map[string]any) (accounting.SumStatement, error)
	budget            *executionBudget
	lines             int
	inputBytes        int
	accountBytes      int
	book              book.Config
	policy            func(string) (holdings.Policy, error)
	usedPrimitives    map[string]int
	primitiveVersions map[string]int
}

var journalSetType = types.NewOpaqueType("iris.Journals")

func (j journalSet) ConvertToNative(t reflect.Type) (any, error) {
	return nil, fmt.Errorf("journals cannot be converted to %s", t)
}
func (j journalSet) ConvertToType(t ref.Type) ref.Val {
	if t == types.TypeType {
		return journalSetType
	}
	return types.NewErr("journals cannot be converted to %s", t)
}
func (j journalSet) Equal(other ref.Val) ref.Val { return types.Bool(false) }
func (j journalSet) Type() ref.Type              { return journalSetType }
func (j journalSet) Value() any                  { return j.journals }

// sumsBinding implements sums(journals, keys, from, to): accounting.SumBy
// over posted lines dated in [from, to], grouped by dotted keys
// ("tax.category", "tax.rate", "account", …). A zero timestamp bound is
// unbounded. Returned as the map SumStatement marshals to:
//
//	{group_by: [...], rows: [{keys: [...], debit, credit, net, lines}],
//	 total_debit, total_credit, total_net, total_lines}
func sumsBinding(args ...ref.Val) ref.Val {
	js, ok := args[0].(journalSet)
	if !ok {
		return types.NewErr("sums: first argument must be journals")
	}
	keyList, ok := args[1].(traits.Lister)
	if !ok {
		return types.NewErr("sums: keys must be a list of strings")
	}
	if size := keyList.Size(); types.IsError(size) || size.(types.Int) > 32 {
		return types.WrapErr(fmt.Errorf("%w: sums supports at most 32 group keys", errExecutionLimit))
	}
	var keys []string
	keyWork := uint64(1)
	for it := keyList.Iterator(); it.HasNext() == types.True; {
		k, ok := it.Next().(types.String)
		if !ok {
			return types.NewErr("sums: keys must be strings")
		}
		if len(k) > 256 {
			return types.WrapErr(fmt.Errorf("%w: sums group key exceeds 256 bytes", errExecutionLimit))
		}
		keyWork += uint64(len(k)) + 1
		if err := checkWorkflowPath(string(k)); err != nil {
			return types.NewErr("sums: %v", err)
		}
		keys = append(keys, string(k))
	}
	if js.budget != nil {
		if err := js.budget.charge(uint64(js.lines)*keyWork + uint64(js.inputBytes)*uint64(len(keys)+1) + 1); err != nil {
			return types.WrapErr(err)
		}
	}
	from, ok := args[2].(types.Timestamp)
	if !ok {
		return types.NewErr("sums: from must be a timestamp")
	}
	to, ok := args[3].(types.Timestamp)
	if !ok {
		return types.NewErr("sums: to must be a timestamp")
	}
	var st accounting.SumStatement
	if js.sums != nil {
		var err error
		st, err = js.sums(keys, zeroIfEpoch(from.Time), zeroIfEpoch(to.Time), js.selectors)
		if err != nil {
			return types.NewErr("sums: %s", err)
		}
	} else {
		accumulator := accounting.NewSumAccumulator(keys, zeroIfEpoch(from.Time), zeroIfEpoch(to.Time))
		for _, journal := range js.journals {
			if err := accumulator.Add(context.Background(), journal, accounting.SumLimits{Groups: 4096, Lines: validationCollectionLimit, KeyBytes: book.MaxExtraJSONBytes}); err != nil {
				return types.WrapErr(fmt.Errorf("%w: %v", errExecutionLimit, err))
			}
		}
		st = accumulator.Statement()
	}
	if len(st.Rows) > 4096 || st.TotalLines > validationCollectionLimit {
		return types.WrapErr(fmt.Errorf("%w: sums result exceeds collection bounds", errExecutionLimit))
	}
	if js.budget != nil && js.sums != nil {
		if err := js.budget.charge(uint64(st.TotalLines)*keyWork + 1); err != nil {
			return types.WrapErr(err)
		}
	}
	rows := make([]any, 0, len(st.Rows))
	for _, r := range st.Rows {
		ks := make([]any, len(r.Keys))
		for i, k := range r.Keys {
			ks[i] = k
		}
		rows = append(rows, map[string]any{
			"keys": ks, "debit": r.Debit, "credit": r.Credit, "net": r.Net, "lines": int64(r.Lines),
		})
	}
	gb := make([]any, len(keys))
	for i, k := range keys {
		gb[i] = k
	}
	return types.DefaultTypeAdapter.NativeToValue(map[string]any{
		"group_by": gb, "rows": rows,
		"total_debit": st.TotalDebit, "total_credit": st.TotalCredit,
		"total_net": st.TotalNet, "total_lines": int64(st.TotalLines),
	})
}

// zeroIfEpoch lets a recipe pass timestamp(0) for "unbounded" (CEL has
// no zero time); SumBy treats a zero time.Time as no bound.
func zeroIfEpoch(t time.Time) time.Time {
	if t.Unix() == 0 {
		return time.Time{}
	}
	return t
}
