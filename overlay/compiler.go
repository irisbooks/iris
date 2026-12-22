package overlay

import (
	"fmt"

	"cel.dev/cel-go/cel"
	celast "cel.dev/cel-go/common/ast"
)

// exprCompiler compiles every expression of one layer. The layer's caps are
// checked in compile, which each method goes through, so an expression can't
// be compiled without them.
type exprCompiler struct {
	helpers map[string][]functionSpec // the functions the layer may call
	capped  bool                      // a book layer: checkCaps applies
}

// compiler compiles the expressions of o's layer ("published" or "book").
func (o *Overlay) compiler(layer string) exprCompiler {
	return exprCompiler{helpers: o.functionExprs, capped: layer == "book"}
}

// compile parses and checks expr. The functions it calls are not inlined yet,
// so what it returns can't be run.
func (c exprCompiler) compile(env *cel.Env, expr string) (*cel.Ast, error) {
	if c.capped && len(expr) > maxBookLayerExprLen {
		return nil, fmt.Errorf("expression is %d bytes, at most %d", len(expr), maxBookLayerExprLen)
	}
	ast, iss := env.Compile(expr)
	if iss != nil && iss.Err() != nil {
		return nil, iss.Err()
	}
	if c.capped {
		if n := comprehensions(ast); n > maxBookLayerComprehensions {
			return nil, fmt.Errorf("expression uses %d comprehensions, at most %d", n, maxBookLayerComprehensions)
		}
	}
	if err := checkWorkflowExpression(ast.Expr(), ""); err != nil {
		return nil, err
	}
	return ast, nil
}

// comprehensions counts the loops in an expression: each filter, map, exists,
// all, exists_one or transform macro is one. Three over assets, journals and
// lines is the O(n³) ceiling the runtime cost limit then bounds.
func comprehensions(ast *cel.Ast) int {
	root := celast.NavigateAST(ast.NativeRep())
	return len(celast.MatchDescendants(root, celast.KindMatcher(celast.ComprehensionKind)))
}

// program compiles expr with the functions it calls inlined, so they run in
// the same tracked evaluation. The Ast keeps the expression's own checked
// type, for the caller's declarations.
func (c exprCompiler) program(env *cel.Env, expr string) (*cel.Ast, cel.Program, error) {
	ast, err := c.compile(env, expr)
	if err != nil {
		return nil, nil, err
	}
	env, err = env.Extend(eagerResultFunction())
	if err != nil {
		return nil, nil, err
	}
	expanded, err := expandPrivateHelpers(env, ast, c.helpers, false, 32768)
	if err != nil {
		return nil, nil, err
	}
	program, err := env.Program(expanded, cel.CostTracking(expressionAllocationCost{}), cel.CostLimit(costLimit))
	return ast, program, err
}

// boolean is program for a condition.
func (c exprCompiler) boolean(env *cel.Env, expr string) (cel.Program, error) {
	ast, program, err := c.program(env, expr)
	if err != nil {
		return nil, err
	}
	if !cel.BoolType.IsAssignableType(ast.OutputType()) {
		return nil, fmt.Errorf("must be bool, is %s", ast.OutputType())
	}
	return program, nil
}

// point compiles a scalar field hook, which needs no list traversal. The
// functions it reaches are bounded too, so one cannot hide a nested
// comprehension from the preparation budget. Functions that only recipes call
// keep their own limits.
func (c exprCompiler) point(env *cel.Env, expr string) (*cel.Ast, cel.Program, error) {
	ast, err := c.compile(env, expr)
	if err != nil {
		return nil, nil, err
	}
	env, err = env.Extend(eagerResultFunction())
	if err != nil {
		return nil, nil, err
	}
	ast, err = expandPointHelpers(env, ast, c.helpers)
	if err != nil {
		return nil, nil, err
	}
	prg, err := env.Program(ast, cel.CostTracking(expressionAllocationCost{}), cel.CostLimit(preparationCostLimit))
	return ast, prg, err
}

// pointBoolean is point for a condition.
func (c exprCompiler) pointBoolean(env *cel.Env, expr string) (cel.Program, error) {
	ast, prg, err := c.point(env, expr)
	if err != nil {
		return nil, err
	}
	if ast.OutputType() != cel.BoolType && ast.OutputType() != cel.DynType {
		return nil, fmt.Errorf("must be bool, got %s", ast.OutputType())
	}
	return prg, nil
}
