package overlay

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"cel.dev/cel-go/cel"
	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/asset"
	"github.com/irisbooks/iris/accounting/holdings"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/money"
)

// Recipes.
//
// A recipe is a computation the overlay proposes: a pipeline of calls to
// the engine's table primitives (accounting/asset.CallPrimitive) with CEL
// for parameters and predicates, or a pure CEL computation over the
// book's sums. Its output is written into a record — an asset's
// `schedule:`, a filing's `figures:` — together with provenance (overlay
// pin, recipe id, binding and primitive versions, the params), and the
// validator later REPLAYS it: same recipe, same versions, same params,
// and refuses a record that does not reproduce. A recipe embeds
// structure (the switch predicate, the rounding, the concatenation
// order) and may read statutory figures from dated overlay functions;
// a figure it takes as a param, the caller looks up and records.
//
//	id: teiritsu                      # full id is <overlay>.<id>
//	output: schedule                  # schedule | figures
//	description: {en: …, ja: …}
//	params:
//	  - {name: cost, type: int, doc: …}          # int | double | string | bool | month | map | list
//	  - {name: salvage, type: int, default: 1}
//	let: {…}                          # optional, ordered
//	steps:
//	  - id: head
//	    call: declining_table         # a primitive, by name
//	    with: {basis: cost, rate_bp: "int(rate * 10000.0 + 0.5)", salvage: 0, …}
//	    while: double(row.amount) >= double(cost) * guarantee   # keep rows while true
//	result: head + tail               # list of rows, or a map of figures
//
// Every `with` value is a CEL expression unless it is a bare YAML
// number or bool, which is taken literally. A step's rows are bound
// under its id as a list of {period, amount} maps for the steps and
// the result after it.

// OutputKind is what a recipe produces.
type OutputKind string

const (
	OutputSchedule OutputKind = "schedule" // rows of {period, amount}
	OutputFigures  OutputKind = "figures"  // a map of named figures
)

// RecipeParam documents one input.
type RecipeParam struct {
	Name     string
	Type     string // int | double | string | bool | month
	Doc      string
	Required bool
	Default  any
	Enum     []any
}

// Recipe is one compiled recipe.
type Recipe struct {
	ID          string // <overlay>.<name>
	Name        string
	Output      OutputKind
	Description map[string]string
	Params      []RecipeParam
	// Layer is where the recipe came from: "published" or "book".
	Layer string
	Owner string
	// Report lays a report recipe's figures out for a page; nil when the
	// package doesn't (see recipe_report.go).
	Report *RecipeReport

	lets   []namedProgram
	steps  []recipeStep
	result cel.Program
}

type recipeStep struct {
	id       string
	call     string
	with     []stepArg
	whilePrg cel.Program // nil = keep every row
}

type stepArg struct {
	name    string
	literal any // when prg is nil
	prg     cel.Program
}

type recipeSpec struct {
	ID          string            `yaml:"id"`
	Output      OutputKind        `yaml:"output"`
	Description map[string]string `yaml:"description"`
	Params      []recipeParamSpec `yaml:"params"`
	Let         yaml.Node         `yaml:"let"`
	Steps       []stepSpec        `yaml:"steps"`
	Result      string            `yaml:"result"`
	Report      *reportSpec       `yaml:"report"`
}

type recipeParamSpec struct {
	Name    string    `yaml:"name"`
	Type    string    `yaml:"type"`
	Doc     string    `yaml:"doc"`
	Default yaml.Node `yaml:"default"`
	Enum    []any     `yaml:"enum"`
}

type stepSpec struct {
	ID    string    `yaml:"id"`
	Call  string    `yaml:"call"`
	With  yaml.Node `yaml:"with"`
	While string    `yaml:"while"`
}

// paramCELType maps a recipe param type onto the CEL type its variable
// is declared with. A month is a "YYYY-MM" string.
func paramCELType(t string) (*cel.Type, error) {
	switch t {
	case "int":
		return cel.IntType, nil
	case "double":
		return cel.DoubleType, nil
	case "string", "month":
		return cel.StringType, nil
	case "bool":
		return cel.BoolType, nil
	case "map", "account_selector":
		return mapT, nil
	case "list":
		return cel.ListType(cel.DynType), nil
	}
	return nil, fmt.Errorf("unknown param type %q (int | double | string | bool | month | map | list)", t)
}

func compileRecipe(base *cel.Env, overlayID string, spec recipeSpec, helpers map[string][]functionSpec) (*Recipe, error) {
	if !idRe.MatchString(spec.ID) {
		return nil, fmt.Errorf("id %q must be lowercase [a-z0-9-]", spec.ID)
	}
	if spec.Output != OutputSchedule && spec.Output != OutputFigures {
		return nil, fmt.Errorf("output must be schedule or figures, got %q", spec.Output)
	}
	if spec.Description["en"] == "" {
		return nil, fmt.Errorf("description.en is required")
	}
	if strings.TrimSpace(spec.Result) == "" {
		return nil, fmt.Errorf("result is required")
	}
	r := &Recipe{ID: overlayID + "." + spec.ID, Name: spec.ID, Output: spec.Output, Description: spec.Description}

	// Params become typed variables; `book` and `journals` are always in
	// scope so a recipe can read settings and sum the ledger.
	vars := []cel.EnvOption{cel.Variable("book", mapT), cel.Variable("journals", cel.DynType)}
	params, err := compileParams(spec.Params)
	if err != nil {
		return nil, err
	}
	r.Params = params
	if r.Report, err = compileReport(spec.Report, r); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, p := range r.Params {
		seen[p.Name] = true
		t, _ := paramCELType(p.Type)
		vars = append(vars, cel.Variable(p.Name, t))
	}
	env, err := base.Extend(vars...)
	if err != nil {
		return nil, err
	}

	lets, err := orderedPairs(spec.Let)
	if err != nil {
		return nil, fmt.Errorf("let: %w", err)
	}
	for _, p := range lets {
		ast, prg, err := compileWithHelpers(env, p.expr, helpers)
		if err != nil {
			return nil, fmt.Errorf("let %s: %w", p.name, err)
		}
		if env, err = env.Extend(cel.Variable(p.name, ast.OutputType())); err != nil {
			return nil, fmt.Errorf("let %s: %w", p.name, err)
		}
		r.lets = append(r.lets, namedProgram{p.name, prg})
	}

	for _, s := range spec.Steps {
		if !idRe.MatchString(s.ID) || seen[s.ID] {
			return nil, fmt.Errorf("step %q: id must be lowercase [a-z0-9-] and unique among params and steps", s.ID)
		}
		seen[s.ID] = true
		prim, ok := asset.PrimitiveByName(s.Call)
		if !ok {
			return nil, fmt.Errorf("step %s: unknown primitive %q", s.ID, s.Call)
		}
		step := recipeStep{id: s.ID, call: s.Call}
		if s.With.Kind != 0 && s.With.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("step %s: with must be a mapping", s.ID)
		}
		known := map[string]bool{}
		for _, a := range prim.Args {
			known[a.Name] = true
		}
		for i := 0; i+1 < len(s.With.Content); i += 2 {
			k, v := s.With.Content[i].Value, s.With.Content[i+1]
			if !known[k] {
				return nil, fmt.Errorf("step %s: %s takes no argument %q", s.ID, s.Call, k)
			}
			arg := stepArg{name: k}
			switch v.Tag {
			case "!!int", "!!float", "!!bool":
				var lit any
				if err := v.Decode(&lit); err != nil {
					return nil, fmt.Errorf("step %s: %s: %w", s.ID, k, err)
				}
				arg.literal = lit
			default:
				_, prg, err := compileWithHelpers(env, v.Value, helpers)
				if err != nil {
					return nil, fmt.Errorf("step %s: %s: %w", s.ID, k, err)
				}
				arg.prg = prg
			}
			step.with = append(step.with, arg)
		}
		if strings.TrimSpace(s.While) != "" {
			rowEnv, err := env.Extend(cel.Variable("row", mapT))
			if err != nil {
				return nil, err
			}
			if step.whilePrg, err = compileBoolWithHelpers(rowEnv, s.While, helpers); err != nil {
				return nil, fmt.Errorf("step %s: while: %w", s.ID, err)
			}
		}
		r.steps = append(r.steps, step)
		if env, err = env.Extend(cel.Variable(s.ID, listMapT)); err != nil {
			return nil, err
		}
	}

	ast, prg, err := compileWithHelpers(env, spec.Result, helpers)
	if err != nil {
		return nil, fmt.Errorf("result: %w", err)
	}
	if out := ast.OutputType(); out.Kind() != cel.DynKind {
		switch r.Output {
		case OutputSchedule:
			if out.Kind() != cel.ListKind {
				return nil, fmt.Errorf("result: output schedule needs a list of rows, expression is %s", out)
			}
		case OutputFigures:
			if out.Kind() != cel.MapKind {
				return nil, fmt.Errorf("result: output figures needs a map, expression is %s", out)
			}
		}
	}
	r.result = prg
	return r, nil
}

// coerceParam converts a caller-supplied value (JSON numbers, CLI
// strings, YAML scalars) to the param's declared type.
func coerceParam(p RecipeParam, v any) (any, error) {
	switch p.Type {
	case "int":
		n, ok := asset.ArgInt(v)
		if !ok {
			return nil, fmt.Errorf("must be an integer, got %v", v)
		}
		return n, nil
	case "double":
		switch x := v.(type) {
		case float64:
			return x, nil
		case float32:
			return float64(x), nil
		case int:
			return float64(x), nil
		case int64:
			return float64(x), nil
		case string:
			f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
			if err != nil {
				return nil, fmt.Errorf("must be a number, got %q", x)
			}
			return f, nil
		}
		return nil, fmt.Errorf("must be a number, got %v", v)
	case "string":
		switch x := v.(type) {
		case string:
			return x, nil
		case time.Time:
			// YAML reads an unquoted 2026-01-01 as a timestamp; a date
			// param wants the text.
			return x.Format("2006-01-02"), nil
		}
		return fmt.Sprint(v), nil
	case "bool":
		switch x := v.(type) {
		case bool:
			return x, nil
		case string:
			b, err := strconv.ParseBool(x)
			if err != nil {
				return nil, fmt.Errorf("must be true or false, got %q", x)
			}
			return b, nil
		}
		return nil, fmt.Errorf("must be true or false, got %v", v)
	case "month":
		m, err := asset.ArgMonth(v)
		if err != nil {
			return nil, err
		}
		return m.Format("2006-01"), nil
	case "account_selector":
		return accountSelector(v)
	case "map":
		switch x := v.(type) {
		case map[string]any:
			return normalizeParamContainer(x), nil
		case map[any]any:
			out := make(map[string]any, len(x))
			for k, val := range x {
				out[fmt.Sprint(k)] = val
			}
			return normalizeParamContainer(out), nil
		}
		return nil, fmt.Errorf("must be a map, got %T", v)
	case "list":
		if l, ok := v.([]any); ok {
			return normalizeParamContainer(l), nil
		}
		return nil, fmt.Errorf("must be a list, got %T", v)
	}
	return nil, fmt.Errorf("unknown param type %q", p.Type)
}

// coerceParams applies defaults and types to a caller's params and
// rejects unknown names.
func (r *Recipe) coerceParams(in map[string]any) (map[string]any, error) {
	return coerceParams(r.Params, in, false)
}

func coerceParams(params []RecipeParam, in map[string]any, partial bool) (map[string]any, error) {
	out := make(map[string]any, len(params))
	for _, p := range params {
		v, ok := in[p.Name]
		if !ok || v == nil {
			if partial {
				continue
			}
			if p.Required {
				return nil, fmt.Errorf("param %s is required", p.Name)
			}
			out[p.Name] = p.Default
			continue
		}
		c, err := checkedParam(p, v)
		if err != nil {
			return nil, fmt.Errorf("param %s: %w", p.Name, err)
		}
		out[p.Name] = c
	}
	for k := range in {
		found := false
		for _, p := range params {
			if p.Name == k {
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("unknown param %q", k)
		}
	}
	return out, nil
}

// RunContext is what a recipe may read besides its params.
type RunContext struct {
	Book     book.Config
	Journals []book.Journal // for sums(); nil when the caller has none
	// Sums streams an accepted ledger snapshot, including successive account
	// selections, when Journals is not loaded. The host must cap scanned input
	// at 100,000 lines and returned groups at 4,096 before allocating them;
	// the evaluator also charges the returned work to the request budget.
	Sums func(keys []string, from, to time.Time, selectors []map[string]any) (accounting.SumStatement, error)
	// Packages is where a package suite's extra packages are found before
	// this iris's own: a Book's copies, the download cache. Nil reads only
	// what this iris carries.
	Packages          Source
	budget            *executionBudget
	primitiveVersions map[string]int // Non-nil only for exact recorded-version replay.
	recordedPolicies  map[string]map[string]any
}

// RecipeResult is a recipe's proposal plus the provenance to record with
// it. Exactly one of Rows / Figures is set, per the recipe's Output.
type RecipeResult struct {
	Recipe  *Recipe
	Rows    []book.ScheduleRow
	Figures map[string]any
	// Source is the provenance: overlay pin, recipe id, binding and
	// primitive versions, and the params as coerced.
	Source book.RecipeSource
}

// Recipe looks a recipe up by full id (`jp-declining-balance.teiritsu`).
func (o *Overlay) Recipe(id string) *Recipe {
	for _, r := range o.Recipes {
		if r.ID == id {
			return r
		}
	}
	return nil
}

// RunRecipe evaluates recipe id with params. The result is a proposal —
// nothing is written; the caller records it (and the Source) on the
// record a person reviews.
func (o *Overlay) RunRecipe(id string, params map[string]any, rc RunContext) (*RecipeResult, error) {
	return o.runRecipe(id, params, rc, true)
}

func (o *Overlay) runRecipe(id string, params map[string]any, rc RunContext, defaultsEnabled bool) (*RecipeResult, error) {
	if rc.budget == nil {
		rc.budget = newExecutionBudget()
	}
	budget := rc.budget
	if budget.config(rc.Book) != nil || budget.input(params) != nil {
		return nil, budget.err
	}
	if len(rc.Journals) > validationCollectionLimit {
		return nil, budget.fail("recipe journal collection input")
	}
	ledgerLines, accountBytes := 0, 0
	ledgerStartBytes := budget.inputBytes
	for _, journal := range rc.Journals {
		ledgerLines += len(journal.Lines)
		if ledgerLines > validationCollectionLimit {
			return nil, budget.fail("recipe ledger line input")
		}
		for _, line := range journal.Lines {
			accountBytes += len(line.Account)
			budget.inputBytes += 128 + len(line.Account) + len(line.Memo) + len(line.Lot) + len(line.Unit)
			if budget.input(line.Extra) != nil {
				return nil, budget.err
			}
		}
	}
	r := o.Recipe(id)
	if r == nil {
		return nil, fmt.Errorf("overlay %s: no recipe %q", o.ID, id)
	}
	defaults := map[string]any{}
	var err error
	if defaultsEnabled {
		defaults, err = settingsParams(rc.Book, r.Owner, "recipes", r.ID)
		if err != nil {
			return nil, err
		}
	}
	for k, v := range params {
		defaults[k] = v
	}
	coerced, err := r.coerceParams(defaults)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", id, err)
	}
	if defaultsEnabled {
		for _, p := range r.Params {
			if p.Type == "account_selector" {
				if err := budget.charge(uint64(ledgerLines+accountBytes) + 1); err != nil {
					return nil, err
				}
				value, err := freezeSelector(coerced[p.Name], rc.Journals)
				if err != nil {
					return nil, fmt.Errorf("param %s: %w", p.Name, err)
				}
				coerced[p.Name] = value
			}
		}
	}
	if err := budget.input(coerced); err != nil {
		return nil, err
	}
	usedPrimitives := map[string]int{}
	usedPolicies := map[string]map[string]any{}
	resolvePolicy := func(id string) (holdings.Policy, error) {
		p, snapshot, err := o.inventoryPolicy(rc.Book, id, r.Owner, rc.recordedPolicies, budget)
		if err == nil {
			usedPolicies[id] = snapshot
		}
		return p, err
	}
	act := map[string]any{"book": bindBook(rc.Book), "journals": journalSet{journals: rc.Journals, sums: rc.Sums, budget: budget, lines: ledgerLines, inputBytes: budget.inputBytes - ledgerStartBytes, accountBytes: accountBytes, book: rc.Book, policy: resolvePolicy, usedPrimitives: usedPrimitives, primitiveVersions: rc.primitiveVersions}}
	for k, v := range coerced {
		act[k] = v
	}
	for _, l := range r.lets {
		v, err := budget.eval(l.prg, act)
		if err != nil {
			return nil, fmt.Errorf("%s: let %s: %w", id, l.name, err)
		}
		act[l.name] = v
	}
	res := &RecipeResult{Recipe: r, Source: book.RecipeSource{
		Overlay: o.SourceFor(r), Recipe: r.ID, Bindings: BindingsVersion, Params: coerced, InventoryPolicies: usedPolicies, Primitives: usedPrimitives,
	}}
	for _, s := range r.steps {
		args := make(map[string]any, len(s.with))
		for _, a := range s.with {
			if a.prg == nil {
				args[a.name] = a.literal
				continue
			}
			v, err := budget.eval(a.prg, act)
			if err != nil {
				return nil, fmt.Errorf("%s: step %s: %s: %w", id, s.id, a.name, err)
			}
			args[a.name], err = limitedNative(v)
			if err != nil {
				return nil, budget.fail("recipe argument allocation")
			}
		}
		if err := budget.table(s.call, args); err != nil {
			return nil, err
		}
		if rc.primitiveVersions != nil && rc.primitiveVersions[s.call] == 1 {
			if err := budget.legacyTable(s.call, args); err != nil {
				return nil, err
			}
		}
		prim, _ := asset.PrimitiveByName(s.call)
		if rc.primitiveVersions != nil {
			version, exists := rc.primitiveVersions[s.call]
			if !exists {
				return nil, fmt.Errorf("%s: recorded primitive version for %s is missing", id, s.call)
			}
			prim, exists = asset.PrimitiveByVersion(s.call, version)
			if !exists {
				return nil, fmt.Errorf("%s: primitive %s@%d is unavailable", id, s.call, version)
			}
		}
		rows, err := asset.CallPrimitiveVersion(s.call, prim.Version, args)
		if err != nil {
			return nil, fmt.Errorf("%s: step %s: %w", id, s.id, err)
		}
		if res.Source.Primitives == nil {
			res.Source.Primitives = map[string]int{}
		}
		res.Source.Primitives[s.call] = prim.Version
		kept := make([]any, 0, len(rows))
		for _, row := range rows {
			m := map[string]any{"period": row.Period.Format("2006-01"), "amount": row.Amount}
			if s.whilePrg != nil {
				rowAct := map[string]any{"row": m}
				for k, v := range act {
					rowAct[k] = v
				}
				ok, err := budget.bool(s.whilePrg, rowAct)
				if err != nil {
					return nil, fmt.Errorf("%s: step %s: while: %w", id, s.id, err)
				}
				if !ok {
					break
				}
			}
			kept = append(kept, m)
		}
		act[s.id] = kept
	}
	out, err := budget.eval(r.result, act)
	if err != nil {
		return nil, fmt.Errorf("%s: result: %w", id, err)
	}
	value, err := limitedNative(out)
	if err != nil {
		return nil, budget.fail("recipe result allocation")
	}
	if err := checkWorkflowValue(value, ""); err != nil {
		return nil, fmt.Errorf("%s: result: %w", id, err)
	}
	switch r.Output {
	case OutputSchedule:
		rows, err := rowsFromNative(value)
		if err != nil {
			return nil, fmt.Errorf("%s: result: %w", id, err)
		}
		res.Rows = rows
	case OutputFigures:
		m, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: result must be a figures map", id)
		}
		res.Figures = normalizeFigures(m)
	}
	return res, nil
}

// rowsFromNative converts a CEL list of {period, amount} maps to rows.
func rowsFromNative(raw any) ([]book.ScheduleRow, error) {
	list, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("schedule result must be a row list")
	}
	rows := make([]book.ScheduleRow, 0, len(list))
	var total int64 // what reads the rows adds them up
	for i, e := range list {
		m, ok := e.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("row %d is not a {period, amount} map", i)
		}
		p, err := asset.ArgMonth(m["period"])
		if err != nil {
			return nil, fmt.Errorf("row %d: period: %w", i, err)
		}
		amt, ok := asset.ArgInt(m["amount"])
		if !ok {
			return nil, fmt.Errorf("row %d: amount %v is not an integer", i, m["amount"])
		}
		if total, err = money.Add(total, amt); err != nil {
			return nil, fmt.Errorf("row %d: the rows' total: %w", i, err)
		}
		rows = append(rows, book.ScheduleRow{Period: p, Amount: amt})
	}
	return rows, nil
}

// normalizeFigures makes a figures map YAML-friendly: integral doubles
// become int64 so a figure never renders as 1.234e+06.
func normalizeFigures(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		switch x := v.(type) {
		case float64:
			if x == math.Trunc(x) && math.Abs(x) < 1<<53 {
				out[k] = int64(x)
			} else {
				out[k] = x
			}
		case map[string]any:
			out[k] = normalizeFigures(x)
		default:
			out[k] = v
		}
	}
	return out
}

// replayAsset re-runs the recipe an asset's schedule_source names and
// compares. A source this binary cannot honour (another overlay or
// version, a missing recipe, newer bindings or primitives) is a warning:
// the table is checked for shape only. A run that does not reproduce
// the recorded rows is an error — the record did not come from its
// declared inputs.
//
// On a disposed asset only the rows before the disposal month are
// replayed. The recipe computes the full life; the disposal-period row
// (a partial year, 月割 or not, per the jurisdiction) is the owner's,
// and the validator only checks it does not overshoot the total.
func (o *Overlay) replayAsset(cfg book.Config, a book.Asset) []book.Issue {
	return o.replayAssetWithBudget(cfg, a, newExecutionBudget())
}

func (o *Overlay) replayAssetWithBudget(cfg book.Config, a book.Asset, budget *executionBudget) []book.Issue {
	src := a.ScheduleSource
	if src == nil || len(a.Schedule) == 0 {
		return nil
	}
	warn := func(reason string) []book.Issue {
		return []book.Issue{book.NewIssue("warning", a.FilePath, bookmsg.OverlayReplayUnavailable,
			map[string]any{"recipe": src.Recipe, "what": "schedule", "reason": reason})}
	}
	ro, ok := o.replayOverlay(src.Overlay, o.Recipe(src.Recipe))
	if !ok {
		return warn(fmt.Sprintf("recorded under %s, this iris evaluates %s", src.Overlay, o.SourceFor(o.Recipe(src.Recipe))))
	}
	recipe := ro.Recipe(src.Recipe)
	if recipe == nil {
		return warn(fmt.Sprintf("no recipe %s in %s", src.Recipe, ro.Pin()))
	}
	if src.Overlay != ro.SourceFor(recipe) {
		return warn(fmt.Sprintf("recorded under %s, this iris evaluates %s", src.Overlay, ro.SourceFor(recipe)))
	}
	if src.Bindings > BindingsVersion {
		return warn(fmt.Sprintf("recorded with bindings v%d, this iris implements v%d", src.Bindings, BindingsVersion))
	}
	for name, ver := range src.Primitives {
		if _, ok := asset.PrimitiveByVersion(name, ver); !ok {
			return warn(fmt.Sprintf("primitive %s@%d is not in this iris", name, ver))
		}
	}
	versions := src.Primitives
	if versions == nil {
		versions = map[string]int{}
	}
	res, err := ro.runRecipe(src.Recipe, src.Params, RunContext{Book: cfg, budget: budget, primitiveVersions: versions}, false)
	if err != nil {
		return []book.Issue{book.NewIssue("error", a.FilePath, bookmsg.OverlayRecipeError,
			map[string]any{"recipe": src.Recipe, "err": err.Error()})}
	}
	recorded, replayed := a.Schedule, res.Rows
	if a.Disposal != nil && !a.Disposal.Date.IsZero() {
		recorded = rowsBefore(recorded, a.Disposal.Date.Time)
		replayed = rowsBefore(replayed, a.Disposal.Date.Time)
	}
	if detail := diffRows(recorded, replayed); detail != "" {
		return []book.Issue{book.NewIssue("error", a.FilePath, bookmsg.OverlayReplayMismatch,
			map[string]any{"recipe": src.Recipe, "overlay": src.Overlay, "what": "schedule", "detail": detail})}
	}
	return nil
}

// rowsBefore returns the rows whose period is before t's calendar month.
func rowsBefore(rows []book.ScheduleRow, t time.Time) []book.ScheduleRow {
	cut := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	for i, r := range rows {
		if !r.Period.Before(cut) {
			return rows[:i]
		}
	}
	return rows
}

// diffRows describes the first difference between a recorded table and
// a replayed one, or "" when they match.
func diffRows(recorded, replayed []book.ScheduleRow) string {
	for i := range recorded {
		if i >= len(replayed) {
			return fmt.Sprintf("recorded %d rows, replay produced %d", len(recorded), len(replayed))
		}
		a, b := recorded[i], replayed[i]
		if a.Period.Format("2006-01") != b.Period.Format("2006-01") || a.Amount != b.Amount {
			return fmt.Sprintf("row %d: recorded %s %d, replay %s %d", i+1,
				a.Period.Format("2006-01"), a.Amount, b.Period.Format("2006-01"), b.Amount)
		}
	}
	if len(replayed) > len(recorded) {
		return fmt.Sprintf("recorded %d rows, replay produced %d", len(recorded), len(replayed))
	}
	return ""
}

// DiffFigures describes the first difference between recorded and
// replayed figures, or "" when they match. Keys are compared as sets;
// values by their printed form (an int64 42 and a float 42.0 agree).
func DiffFigures(recorded, replayed map[string]any) string {
	keys := make([]string, 0, len(recorded)+len(replayed))
	seen := map[string]bool{}
	for k := range recorded {
		keys = append(keys, k)
		seen[k] = true
	}
	for k := range replayed {
		if !seen[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		a, aok := recorded[k]
		b, bok := replayed[k]
		switch {
		case !aok:
			return fmt.Sprintf("%s: not recorded, replay has %v", k, b)
		case !bok:
			return fmt.Sprintf("%s: recorded %v, replay has no such figure", k, a)
		case fmt.Sprint(a) != fmt.Sprint(b):
			return fmt.Sprintf("%s: recorded %v, replay %v", k, a, b)
		}
	}
	return ""
}

// ValidateFiling replays the recipe a filing's source names over the
// book's journals and compares the figures — the reconciliation
// validator: a filing whose figures no longer follow from the ledger is
// refused until the recipe is re-run (or the ledger change reverted).
func (o *Overlay) ValidateFiling(cfg book.Config, f book.Filing, rel string, journals []book.Journal) []book.Issue {
	return o.ValidateFilingWithContext(f, rel, RunContext{Book: cfg, Journals: journals})
}

// ValidateFilingWithContext accepts the same source and provenance checks
// with a request-local streaming sums callback.
func (o *Overlay) ValidateFilingWithContext(f book.Filing, rel string, rc RunContext) []book.Issue {
	return NewValidation(o, rc.Book, nil).validateFiling(f, rel, rc)
}

func (o *Overlay) validateFilingWithContext(f book.Filing, rel string, rc RunContext) []book.Issue {
	src := f.Source
	if src.JournalPaths != "" && src.JournalPaths != book.JournalPathsBookRelativeV1 {
		return []book.Issue{book.NewIssue("error", rel, bookmsg.OverlayRecipeError,
			map[string]any{"recipe": src.Recipe, "err": "unsupported recorded journal path contract"})}
	}
	warn := func(reason string) []book.Issue {
		return []book.Issue{book.NewIssue("warning", rel, bookmsg.OverlayReplayUnavailable,
			map[string]any{"recipe": src.Recipe, "what": "figures", "reason": reason})}
	}
	ro, ok := o.replayOverlay(src.Overlay, o.Recipe(src.Recipe))
	if !ok {
		return warn(fmt.Sprintf("recorded under %s, this iris evaluates %s", src.Overlay, o.SourceFor(o.Recipe(src.Recipe))))
	}
	recipe := ro.Recipe(src.Recipe)
	if recipe == nil {
		return warn(fmt.Sprintf("no recipe %s in %s", src.Recipe, ro.Pin()))
	}
	if recipe.Output != OutputFigures {
		return warn(fmt.Sprintf("%s produces a %s, not figures", src.Recipe, recipe.Output))
	}
	if src.Overlay != ro.SourceFor(recipe) {
		return warn(fmt.Sprintf("recorded under %s, this iris evaluates %s", src.Overlay, ro.SourceFor(recipe)))
	}
	if src.Bindings > BindingsVersion {
		return warn(fmt.Sprintf("recorded with bindings v%d, this iris implements v%d", src.Bindings, BindingsVersion))
	}
	rc.primitiveVersions = src.Primitives
	rc.recordedPolicies = src.InventoryPolicies
	if rc.recordedPolicies == nil {
		rc.recordedPolicies = map[string]map[string]any{}
	}
	if rc.primitiveVersions == nil {
		rc.primitiveVersions = map[string]int{}
	}
	res, err := ro.runRecipe(src.Recipe, src.Params, rc, false)
	if err != nil {
		return []book.Issue{book.NewIssue("error", rel, bookmsg.OverlayRecipeError,
			map[string]any{"recipe": src.Recipe, "err": err.Error()})}
	}
	if detail := DiffFigures(f.Figures, res.Figures); detail != "" {
		return []book.Issue{book.NewIssue("error", rel, bookmsg.OverlayReplayMismatch,
			map[string]any{"recipe": src.Recipe, "overlay": src.Overlay, "what": "figures", "detail": detail})}
	}
	return nil
}
