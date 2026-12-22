package overlay

import (
	"strings"
	"testing"

	"cel.dev/cel-go/cel"
)

func TestPreparationChargesPrivateHelperWorkAndPreservesArgumentEvaluation(t *testing.T) {
	tree := mini("", `functions:
- name: twice
  params: [{name: value, type: string}]
  returns: string
  expr: value + value
- name: ignore
  params: [{name: value, type: int}]
  returns: bool
  expr: 'true'
`)
	o, err := Load(tree, "t")
	if err != nil {
		t.Fatal(err)
	}
	env, err := o.env.Extend(cel.Variable("inputs", mapT))
	if err != nil {
		t.Fatal(err)
	}
	expr := "inputs.value"
	for i := 0; i < 20; i++ {
		expr = "twice(" + expr + ")"
	}
	_, program, err := o.compiler("published").point(env, expr)
	if err != nil {
		t.Fatal(err)
	}
	budget := preparationBudget{}
	if _, err := budget.eval(program, map[string]any{"inputs": map[string]any{"value": strings.Repeat("a", 1024)}}); err == nil || !strings.Contains(err.Error(), "cost limit") {
		t.Fatal("nested helper allocations escaped the preparation cost limit", err)
	}
	if budget.cost < preparationCostLimit {
		t.Fatal("private helper work absent from caller cost", budget.cost)
	}
	_, program, err = o.compiler("published").point(env, "ignore(1 / inputs.zero)")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := program.Eval(map[string]any{"inputs": map[string]any{"zero": int64(0)}}); err == nil {
		t.Fatal("expanded helper skipped evaluation of an unused erroring argument")
	}
}
