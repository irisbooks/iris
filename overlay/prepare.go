package overlay

import (
	"fmt"
	"reflect"
	"strings"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/autocomplete"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
	"github.com/irisbooks/iris/validate"
)

const PreparationLineLimit = 64

type PreparationTrace struct {
	Point    string         `json:"point"`
	Stage    string         `json:"stage"`
	Line     int            `json:"line"`
	Provider string         `json:"provider,omitempty"`
	Source   string         `json:"source,omitempty"`
	Inputs   map[string]any `json:"inputs,omitempty"`
	Params   map[string]any `json:"params,omitempty"`
	Field    string         `json:"field"`
	Value    any            `json:"value,omitempty"`
	Outcome  string         `json:"outcome"`
}

type JournalPreparation struct {
	Journal book.Journal
	Edits   []book.JournalFieldEdit
	Plan    []PreparationStep
	Trace   []PreparationTrace
}

func clonePreparationValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = clonePreparationValue(item)
		}
		return out
	case map[any]any:
		out := make(map[any]any, len(v))
		for key, item := range v {
			out[key] = clonePreparationValue(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = clonePreparationValue(item)
		}
		return out
	default:
		return value
	}
}

func clonePreparationJournal(j book.Journal) book.Journal {
	j.Lines = append([]book.JournalLine(nil), j.Lines...)
	for i := range j.Lines {
		if j.Lines[i].Extra != nil {
			j.Lines[i].Extra = clonePreparationValue(j.Lines[i].Extra).(map[string]any)
		}
	}
	return j
}

func preparationValue(root map[string]any, path string) (any, bool, error) {
	var value any = root
	for _, key := range strings.Split(path, ".") {
		m, ok := value.(map[string]any)
		if !ok {
			return nil, false, fmt.Errorf("parent of %s must be a mapping", path)
		}
		value, ok = m[key]
		if !ok {
			return nil, false, nil
		}
	}
	return value, true, nil
}

func preparationScalar(typ string, value any) (any, error) {
	if number, ok := value.(jsonx.Number); ok {
		var err error
		switch typ {
		case "int":
			value, err = number.Int64()
		case "double":
			value, err = number.Float64()
		}
		if err != nil {
			return nil, err
		}
	}
	v, err := strictFieldValue(typ, value)
	if err != nil {
		return nil, err
	}
	if s, ok := v.(string); ok && len(s) > 4096 {
		return nil, fmt.Errorf("preparation scalar exceeds 4096 bytes")
	}
	return v, nil
}

func preparationCELScalar(value ref.Val) (any, error) {
	switch value.(type) {
	case types.Bool, types.Int, types.Double, types.String:
		return limitedNative(value)
	default:
		return nil, fmt.Errorf("preparation result must be a scalar")
	}
}

func preparationFieldValue(f Field, value any) (any, error) {
	v, err := preparationScalar(f.Type, value)
	if err != nil {
		return nil, err
	}
	if len(f.Enum) > 0 {
		for _, choice := range f.Enum {
			if reflect.DeepEqual(choice.Value, v) {
				return v, nil
			}
		}
		return nil, fmt.Errorf("field %s: value is outside its declared enum", f.Path)
	}
	return v, nil
}

type preparationBudget struct {
	cost              uint64
	calls, traceBytes int
	parent            *executionBudget
}

func (b *preparationBudget) eval(prg cel.Program, act map[string]any) (ref.Val, error) {
	b.calls++
	if b.calls > 2048 || b.cost >= 1_000_000 {
		if b.parent != nil {
			return nil, b.parent.fail("preparation execution budget")
		}
		return nil, fmt.Errorf("preparation execution budget exceeded")
	}
	var value ref.Val
	var err error
	if b.parent != nil {
		before := b.parent.cost
		value, err = b.parent.eval(prg, act)
		b.cost += b.parent.cost - before
	} else {
		var details *cel.EvalDetails
		value, details, err = prg.Eval(act)
		if details != nil && details.ActualCost() != nil {
			b.cost += *details.ActualCost()
		}
	}
	if b.cost > 1_000_000 {
		if b.parent != nil {
			return nil, b.parent.fail("preparation execution budget")
		}
		return nil, fmt.Errorf("preparation execution budget exceeded")
	}
	return value, err
}

func (b *preparationBudget) addTrace(out *JournalPreparation, trace PreparationTrace) error {
	raw, err := jsonx.Marshal(trace)
	if err != nil {
		return err
	}
	b.traceBytes += len(raw)
	if len(out.Trace) >= 256 || b.traceBytes > 64<<10 {
		return fmt.Errorf("preparation trace exceeds 256 entries/64 KiB")
	}
	out.Trace = append(out.Trace, trace)
	return nil
}

// PrepareJournal runs fixed classify/calculate stages once. Each stage receives
// an immutable input; checked disjoint field proposals are applied at its end.
// Validation never calls this function. It returns guarded draft data only.
func (o *Overlay) PrepareJournal(in autocomplete.Input) (JournalPreparation, error) {
	checks := NewValidation(o, in.Config, nil)
	return o.prepareJournal(in, checks)
}

func (o *Overlay) prepareJournal(in autocomplete.Input, checks *Validation) (JournalPreparation, error) {
	out := JournalPreparation{Journal: in.Journal, Trace: []PreparationTrace{}}
	if !checks.journalInput(in.Journal) {
		return out, checks.Err()
	}
	plan, err := o.PreparationPlan()
	if err != nil {
		return out, err
	}
	out.Plan = plan
	if len(plan) == 0 {
		return out, nil
	}
	if len(in.Journal.Lines) > PreparationLineLimit {
		return out, fmt.Errorf("field preparation supports at most %d lines", PreparationLineLimit)
	}
	fields := map[string]Field{}
	for _, f := range o.Fields {
		fields[f.Path] = f
	}
	candidate := clonePreparationJournal(in.Journal)
	candidate.Status = book.StatusDraft
	budget := preparationBudget{parent: checks.budget}
	for _, stage := range []string{"classify", "calculate"} {
		snapshot := clonePreparationJournal(candidate)
		var pending []book.JournalFieldEdit
		for _, step := range plan {
			if step.Stage != stage {
				continue
			}
			for lineIndex, line := range snapshot.Lines {
				act := map[string]any{"book": bindBook(in.Config), "journal": bindJournal(snapshot), "line": bindLine(line), "line_index": lineIndex}
				inputs := map[string]any{}
				for _, input := range step.Inputs {
					value, present, err := preparationValue(act, input.Field)
					if err != nil {
						return out, fmt.Errorf("point %s input %s: %w", step.Point, input.Field, err)
					}
					if !present {
						continue
					}
					value, err = preparationScalar(input.Type, value)
					if err != nil {
						return out, fmt.Errorf("point %s input %s: %w", step.Point, input.Field, err)
					}
					if field, ok := fields[input.Field]; ok {
						value, err = preparationFieldValue(field, value)
						if err != nil {
							return out, err
						}
					}
					inputs[input.Field] = value
				}
				raw, err := book.EncodeExtraJSON(inputs)
				if err != nil || len(raw) > 64<<10 {
					return out, fmt.Errorf("point %s input exceeds scalar/64 KiB contract", step.Point)
				}
				trace := PreparationTrace{Point: step.Point, Stage: stage, Line: lineIndex, Provider: step.Provider, Source: step.ProviderSource, Field: step.Field, Inputs: inputs}
				value, err := budget.eval(step.point.when, map[string]any{"inputs": inputs})
				if err != nil {
					return out, fmt.Errorf("point %s when: %w", step.Point, err)
				}
				applicable, ok := value.(types.Bool)
				if !ok {
					return out, fmt.Errorf("point %s when must return bool", step.Point)
				}
				if !bool(applicable) {
					trace.Outcome = "condition did not match"
					if err := budget.addTrace(&out, trace); err != nil {
						return out, err
					}
					continue
				}
				for _, input := range step.Inputs {
					if field, ok := fields[input.Field]; ok && field.Required && input.Field != step.Field {
						if _, present := inputs[input.Field]; !present {
							return out, fmt.Errorf("point %s requires input %s when applicable", step.Point, input.Field)
						}
					}
				}
				if step.provider == nil {
					trace.Outcome = "preserve recorded field (explicit fallback)"
					if err := budget.addTrace(&out, trace); err != nil {
						return out, err
					}
					continue
				}
				d := step.provider
				params, err := configuredParams(in.Config, d.Owner, "derivations", d.ID, d.Params)
				if err != nil {
					return out, err
				}
				paramsRaw, err := book.EncodeExtraJSON(params)
				if err != nil || len(paramsRaw)+len(raw) > 64<<10 {
					return out, fmt.Errorf("provider %s parameters exceed 64 KiB contract", d.ID)
				}
				for _, param := range d.Params {
					if _, err := preparationScalar(param.Type, params[param.Name]); err != nil {
						return out, err
					}
				}
				providerAct := map[string]any{"inputs": inputs, "params": params}
				trace.Params = params
				value, err = budget.eval(d.when, providerAct)
				if err != nil {
					return out, fmt.Errorf("provider %s when: %w", d.ID, err)
				}
				matches, ok := value.(types.Bool)
				if !ok {
					return out, fmt.Errorf("provider %s when must return bool", d.ID)
				}
				if !bool(matches) {
					if step.point.Required {
						return out, fmt.Errorf("required point %s has no applicable provider", step.Point)
					}
					trace.Outcome = "preserve recorded field (provider did not match)"
					if err := budget.addTrace(&out, trace); err != nil {
						return out, err
					}
					continue
				}
				value, err = budget.eval(d.expr, providerAct)
				if err != nil {
					return out, fmt.Errorf("provider %s: %w", d.ID, err)
				}
				nativeValue, err := preparationCELScalar(value)
				if err != nil {
					return out, err
				}
				proposed, err := preparationFieldValue(step.field, nativeValue)
				if err != nil {
					return out, fmt.Errorf("provider %s result: %w", d.ID, err)
				}
				trace.Value = proposed
				recorded, present, err := preparationValue(act, step.Field)
				if err != nil {
					return out, err
				}
				if present {
					recorded, err = preparationFieldValue(step.field, recorded)
					if err != nil || !reflect.DeepEqual(recorded, proposed) {
						return out, fmt.Errorf("point %s refuses to replace recorded line %d field %s", step.Point, lineIndex, step.Field)
					}
					trace.Outcome = "already recorded"
				} else {
					trace.Outcome = "proposed"
					field := strings.TrimPrefix(step.Field, "line.")
					sourceField := book.PreparationSourceField + "." + field
					if _, present, err := preparationValue(act, "line."+sourceField); err != nil || present {
						return out, fmt.Errorf("point %s refuses to replace recorded provenance for line %d field %s", step.Point, lineIndex, step.Field)
					}
					source := map[string]any{"point": step.Point, "interface_version": step.Version, "provider": step.Provider, "overlay": step.ProviderSource, "owner_overlay": step.OwnerSource, "bindings": BindingsVersion, "inputs": clonePreparationValue(inputs), "params": clonePreparationValue(params)}
					pending = append(pending, book.JournalFieldEdit{Line: lineIndex, Field: field, Value: proposed}, book.JournalFieldEdit{Line: lineIndex, Field: sourceField, Value: source})
				}
				if err := budget.addTrace(&out, trace); err != nil {
					return out, err
				}
			}
		}
		for _, edit := range pending {
			extra, err := SetExtraField(candidate.Lines[edit.Line].Extra, edit.Field, edit.Value)
			if err != nil {
				return out, err
			}
			candidate.Lines[edit.Line].Extra = extra
		}
		out.Edits = append(out.Edits, pending...)
	}
	chart, err := accounting.NewChart(in.Chart)
	if err != nil {
		return out, err
	}
	if issues := validate.StructuralJournalIssues(candidate); len(issues) > 0 {
		return out, fmt.Errorf("prepared journal: %s", issues[0].Message)
	}
	if !in.Config.StrictAccountsEnabled() {
		chart = nil
	}
	if issues := accounting.ValidateJournal(candidate, chart); len(issues) > 0 {
		return out, fmt.Errorf("prepared journal: %s", issues[0].Error())
	}
	for _, issue := range checks.ValidateJournal(candidate, in.Journal.FilePath) {
		if issue.Severity == "error" {
			return out, fmt.Errorf("prepared journal: %s", issue.Message)
		}
	}
	out.Journal = candidate
	return out, nil
}
