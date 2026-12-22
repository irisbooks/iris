package overlay

import (
	"errors"
	"fmt"
	"strings"

	"cel.dev/cel-go/cel"
	"gopkg.in/yaml.v3"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

// Derivations are editing support: when this holds and this field is
// absent, propose it from this expression. They never reject and never
// write on their own — `iris validate` reports each proposal as a hint
// and `iris validate --fix` records it, riding the K-class convention
// channel (architecture/2026-05-06-conventions-over-validators.md).
// The first inhabitant is the JP 税抜経理 仮払消費税 amount, so the LLM
// never computes a per-line tax split by hand.
//
//	derivations:
//	  - id: tax.amount
//	    target: line                     # line | asset
//	    when: classified(book, line) && !has(line.tax.amount)
//	    field: tax.amount                # dotted path inside the record's concern fields
//	    expr: (line.debit + line.credit) * rate_pct(line) / (100 + rate_pct(line))
//	    message: {en: "…{{.value}}…", ja: "…"}
//
// Only concern fields (the record's opaque Extra) can be derived — the
// universal typed fields are the engine's, not the overlay's.

// Derivation is one compiled proposal rule.
type Derivation struct {
	ID           string
	Target       Target // TargetLine | TargetAsset
	Field        string
	Messages     map[string]string
	Layer        string
	Owner        string
	Params       []RecipeParam
	Point        string
	PointVersion int

	when cel.Program
	expr cel.Program
}

type derivationSpec struct {
	ID           string            `yaml:"id"`
	Target       Target            `yaml:"target"`
	When         string            `yaml:"when"`
	Params       []recipeParamSpec `yaml:"params"`
	Field        string            `yaml:"field"`
	Expr         string            `yaml:"expr"`
	Message      map[string]string `yaml:"message"`
	Point        string            `yaml:"point"`
	PointVersion int               `yaml:"point_version"`
}

// Proposal is one derived value for one record, with the hint that
// reports it.
type Proposal struct {
	Issue book.Issue
	File  string
	Line  int // line index for TargetLine; -1 for an asset
	Field string
	Value any
}

func compileDerivation(h envHandle, spec derivationSpec, helpers map[string][]functionSpec) (*Derivation, error) {
	if spec.ID == "" {
		return nil, fmt.Errorf("id is required")
	}
	if spec.Target != TargetLine && spec.Target != TargetAsset {
		return nil, fmt.Errorf("target must be line or asset, got %q", spec.Target)
	}
	if spec.Point == "" && strings.TrimSpace(spec.Field) == "" || strings.HasPrefix(spec.Field, ".") || strings.HasSuffix(spec.Field, ".") {
		return nil, fmt.Errorf("field must be a dotted path, got %q", spec.Field)
	}
	if spec.Point != "" && (!qualifiedPointID(spec.Point) || !qualifiedPointID(spec.ID) || spec.PointVersion < 1 || spec.Target != TargetLine) {
		return nil, fmt.Errorf("point providers require qualified IDs, point_version and target line")
	}
	if err := checkWorkflowPath(spec.Field); err != nil {
		return nil, err
	}
	if strings.TrimSpace(spec.When) == "" || strings.TrimSpace(spec.Expr) == "" {
		return nil, fmt.Errorf("when and expr are required")
	}
	if spec.Message["en"] == "" {
		return nil, fmt.Errorf("message.en is required")
	}
	d := &Derivation{ID: spec.ID, Target: spec.Target, Field: spec.Field, Messages: spec.Message, Point: spec.Point, PointVersion: spec.PointVersion}
	env, params, err := parameterEnv(h.env, spec.Params)
	if err != nil {
		return nil, err
	}
	d.Params = params
	if spec.Point != "" {
		d.when, err = compilePointBool(env, spec.When, helpers)
	} else {
		d.when, err = compileBoolWithHelpers(env, spec.When, helpers)
	}
	if err != nil {
		return nil, fmt.Errorf("when: %w", err)
	}
	if spec.Point != "" {
		_, d.expr, err = compilePoint(env, spec.Expr, helpers)
	} else {
		_, d.expr, err = compileWithHelpers(env, spec.Expr, helpers)
	}
	if err != nil {
		return nil, fmt.Errorf("expr: %w", err)
	}
	return d, nil
}

func loadDerivations(fsys interface {
	ReadFile(string) ([]byte, error)
}, files []string, envs map[Target]envHandle, o *Overlay, layer string) error {
	for _, file := range files {
		raw, err := fsys.ReadFile(file)
		if err != nil {
			return fmt.Errorf("overlay %s: %w", o.ID, err)
		}
		var f struct {
			Derivations []derivationSpec `yaml:"derivations"`
		}
		if err := yaml.Unmarshal(raw, &f); err != nil {
			return fmt.Errorf("overlay %s: %s: %w", o.ID, file, err)
		}
		for _, spec := range f.Derivations {
			h, ok := envs[spec.Target]
			if !ok || (spec.Target != TargetLine && spec.Target != TargetAsset) {
				return fmt.Errorf("overlay %s: %s: derivation %q: target must be line or asset", o.ID, file, spec.ID)
			}
			if spec.Point != "" {
				if layer != "book" && o.RequiresBindings < preparationBindings {
					return fmt.Errorf("point provider %s requires bindings v%d", spec.ID, preparationBindings)
				}
				pointEnv, err := o.env.Extend(cel.Variable("inputs", mapT))
				if err != nil {
					return err
				}
				h = envHandle{pointEnv}
			}
			d, err := compileDerivation(h, spec, o.functionExprs)
			if err != nil {
				return fmt.Errorf("overlay %s: %s: derivation %q: %w", o.ID, file, spec.ID, err)
			}
			if d.Point != "" {
				for _, param := range d.Params {
					if param.Type != "string" && param.Type != "int" && param.Type != "bool" && param.Type != "double" {
						return fmt.Errorf("point provider %s parameters must be scalar", d.ID)
					}
				}
			}
			for _, old := range o.Derivations {
				if old.ID == d.ID && old.Layer == layer {
					return fmt.Errorf("duplicate derivation id %s", d.ID)
				}
			}
			d.Layer, d.Owner = layer, o.ID
			if layer == "book" {
				d.Owner = "book"
			}
			for _, old := range o.Derivations {
				if old.ID == d.ID {
					d.Owner = old.Owner
				}
			}
			o.Derivations = o.replaceDerivation(d)
			if d.Point != "" && !strings.HasPrefix(d.ID, d.Owner+".") {
				return fmt.Errorf("point provider %s must be owned by %s", d.ID, d.Owner)
			}
		}
	}
	return nil
}

func (o *Overlay) replaceDerivation(d *Derivation) []*Derivation {
	for i, x := range o.Derivations {
		if x.ID == d.ID {
			out := append([]*Derivation(nil), o.Derivations...)
			out[i] = d
			return out
		}
	}
	return append(o.Derivations, d)
}

// derive evaluates one derivation against an activation; nil when it
// does not apply. An evaluation error is reported as a warning issue
// and skipped, like a rule.
func (o *Overlay) derive(d *Derivation, act map[string]any, file string, line int, budget *executionBudget) (*Proposal, *book.Issue) {
	params, err := configuredParams(configFromActivation(act), d.Owner, "derivations", d.ID, d.Params)
	if err != nil {
		issue := parameterIssue(file, d.ID, err)
		issue.Source = d.Owner
		return nil, &issue
	}
	if budget.input(params) != nil {
		return nil, nil
	}
	activation := make(map[string]any, len(act)+1)
	for k, v := range act {
		activation[k] = v
	}
	activation["params"] = params
	ok, err := budget.bool(d.when, activation)
	if err != nil {
		iss := book.NewIssue("warning", file, bookmsg.OverlayRuleError, map[string]any{"rule": d.ID, "err": err.Error()})
		iss.Source = d.Owner
		return nil, &iss
	}
	if !ok {
		return nil, nil
	}
	v, err := budget.eval(d.expr, activation)
	if err != nil {
		iss := book.NewIssue("warning", file, bookmsg.OverlayRuleError, map[string]any{"rule": d.ID, "err": err.Error()})
		iss.Source = d.Owner
		return nil, &iss
	}
	value, err := limitedNative(v)
	if err != nil {
		if errors.Is(err, errExecutionLimit) {
			budget.fail("derivation result allocation")
		}
		issue := book.NewIssue("warning", file, bookmsg.OverlayRuleError, map[string]any{"rule": d.ID, "err": err.Error()})
		issue.Source = d.Owner
		return nil, &issue
	}
	parts := strings.Split(d.Field, ".")
	if err := checkWorkflowValue(value, parts[len(parts)-1]); err != nil {
		iss := book.NewIssue("warning", file, bookmsg.OverlayRuleError, map[string]any{"rule": d.ID, "err": err.Error()})
		iss.Source = d.Owner
		return nil, &iss
	}
	args := map[string]any{"field": d.Field, "value": value, "line": line}
	texts := make(map[string]string, len(d.Messages))
	for lang, tpl := range d.Messages {
		texts[lang], err = render(tpl, args)
		if err != nil {
			budget.fail("rendered derivation output")
			return nil, nil
		}
	}
	return &Proposal{
		Issue: book.Issue{Severity: "hint", FilePath: file, MsgCode: bookmsg.Code(d.ID), Args: args, Message: texts["en"], Texts: texts, Source: d.Owner},
		File:  file, Line: line, Field: d.Field, Value: value,
	}, nil
}

// DeriveJournal proposes concern-field values for a journal's lines.
// Issues are the warnings for derivations that failed to evaluate.
func (o *Overlay) DeriveJournal(cfg book.Config, j book.Journal, rel string) ([]Proposal, []book.Issue) {
	return NewValidation(o, cfg, nil).DeriveJournal(j, rel)
}

// DeriveAsset proposes concern-field values for an asset.
func (o *Overlay) DeriveAsset(cfg book.Config, a book.Asset) ([]Proposal, []book.Issue) {
	return NewValidation(o, cfg, nil).DeriveAsset(a)
}

// SetExtraField writes value at a dotted path inside a concern map,
// creating intermediate maps. It refuses to descend into a non-map.
func SetExtraField(extra map[string]any, field string, value any) (map[string]any, error) {
	if err := checkWorkflowPath(field); err != nil {
		return nil, err
	}
	parts := strings.Split(field, ".")
	if err := checkWorkflowValue(value, parts[len(parts)-1]); err != nil {
		return nil, err
	}
	if extra == nil {
		extra = map[string]any{}
	}
	m := extra
	for i, p := range parts[:len(parts)-1] {
		next, ok := m[p]
		if !ok || next == nil {
			nm := map[string]any{}
			m[p] = nm
			m = nm
			continue
		}
		nm, ok := next.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s is not a map", strings.Join(parts[:i+1], "."))
		}
		m = nm
	}
	m[parts[len(parts)-1]] = value
	return extra, nil
}

func rejectConflictingProposals(props []Proposal, issues []book.Issue) ([]Proposal, []book.Issue) {
	seen := map[string]bool{}
	for _, p := range props {
		key := fmt.Sprintf("%s:%d:%s", p.File, p.Line, p.Field)
		if seen[key] {
			return nil, append(issues, parameterIssue(p.File, p.Field, fmt.Errorf("conflicting derivations for line %d field %s", p.Line, p.Field)))
		}
		seen[key] = true
	}
	return props, issues
}
