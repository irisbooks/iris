package overlay

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"cel.dev/cel-go/cel"
	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

// Target names what one rule is evaluated against.
type Target string

const (
	TargetAsset   Target = "asset"   // once per asset
	TargetAssets  Target = "assets"  // once per asset, with every asset in scope (cross-asset checks)
	TargetJournal Target = "journal" // once per journal
	TargetLine    Target = "line"    // once per journal line
)

// Rule is one compiled assertion.
type Rule struct {
	ID       string
	Target   Target
	Severity string
	// Messages holds the `{{.key}}` templates per language ("en" always).
	Messages map[string]string
	// Layer is where the rule came from: "published" or "book".
	Layer     string
	Owner     string
	Params    []RecipeParam
	When      string
	Assertion string

	when   cel.Program // nil = always
	lets   []namedProgram
	assert cel.Program
	args   []namedProgram
}

type namedProgram struct {
	name string
	prg  cel.Program
}

// ruleSpec is the YAML shape of one entry under `rules:`. let/args are
// yaml.Node so their key order survives — each let sees the ones before it.
type ruleSpec struct {
	ID       string            `yaml:"id"`
	Target   Target            `yaml:"target"`
	Severity string            `yaml:"severity"`
	When     string            `yaml:"when"`
	Params   []recipeParamSpec `yaml:"params"`
	Let      yaml.Node         `yaml:"let"`
	Assert   string            `yaml:"assert"`
	Args     yaml.Node         `yaml:"args"`
	Message  map[string]string `yaml:"message"`
}

func compileRule(h envHandle, spec ruleSpec, helpers map[string][]functionSpec) (*Rule, error) {
	if spec.ID == "" {
		return nil, fmt.Errorf("id is required")
	}
	if strings.TrimSpace(spec.Assert) == "" {
		return nil, fmt.Errorf("assert is required")
	}
	if spec.Message["en"] == "" {
		return nil, fmt.Errorf("message.en is required")
	}
	r := &Rule{ID: spec.ID, Target: spec.Target, Severity: spec.Severity, Messages: spec.Message, When: spec.When, Assertion: spec.Assert}
	switch r.Severity {
	case "":
		r.Severity = "error"
	case "error", "warning":
	default:
		return nil, fmt.Errorf("severity %q must be error or warning", spec.Severity)
	}
	env, params, err := parameterEnv(h.env, spec.Params)
	if err != nil {
		return nil, err
	}
	r.Params = params
	if strings.TrimSpace(spec.When) != "" {
		if r.when, err = compileBoolWithHelpers(env, spec.When, helpers); err != nil {
			return nil, fmt.Errorf("when: %w", err)
		}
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
	if r.assert, err = compileBoolWithHelpers(env, spec.Assert, helpers); err != nil {
		return nil, fmt.Errorf("assert: %w", err)
	}
	args, err := orderedPairs(spec.Args)
	if err != nil {
		return nil, fmt.Errorf("args: %w", err)
	}
	for _, p := range args {
		_, prg, err := compileWithHelpers(env, p.expr, helpers)
		if err != nil {
			return nil, fmt.Errorf("args %s: %w", p.name, err)
		}
		r.args = append(r.args, namedProgram{p.name, prg})
	}
	return r, nil
}

type pair struct{ name, expr string }

// orderedPairs reads a YAML mapping of name → expression in source order.
func orderedPairs(n yaml.Node) ([]pair, error) {
	if n.Kind == 0 || n.Tag == "!!null" {
		return nil, nil
	}
	if n.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("must be a mapping of name: expression")
	}
	out := make([]pair, 0, len(n.Content)/2)
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if v.Kind != yaml.ScalarNode {
			return nil, fmt.Errorf("%s: must be an expression string — quote a CEL list or map literal (e.g. \"['a', 'b']\")", k.Value)
		}
		out = append(out, pair{k.Value, v.Value})
	}
	return out, nil
}

// eval runs the rule against one activation. fired is true when the
// assertion failed; args are the evaluated message args.
func (r *Rule) eval(base map[string]any, budget *executionBudget) (fired bool, args map[string]any, err error) {
	act := maps.Clone(base)
	if r.when != nil {
		ok, err := budget.bool(r.when, act)
		if err != nil || !ok {
			return false, nil, err
		}
	}
	for _, l := range r.lets {
		v, err := budget.eval(l.prg, act)
		if err != nil {
			return false, nil, fmt.Errorf("let %s: %w", l.name, err)
		}
		act[l.name] = v
	}
	ok, err := budget.bool(r.assert, act)
	if err != nil || ok {
		return false, nil, err
	}
	args = make(map[string]any, len(r.args))
	for _, a := range r.args {
		v, err := budget.eval(a.prg, act)
		if err != nil {
			return false, nil, fmt.Errorf("args %s: %w", a.name, err)
		}
		args[a.name], err = limitedNative(v)
		if err != nil {
			if errors.Is(err, errExecutionLimit) {
				budget.fail("rule argument allocation")
			}
			return false, nil, err
		}
	}
	return true, args, nil
}

// run evaluates every rule of target t against act, attaching issues to
// file. Ordinary runtime errors warn and skip the affected rule. Resource
// exhaustion stops the session and is reported as a hard incomplete error.
func (o *Overlay) run(t Target, act map[string]any, file string, budget *executionBudget) []book.Issue {
	var out []book.Issue
	for _, f := range o.Fields {
		if budget.charge(1) != nil {
			return out
		}
		if f.Target == t {
			if issue := f.validateWithBudget(act, file, budget); issue != nil {
				budget.addIssue(&out, *issue)
			}
		}
	}
	for _, r := range o.Rules {
		if budget.charge(1) != nil {
			return out
		}
		if r.Target != t {
			continue
		}
		cfg := configFromActivation(act)
		params, err := configuredParams(cfg, r.Owner, "rules", r.ID, r.Params)
		if err != nil {
			issue := parameterIssue(file, r.ID, err)
			issue.Source = r.Owner
			budget.addIssue(&out, issue)
			continue
		}
		if budget.input(params) != nil {
			return out
		}
		activation := maps.Clone(act)
		activation["params"] = params
		fired, args, err := r.eval(activation, budget)
		if err != nil {
			ruleError := book.NewIssue("warning", file, bookmsg.OverlayRuleError,
				map[string]any{"rule": r.ID, "err": err.Error()})
			ruleError.Source = r.Owner
			budget.addIssue(&out, ruleError)
			continue
		}
		if fired {
			issue, err := o.issue(r, file, args)
			if err != nil {
				budget.fail("rendered rule output")
				return out
			}
			budget.addIssue(&out, issue)
		}
	}
	return out
}

func (o *Overlay) issue(r *Rule, file string, args map[string]any) (book.Issue, error) {
	texts := make(map[string]string, len(r.Messages))
	for lang, tpl := range r.Messages {
		var err error
		texts[lang], err = render(tpl, args)
		if err != nil {
			return book.Issue{}, err
		}
	}
	if args == nil {
		args = map[string]any{}
	}
	args["overlay"] = r.Owner
	return book.Issue{
		Severity: r.Severity,
		FilePath: file,
		MsgCode:  bookmsg.Code(r.ID),
		Args:     args,
		Message:  texts["en"],
		Texts:    texts,
		Source:   r.Owner,
	}, nil
}

// render substitutes `{{.key}}` placeholders — the same syntax as the
// engine's message catalog, so a template moves between the two unchanged.
func render(tpl string, args map[string]any) (string, error) {
	const limit = 16 << 10
	if len(tpl) > limit {
		return "", fmt.Errorf("%w: message template exceeds 16 KiB", errExecutionLimit)
	}
	var out strings.Builder
	for {
		prefix, rest, found := strings.Cut(tpl, "{{.")
		if !found {
			prefix, tpl = tpl, ""
		} else {
			key, suffix, closed := strings.Cut(rest, "}}")
			if !closed {
				prefix, tpl = tpl, ""
			} else {
				value := "{{." + key + "}}"
				if arg, ok := args[key]; ok {
					value = fmt.Sprint(arg)
				}
				if out.Len()+len(prefix)+len(value) > limit {
					return "", fmt.Errorf("%w: rendered message exceeds 16 KiB", errExecutionLimit)
				}
				out.WriteString(prefix)
				out.WriteString(value)
				tpl = suffix
				continue
			}
		}
		if out.Len()+len(prefix) > limit {
			return "", fmt.Errorf("%w: rendered message exceeds 16 KiB", errExecutionLimit)
		}
		out.WriteString(prefix)
		return out.String(), nil
	}
}

// ValidateAsset runs the per-asset rules, then replays the asset's
// recorded schedule when its schedule_source names one of this overlay's
// recipes. Issues carry the asset's FilePath as parsed.
func (o *Overlay) ValidateAsset(cfg book.Config, a book.Asset) []book.Issue {
	return NewValidation(o, cfg, nil).ValidateAsset(a)
}

// ValidateAssets runs the cross-asset rules: each rule once per asset with
// every asset in scope.
func (o *Overlay) ValidateAssets(cfg book.Config, assets []book.Asset) []book.Issue {
	return NewValidation(o, cfg, nil).ValidateAssets(assets)
}

// ValidateJournal runs the journal rules and then the line rules for each
// line. rel is the book-relative journal path issues attach to.
func (o *Overlay) ValidateJournal(cfg book.Config, j book.Journal, rel string) []book.Issue {
	return NewValidation(o, cfg, nil).ValidateJournal(j, rel)
}
