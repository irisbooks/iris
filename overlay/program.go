package overlay

import (
	"fmt"
	"maps"
	"strings"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"
	exprpb "google.golang.org/genproto/googleapis/api/expr/v1alpha1"
)

type expressionAllocationCost struct{}

const eagerResult = "@iris_eager_result"

func eagerResultFunction() cel.EnvOption {
	return cel.Function(eagerResult, cel.Overload("iris_eager_result", []*cel.Type{cel.DynType, cel.DynType}, cel.DynType,
		cel.BinaryBinding(func(_ ref.Val, result ref.Val) ref.Val { return result })))
}

// Charge string allocations by bytes, including intermediate helper results.
// The ordinary CEL operation limit alone does not bound concatenated strings.
func (expressionAllocationCost) CallCost(function string, _ string, args []ref.Val, result ref.Val) *uint64 {
	cost := uint64(1)
	charged := false
	if value, ok := result.(types.String); ok {
		cost += uint64(len(value))
		charged = true
	} else if value, ok := result.(traits.Sizer); ok {
		if size, ok := value.Size().(types.Int); ok && size > 0 {
			cost += uint64(size)
			charged = true
		}
	}
	if function == "sum" && len(args) == 1 {
		if list, ok := args[0].(traits.Lister); ok {
			if size, ok := list.Size().(types.Int); ok && size > 0 {
				cost += uint64(size)
				charged = true
			}
		}
	}
	if function == "account_matches" && len(args) == 2 {
		if account, ok := args[0].(types.String); ok {
			cost += uint64(len(account))
		}
		// The selector conversion/traversal is native work, beyond the CEL
		// call itself. Selectors have at most one bounded value/list.
		if selector, ok := args[1].(traits.Mapper); ok {
			for iterator := selector.Iterator(); iterator.HasNext() == types.True; {
				value := selector.Get(iterator.Next())
				if size, ok := value.(traits.Sizer); ok {
					if count, ok := size.Size().(types.Int); ok && count > 0 {
						cost += uint64(count)
					}
				}
			}
			charged = true
		}
	}
	if charged {
		return &cost
	}
	return nil
}

// Private helpers run inside the caller's tracked program. The legacy function
// binding evaluates a separate program and therefore cannot charge its work to
// this preparation budget. Expand private bodies with eager, single-evaluation
// parameter bindings; no other package's helper environment participates.
func expandPointHelpers(env *cel.Env, ast *cel.Ast, helpers map[string][]functionSpec) (*cel.Ast, error) {
	return expandPrivateHelpers(env, ast, helpers, true, 4096)
}

func expandPrivateHelpers(env *cel.Env, ast *cel.Ast, helpers map[string][]functionSpec, scalar bool, nodeLimit int64) (*cel.Ast, error) {
	base, err := baseEnv()
	if err != nil {
		return nil, err
	}
	engineFunctions := base.Functions()
	nodes, names := int64(0), 0
	// namespace is the package whose function body is being expanded ("" for
	// the caller's own expression and a book's own functions): in a package's
	// body a plain call names that package's function, never the book's.
	var expand func(*exprpb.Expr, map[string]string, map[string]bool, string) (*exprpb.Expr, error)
	expand = func(original *exprpb.Expr, params map[string]string, stack map[string]bool, namespace string) (*exprpb.Expr, error) {
		if original == nil {
			return nil, nil
		}
		nodes++
		if nodes > nodeLimit {
			return nil, fmt.Errorf("expression/helper expansion exceeds %d nodes", nodeLimit)
		}
		e := cloneExpressionNode(original)
		e.Id = nodes
		if scalar && e.GetComprehensionExpr() != nil {
			return nil, fmt.Errorf("field preparation expressions/helpers must be scalar; comprehensions are unsupported")
		}
		if scalar && len(e.GetConstExpr().GetStringValue()) > 4096 {
			return nil, fmt.Errorf("preparation string literal exceeds 4096 bytes")
		}
		if ident := e.GetIdentExpr(); ident != nil && params[ident.Name] != "" {
			ident.Name = params[ident.Name]
		}
		child := func(expr **exprpb.Expr) error {
			var err error
			*expr, err = expand(*expr, params, stack, namespace)
			return err
		}
		if loop := e.GetComprehensionExpr(); loop != nil {
			if err := child(&loop.IterRange); err != nil {
				return nil, err
			}
			if err := child(&loop.AccuInit); err != nil {
				return nil, err
			}
			inner := maps.Clone(params)
			delete(inner, loop.AccuVar)
			delete(inner, loop.IterVar)
			delete(inner, loop.IterVar2)
			for _, part := range []**exprpb.Expr{&loop.LoopCondition, &loop.LoopStep} {
				value, err := expand(*part, inner, stack, namespace)
				if err != nil {
					return nil, err
				}
				*part = value
			}
			resultParams := maps.Clone(params)
			delete(resultParams, loop.AccuVar)
			value, err := expand(loop.Result, resultParams, stack, namespace)
			if err != nil {
				return nil, err
			}
			loop.Result = value
		}
		if selectExpr := e.GetSelectExpr(); selectExpr != nil {
			if err := child(&selectExpr.Operand); err != nil {
				return nil, err
			}
		}
		if list := e.GetListExpr(); list != nil {
			for i := range list.Elements {
				if err := child(&list.Elements[i]); err != nil {
					return nil, err
				}
			}
		}
		if object := e.GetStructExpr(); object != nil {
			for _, entry := range object.Entries {
				nodes++
				entry.Id = nodes
				if key, ok := entry.KeyKind.(*exprpb.Expr_CreateStruct_Entry_MapKey); ok {
					if err := child(&key.MapKey); err != nil {
						return nil, err
					}
				}
				if err := child(&entry.Value); err != nil {
					return nil, err
				}
			}
		}
		if call := e.GetCallExpr(); call != nil {
			// A checked expression names a package's function in full
			// (jp_rsu.regime); a function body is only parsed, so there the
			// same call reads as a method of an identifier.
			if target := call.GetTarget().GetIdentExpr(); target != nil && params[target.Name] == "" && helpers[target.Name+"."+call.Function] != nil {
				call.Function, call.Target = target.Name+"."+call.Function, nil
			} else if namespace != "" && call.Target == nil && helpers[namespace+"."+call.Function] != nil {
				call.Function = namespace + "." + call.Function
			}
			if err := child(&call.Target); err != nil {
				return nil, err
			}
			for i := range call.Args {
				if err := child(&call.Args[i]); err != nil {
					return nil, err
				}
			}
			// In a package's body a plain name that isn't the package's own
			// function is the engine's, even where the book has one.
			if specs := helpers[call.Function]; len(specs) > 0 && (namespace == "" || strings.Contains(call.Function, ".")) {
				if engineFunctions[call.Function] != nil {
					return nil, fmt.Errorf("private helper %s cannot override an engine function", call.Function)
				}
				if len(specs) != 1 || call.Target != nil || len(specs[0].Params) != len(call.Args) {
					return nil, fmt.Errorf("private helper %s requires one unambiguous global signature", call.Function)
				}
				if stack[call.Function] {
					return nil, fmt.Errorf("private helper cycle at %s", call.Function)
				}
				parsed, issues := env.Parse(specs[0].Expr)
				if issues != nil && issues.Err() != nil {
					return nil, issues.Err()
				}
				bindings := map[string]string{}
				for _, param := range specs[0].Params {
					names++
					bindings[param.Name] = fmt.Sprintf("@iris_arg_%d", names)
				}
				inner := ""
				if dot := strings.LastIndex(call.Function, "."); dot >= 0 {
					inner = call.Function[:dot]
				}
				stack[call.Function] = true
				body, err := expand(parsed.Expr(), bindings, stack, inner)
				delete(stack, call.Function)
				if err != nil {
					return nil, err
				}
				for i := len(call.Args) - 1; i >= 0; i-- {
					name := bindings[specs[0].Params[i].Name]
					// An empty-range comprehension is a CEL let binding: its
					// accumulator initializer runs once and the loop never runs.
					// The generated @ names cannot be captured by source CEL.
					nodes += 7
					body = &exprpb.Expr{Id: nodes, ExprKind: &exprpb.Expr_ComprehensionExpr{ComprehensionExpr: &exprpb.Expr_Comprehension{
						IterVar:       "__iris_unused",
						IterRange:     &exprpb.Expr{Id: nodes - 1, ExprKind: &exprpb.Expr_ListExpr{ListExpr: &exprpb.Expr_CreateList{}}},
						AccuVar:       name,
						AccuInit:      call.Args[i],
						LoopCondition: &exprpb.Expr{Id: nodes - 2, ExprKind: &exprpb.Expr_ConstExpr{ConstExpr: &exprpb.Constant{ConstantKind: &exprpb.Constant_BoolValue{BoolValue: false}}}},
						LoopStep:      &exprpb.Expr{Id: nodes - 3, ExprKind: &exprpb.Expr_IdentExpr{IdentExpr: &exprpb.Expr_Ident{Name: name}}},
						// CEL may lazily initialize an unused accumulator. Force
						// the argument before returning the expanded body so an
						// unused erroring argument keeps its original semantics.
						Result: &exprpb.Expr{Id: nodes - 4, ExprKind: &exprpb.Expr_CallExpr{CallExpr: &exprpb.Expr_Call{Function: eagerResult, Args: []*exprpb.Expr{
							{Id: nodes - 5, ExprKind: &exprpb.Expr_IdentExpr{IdentExpr: &exprpb.Expr_Ident{Name: name}}}, body,
						}}}},
					}}}
				}
				if nodes > nodeLimit {
					return nil, fmt.Errorf("expression/helper expansion exceeds %d nodes", nodeLimit)
				}
				return body, nil
			}
		}
		return e, nil
	}
	expr, err := expand(ast.Expr(), nil, map[string]bool{}, "")
	if err != nil {
		return nil, err
	}
	checked, issues := env.Check(cel.ParsedExprToAst(&exprpb.ParsedExpr{Expr: expr, SourceInfo: &exprpb.SourceInfo{}}))
	if issues != nil && issues.Err() != nil {
		return nil, issues.Err()
	}
	return checked, nil
}

// Copy just one node: recursively cloning every subtree before walking it
// would make expansion allocate quadratically for deeply nested source.
func cloneExpressionNode(source *exprpb.Expr) *exprpb.Expr {
	e := &exprpb.Expr{Id: source.Id, ExprKind: source.ExprKind}
	switch value := source.ExprKind.(type) {
	case *exprpb.Expr_IdentExpr:
		e.ExprKind = &exprpb.Expr_IdentExpr{IdentExpr: &exprpb.Expr_Ident{Name: value.IdentExpr.Name}}
	case *exprpb.Expr_SelectExpr:
		v := value.SelectExpr
		e.ExprKind = &exprpb.Expr_SelectExpr{SelectExpr: &exprpb.Expr_Select{Operand: v.Operand, Field: v.Field, TestOnly: v.TestOnly}}
	case *exprpb.Expr_CallExpr:
		v := value.CallExpr
		e.ExprKind = &exprpb.Expr_CallExpr{CallExpr: &exprpb.Expr_Call{Target: v.Target, Function: v.Function, Args: append([]*exprpb.Expr(nil), v.Args...)}}
	case *exprpb.Expr_ListExpr:
		v := value.ListExpr
		e.ExprKind = &exprpb.Expr_ListExpr{ListExpr: &exprpb.Expr_CreateList{Elements: append([]*exprpb.Expr(nil), v.Elements...), OptionalIndices: v.OptionalIndices}}
	case *exprpb.Expr_StructExpr:
		v := value.StructExpr
		entries := make([]*exprpb.Expr_CreateStruct_Entry, len(v.Entries))
		for i, entry := range v.Entries {
			entries[i] = &exprpb.Expr_CreateStruct_Entry{Id: entry.Id, KeyKind: entry.KeyKind, Value: entry.Value, OptionalEntry: entry.OptionalEntry}
			if key, ok := entry.KeyKind.(*exprpb.Expr_CreateStruct_Entry_MapKey); ok {
				entries[i].KeyKind = &exprpb.Expr_CreateStruct_Entry_MapKey{MapKey: key.MapKey}
			}
		}
		e.ExprKind = &exprpb.Expr_StructExpr{StructExpr: &exprpb.Expr_CreateStruct{MessageName: v.MessageName, Entries: entries}}
	case *exprpb.Expr_ComprehensionExpr:
		v := value.ComprehensionExpr
		e.ExprKind = &exprpb.Expr_ComprehensionExpr{ComprehensionExpr: &exprpb.Expr_Comprehension{
			IterVar: v.IterVar, IterVar2: v.IterVar2, IterRange: v.IterRange, AccuVar: v.AccuVar, AccuInit: v.AccuInit,
			LoopCondition: v.LoopCondition, LoopStep: v.LoopStep, Result: v.Result,
		}}
	}
	return e
}

// Keep the original checked type for caller declarations, while the executable
// program includes every private helper in the same tracked evaluation.
func compileWithHelpers(env *cel.Env, expr string, helpers map[string][]functionSpec) (*cel.Ast, cel.Program, error) {
	ast, _, err := compile(env, expr)
	if err != nil {
		return nil, nil, err
	}
	env, err = env.Extend(eagerResultFunction())
	if err != nil {
		return nil, nil, err
	}
	expanded, err := expandPrivateHelpers(env, ast, helpers, false, 32768)
	if err != nil {
		return nil, nil, err
	}
	program, err := env.Program(expanded, cel.CostTracking(expressionAllocationCost{}), cel.CostLimit(costLimit))
	return ast, program, err
}

func compileBoolWithHelpers(env *cel.Env, expr string, helpers map[string][]functionSpec) (cel.Program, error) {
	ast, program, err := compileWithHelpers(env, expr, helpers)
	if err != nil {
		return nil, err
	}
	if !cel.BoolType.IsAssignableType(ast.OutputType()) {
		return nil, fmt.Errorf("must be bool, is %s", ast.OutputType())
	}
	return program, nil
}
