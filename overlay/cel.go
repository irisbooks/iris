package overlay

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"
)

// costLimit caps the work one expression may do (cel-go cost units, roughly
// one per operation; a comprehension pays per element). Generous for any
// real book, and the ceiling that makes a pathological rule a skipped rule
// rather than a stuck process.
const costLimit = 5_000_000

var (
	mapT     = cel.MapType(cel.StringType, cel.DynType)
	listMapT = cel.ListType(mapT)
)

// envHandle is a compiled environment for one target.
type envHandle struct{ env *cel.Env }

// baseEnv is the CEL standard library plus the engine's helpers. Helpers
// are part of the bindings contract (BindingsVersion): additive only.
//
//	sum(list) int                 — total of an int list (the CEL stdlib has no sum)
//	quote(string) string          — Go-quoted, for "got" values in messages
//	month_add(string, int) string — "YYYY-MM" advanced by n calendar months
//	floor_to(int, int) int        — floor to a multiple (百円未満切捨て = floor_to(x, 100))
//	date(string) timestamp        — "YYYY-MM-DD" at UTC midnight
//	sums(journals, list(string), timestamp, timestamp) map — accounting.SumBy over the
//	    bound `journals` (posted lines in [from, to] grouped by dotted keys);
//	    see sumsBinding for the shape
func baseEnv() (*cel.Env, error) {
	options := []cel.EnvOption{
		cel.Function("account_matches", cel.Overload("account_matches_selector", []*cel.Type{cel.StringType, mapT}, cel.BoolType, cel.BinaryBinding(accountMatchesBinding))),
		cel.Function("select_accounts", cel.Overload("select_accounts_selector", []*cel.Type{cel.DynType, mapT}, cel.DynType, cel.BinaryBinding(selectAccountsBinding))),
		cel.Function("sum",
			cel.Overload("sum_list", []*cel.Type{cel.ListType(cel.DynType)}, cel.IntType, cel.UnaryBinding(sumList))),
		cel.Function("quote",
			cel.Overload("quote_string", []*cel.Type{cel.StringType}, cel.StringType, cel.UnaryBinding(quoteString))),
		cel.Function("month_add",
			cel.Overload("month_add_string_int", []*cel.Type{cel.StringType, cel.IntType}, cel.StringType, cel.BinaryBinding(monthAdd))),
		cel.Function("floor_to",
			cel.Overload("floor_to_int_int", []*cel.Type{cel.IntType, cel.IntType}, cel.IntType, cel.BinaryBinding(floorTo))),
		cel.Function("date",
			cel.Overload("date_string", []*cel.Type{cel.StringType}, cel.TimestampType, cel.UnaryBinding(dateOf))),
		cel.Function("sums",
			cel.Overload("sums_journals", []*cel.Type{cel.DynType, cel.ListType(cel.StringType), cel.TimestampType, cel.TimestampType}, mapT, cel.FunctionBinding(sumsBinding))),
	}
	return cel.NewEnv(append(options, inventoryBindings()...)...)
}

func monthAdd(a, b ref.Val) ref.Val {
	s, ok := a.(types.String)
	if !ok {
		return types.NewErr("month_add: expected a YYYY-MM string, got %s", a.Type())
	}
	n, ok := b.(types.Int)
	if !ok {
		return types.NewErr("month_add: expected an int, got %s", b.Type())
	}
	t, err := time.Parse("2006-01", string(s))
	if err != nil {
		return types.NewErr("month_add: %q is not YYYY-MM", string(s))
	}
	return types.String(t.AddDate(0, int(n), 0).Format("2006-01"))
}

func floorTo(a, b ref.Val) ref.Val {
	x, ok1 := a.(types.Int)
	m, ok2 := b.(types.Int)
	if !ok1 || !ok2 {
		return types.NewErr("floor_to: expected ints")
	}
	if m <= 0 {
		return types.NewErr("floor_to: multiple must be positive, got %d", m)
	}
	q := x / m
	if x < 0 && x%m != 0 {
		q--
	}
	return q * m
}

func dateOf(v ref.Val) ref.Val {
	s, ok := v.(types.String)
	if !ok {
		return types.NewErr("date: expected a YYYY-MM-DD string, got %s", v.Type())
	}
	t, err := time.Parse("2006-01-02", string(s))
	if err != nil {
		return types.NewErr("date: %q is not YYYY-MM-DD", string(s))
	}
	return types.Timestamp{Time: t}
}

// targetEnv declares the variables a rule of target t may reference.
func targetEnv(base *cel.Env, t Target) (envHandle, error) {
	vars := []cel.EnvOption{cel.Variable("book", mapT)}
	switch t {
	case TargetAsset:
		vars = append(vars, cel.Variable("asset", mapT))
	case TargetAssets:
		vars = append(vars, cel.Variable("assets", listMapT), cel.Variable("asset", mapT))
	case TargetJournal:
		vars = append(vars, cel.Variable("journal", mapT))
	case TargetLine:
		vars = append(vars, cel.Variable("journal", mapT), cel.Variable("line", mapT), cel.Variable("line_index", cel.IntType))
	default:
		return envHandle{}, fmt.Errorf("unknown target %q", t)
	}
	env, err := base.Extend(vars...)
	if err != nil {
		return envHandle{}, err
	}
	return envHandle{env: env}, nil
}

func sumList(v ref.Val) ref.Val {
	l, ok := v.(traits.Lister)
	if !ok {
		return types.NewErr("sum: expected a list, got %s", v.Type())
	}
	if size := l.Size(); types.IsError(size) || size.(types.Int) > validationCollectionLimit {
		return types.WrapErr(fmt.Errorf("%w: sum input collection", errExecutionLimit))
	}
	var total types.Int
	for it := l.Iterator(); it.HasNext() == types.True; {
		e := it.Next()
		i, ok := e.(types.Int)
		if !ok {
			return types.NewErr("sum: element %v is %s, not int", e.Value(), e.Type())
		}
		if i > 0 && total > math.MaxInt64-i || i < 0 && total < math.MinInt64-i {
			return types.NewErr("sum: integer overflow")
		}
		total += i
	}
	return total
}

func quoteString(v ref.Val) ref.Val {
	s, ok := v.(types.String)
	if !ok {
		return types.NewErr("quote: expected a string, got %s", v.Type())
	}
	return types.String(strconv.Quote(string(s)))
}

// functionSpec is one entry of functions.yaml: a named expression bound
// as a CEL function over its declared params. Functions are declared in
// file order and each body is compiled against the functions above it —
// which is what rules out recursion without a separate check.
type functionSpec struct {
	Name    string      `yaml:"name"`
	Doc     string      `yaml:"doc"`
	Params  []paramSpec `yaml:"params"`
	Returns string      `yaml:"returns"`
	Expr    string      `yaml:"expr"`
}

type paramSpec struct {
	Name string `yaml:"name"`
	Type string `yaml:"type"`
}

// functionName is a plain CEL identifier. A dotted name would parse at call
// sites as a receiver call, miss helper expansion and run outside the
// caller's cost budget.
var functionName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func declareFunctions(env *cel.Env, specs []functionSpec) (*cel.Env, error) {
	seen := map[string]bool{}
	for _, f := range specs {
		if f.Name == "" || strings.TrimSpace(f.Expr) == "" {
			return nil, fmt.Errorf("function %q: name and expr are required", f.Name)
		}
		if !functionName.MatchString(f.Name) {
			return nil, fmt.Errorf("function %q: name must be a plain identifier (letters, digits, _)", f.Name)
		}
		if seen[f.Name] {
			return nil, fmt.Errorf("function %q: declared twice", f.Name)
		}
		seen[f.Name] = true
		ret, err := typeNamed(f.Returns)
		if err != nil {
			return nil, fmt.Errorf("function %q: returns: %w", f.Name, err)
		}
		paramTypes := make([]*cel.Type, len(f.Params))
		vars := make([]cel.EnvOption, len(f.Params))
		idParts := []string{f.Name}
		for i, p := range f.Params {
			t, err := typeNamed(p.Type)
			if err != nil {
				return nil, fmt.Errorf("function %q: param %q: %w", f.Name, p.Name, err)
			}
			paramTypes[i] = t
			vars[i] = cel.Variable(p.Name, t)
			idParts = append(idParts, p.Type)
		}
		bodyEnv, err := env.Extend(vars...)
		if err != nil {
			return nil, err
		}
		ast, _, err := compile(bodyEnv, f.Expr)
		if err != nil {
			return nil, fmt.Errorf("function %q: %w", f.Name, err)
		}
		// A body over map values often checks as dyn (a ternary picking
		// a field, say); the declaration is then the author's promise,
		// checked at call time by the evaluator. A concretely typed body
		// must agree with the declaration.
		if out := ast.OutputType(); out.Kind() != cel.DynKind && !ret.IsAssignableType(out) {
			return nil, fmt.Errorf("function %q: body is %s, declared returns %s", f.Name, out, ret)
		}
		// Every executable program inlines declared functions into the
		// caller's tracked evaluation (expandPrivateHelpers). A call that
		// still reaches this binding escaped that expansion and would run
		// with its own cost limit, so it fails instead of evaluating.
		name := f.Name
		binding := func(...ref.Val) ref.Val {
			return types.NewErr("%s: function call was not inlined into the caller's budget", name)
		}
		env, err = env.Extend(cel.Function(f.Name,
			cel.Overload(strings.Join(idParts, "_"), paramTypes, ret, cel.FunctionBinding(binding))))
		if err != nil {
			return nil, fmt.Errorf("function %q: %w", f.Name, err)
		}
	}
	return env, nil
}

// FunctionNamespace is the prefix a book layer calls a package's functions
// by: its ID with hyphens made underscores, so jp-rsu's regime is
// jp_rsu.regime. Package IDs never hold an underscore, so two packages
// never share one.
func FunctionNamespace(id string) string {
	return strings.ReplaceAll(id, "-", "_")
}

// declareSignatures declares a package's functions under its namespace
// (FunctionNamespace) without compiling their bodies again: each body was
// checked in the package's own environment, where its calls to the
// package's other functions resolve. Like declareFunctions' bindings, the
// call fails unless expandPrivateHelpers inlined it.
func declareSignatures(env *cel.Env, namespace string, specs []functionSpec) (*cel.Env, error) {
	for _, f := range specs {
		name := namespace + "." + f.Name
		ret, err := typeNamed(f.Returns)
		if err != nil {
			return nil, fmt.Errorf("function %q: returns: %w", name, err)
		}
		paramTypes := make([]*cel.Type, len(f.Params))
		idParts := []string{namespace, f.Name}
		for i, p := range f.Params {
			if paramTypes[i], err = typeNamed(p.Type); err != nil {
				return nil, fmt.Errorf("function %q: param %q: %w", name, p.Name, err)
			}
			idParts = append(idParts, p.Type)
		}
		binding := func(...ref.Val) ref.Val {
			return types.NewErr("%s: function call was not inlined into the caller's budget", name)
		}
		if env, err = env.Extend(cel.Function(name,
			cel.Overload(strings.Join(idParts, "_"), paramTypes, ret, cel.FunctionBinding(binding)))); err != nil {
			return nil, fmt.Errorf("function %q: %w", name, err)
		}
	}
	return env, nil
}

// typeNamed maps the type vocabulary overlay files use onto CEL types.
func typeNamed(name string) (*cel.Type, error) {
	switch name {
	case "", "dyn":
		return cel.DynType, nil
	case "string":
		return cel.StringType, nil
	case "int":
		return cel.IntType, nil
	case "bool":
		return cel.BoolType, nil
	case "double":
		return cel.DoubleType, nil
	case "timestamp":
		return cel.TimestampType, nil
	case "list":
		return cel.ListType(cel.DynType), nil
	case "map":
		return mapT, nil
	}
	return nil, fmt.Errorf("unknown type %q (dyn | string | int | bool | double | timestamp | list | map)", name)
}

func compile(env *cel.Env, expr string) (*cel.Ast, cel.Program, error) {
	ast, iss := env.Compile(expr)
	if iss != nil && iss.Err() != nil {
		return nil, nil, iss.Err()
	}
	if err := checkWorkflowExpression(ast.Expr(), ""); err != nil {
		return nil, nil, err
	}
	prg, err := env.Program(ast, cel.CostLimit(costLimit))
	if err != nil {
		return nil, nil, err
	}
	return ast, prg, nil
}
