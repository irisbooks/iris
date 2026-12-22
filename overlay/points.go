package overlay

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"

	"cel.dev/cel-go/cel"
	"github.com/irisbooks/iris/book/bookedit"
	"gopkg.in/yaml.v3"
)

const preparationBindings = 5
const preparationCostLimit = 100_000

// PreparationPoint is the initial, deliberately narrow exported contract:
// a single typed concern field on a journal line, in one of two fixed stages.
// Inputs/output reference existing field schemas. No lifecycle or side effects.
type PreparationPoint struct {
	ID          string   `json:"id" yaml:"id"`
	Version     int      `json:"version" yaml:"version"`
	Stage       string   `json:"stage" yaml:"stage"`
	Target      Target   `json:"target" yaml:"target"`
	Field       string   `json:"field" yaml:"field"`
	Inputs      []string `json:"inputs" yaml:"inputs"`
	After       []string `json:"after,omitempty" yaml:"after"`
	Cardinality string   `json:"cardinality" yaml:"cardinality"`
	Required    bool     `json:"required" yaml:"required"`
	Fallback    string   `json:"fallback,omitempty" yaml:"fallback"`
	When        string   `json:"when" yaml:"when"`
	Owner       string   `json:"owner" yaml:"-"`
	when        cel.Program
}

func qualifiedPointID(id string) bool {
	owner, local, ok := strings.Cut(id, ".")
	return ok && len(id) <= 128 && idRe.MatchString(owner) && local != "" && !strings.Contains(local, "..") && !strings.HasSuffix(local, ".") && versionRe.MatchString(local)
}

func loadPoints(fsys fs.FS, dir string, o *Overlay) error {
	raw, err := fs.ReadFile(fsys, path.Join(dir, "points.yaml"))
	if isNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(raw) > 64<<10 || o.RequiresBindings < preparationBindings {
		return fmt.Errorf("points.yaml requires bindings v%d and at most 64 KiB", preparationBindings)
	}
	var doc struct {
		Points []PreparationPoint `yaml:"points"`
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if err := decoder.Decode(&doc); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("points.yaml requires one document")
	}
	if len(doc.Points) > 16 {
		return fmt.Errorf("at most 16 preparation points per package")
	}
	env, err := o.env.Extend(cel.Variable("inputs", mapT))
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, p := range doc.Points {
		if !qualifiedPointID(p.ID) || !strings.HasPrefix(p.ID, o.ID+".") || seen[p.ID] {
			return fmt.Errorf("invalid or duplicate owned preparation point %q", p.ID)
		}
		seen[p.ID] = true
		if p.Version < 1 || p.Version > 255 || p.Target != TargetLine || p.Stage != "classify" && p.Stage != "calculate" || p.Cardinality != "single" {
			return fmt.Errorf("point %s requires a positive interface version, target line, stage classify/calculate and cardinality single", p.ID)
		}
		if !strings.HasPrefix(p.Field, "line.") || preparationSourceRef(p.Field) || checkWorkflowPath(p.Field) != nil || len(p.Field) > 256 || len(p.Inputs) == 0 || len(p.Inputs) > 32 || len(p.After) > 16 {
			return fmt.Errorf("point %s: invalid field or input/dependency limit", p.ID)
		}
		if p.Required && p.Fallback != "" || !p.Required && p.Fallback != "recorded" {
			return fmt.Errorf("point %s: an optional point requires explicit fallback: recorded; required points have no fallback", p.ID)
		}
		inputs := map[string]bool{}
		for _, ref := range p.Inputs {
			if len(ref) > 256 || inputs[ref] || preparationSourceRef(ref) || checkWorkflowPath(ref) != nil {
				return fmt.Errorf("point %s: invalid/duplicate workflow input %s", p.ID, ref)
			}
			inputs[ref] = true
		}
		if p.When == "" {
			p.When = "true"
		}
		p.when, err = compilePointBool(env, p.When, o.functionExprs)
		if err != nil {
			return fmt.Errorf("point %s when: %w", p.ID, err)
		}
		p.Owner = o.ID
		o.Points = append(o.Points, &p)
	}
	return nil
}

func preparationSourceRef(ref string) bool {
	return ref == "line."+bookedit.PreparationSourceField || strings.HasPrefix(ref, "line."+bookedit.PreparationSourceField+".")
}

// Scalar field hooks need no list traversal. Bound the reachable helper tree
// too, so a private helper cannot hide an unbounded nested comprehension from
// the preparation budget. Unrelated recipe helpers keep their existing API.
func compilePoint(env *cel.Env, expr string, helpers map[string][]functionSpec) (*cel.Ast, cel.Program, error) {
	ast, _, err := compile(env, expr)
	if err != nil {
		return nil, nil, err
	}
	env, err = env.Extend(eagerResultFunction())
	if err != nil {
		return nil, nil, err
	}
	ast, err = expandPointHelpers(env, ast, helpers)
	if err != nil {
		return nil, nil, err
	}
	prg, err := env.Program(ast, cel.CostTracking(expressionAllocationCost{}), cel.CostLimit(preparationCostLimit))
	return ast, prg, err
}

func compilePointBool(env *cel.Env, expr string, helpers map[string][]functionSpec) (cel.Program, error) {
	ast, prg, err := compilePoint(env, expr, helpers)
	if err != nil {
		return nil, err
	}
	if ast.OutputType() != cel.BoolType && ast.OutputType() != cel.DynType {
		return nil, fmt.Errorf("must be bool, got %s", ast.OutputType())
	}
	return prg, nil
}

type PreparationInput struct {
	Field string `json:"field"`
	Type  string `json:"type"`
}
type PreparationStep struct {
	Point          string             `json:"point"`
	Version        int                `json:"interfaceVersion"`
	Stage          string             `json:"stage"`
	Owner          string             `json:"owner"`
	OwnerSource    string             `json:"ownerSource"`
	Provider       string             `json:"provider,omitempty"`
	ProviderSource string             `json:"providerSource,omitempty"`
	Field          string             `json:"field"`
	Inputs         []PreparationInput `json:"inputs"`
	After          []string           `json:"after,omitempty"`
	Fallback       string             `json:"fallback,omitempty"`
	point          *PreparationPoint
	provider       *Derivation
	field          Field
}

var preparationCoreFields = map[string]string{
	"line.account": "string", "line.debit": "int", "line.credit": "int", "line.quantity": "int", "line.unit": "string", "line.memo": "string", "line.side": "string",
	"line.lot":      "string",
	"journal.payee": "string", "book.currency": "string", "book.scale": "int",
}

// PreparationPlan checks the complete selection without evaluating records.
// The only initial cardinality is single: competing providers are a conflict,
// rather than package ordering or an implicit priority deciding treatment.
func (o *Overlay) PreparationPlan() ([]PreparationStep, error) {
	steps := []PreparationStep{}
	if o == nil {
		return steps, nil
	}
	points := map[string]*PreparationPoint{}
	fields := map[string]Field{}
	providers := map[string]*Derivation{}
	sources := map[string]string{}
	members := map[string]*Overlay{}
	for _, member := range o.Members() {
		sources[member.ID] = member.ID + "@" + member.Version
		members[member.ID] = member
	}
	for _, f := range o.Fields {
		fields[f.Path] = f
	}
	for _, p := range o.Points {
		if points[p.ID] != nil {
			return nil, fmt.Errorf("duplicate preparation point %s", p.ID)
		}
		points[p.ID] = p
	}
	if len(points) > 16 {
		return nil, fmt.Errorf("at most 16 enabled preparation points")
	}
	for _, d := range o.Derivations {
		if d.Point == "" {
			continue
		}
		p := points[d.Point]
		if p == nil {
			return nil, fmt.Errorf("provider %s requires enabled point %s", d.ID, d.Point)
		}
		if d.PointVersion != p.Version || d.Target != p.Target || d.Field != "" && "line."+d.Field != p.Field {
			return nil, fmt.Errorf("provider %s is incompatible with %s interface v%d/%s", d.ID, p.ID, p.Version, p.Field)
		}
		if d.Layer != "book" && d.Owner != p.Owner {
			if member := members[d.Owner]; member == nil || len(member.RequiresOverlays[p.Owner]) == 0 {
				return nil, fmt.Errorf("provider %s must declare its compatible %s package dependency", d.ID, p.Owner)
			}
		}
		if providers[p.ID] != nil {
			return nil, fmt.Errorf("competing providers %s and %s for single point %s", providers[p.ID].ID, d.ID, p.ID)
		}
		providers[p.ID] = d
	}
	ids := make([]string, 0, len(points))
	for id := range points {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	writers := map[string]string{}
	for _, id := range ids {
		p := points[id]
		f, ok := fields[p.Field]
		root := strings.Join(strings.Split(p.Field, ".")[:2], ".")
		if !ok || f.Owner != p.Owner || preparationCoreFields[root] != "" || f.Type != "string" && f.Type != "int" && f.Type != "bool" {
			return nil, fmt.Errorf("point %s must export its own scalar concern-field schema: %s", id, p.Field)
		}
		for field, writer := range writers {
			if field == p.Field || strings.HasPrefix(field, p.Field+".") || strings.HasPrefix(p.Field, field+".") {
				return nil, fmt.Errorf("preparation output conflict: %s and %s", writer, id)
			}
		}
		writers[p.Field] = id
		if p.Required && providers[id] == nil {
			return nil, fmt.Errorf("required point %s has no provider", id)
		}
	}
	visiting, done := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(id string) error {
		if visiting[id] {
			return fmt.Errorf("preparation dependency cycle at %s", id)
		}
		if done[id] {
			return nil
		}
		p := points[id]
		if p == nil {
			return fmt.Errorf("missing preparation dependency %s", id)
		}
		visiting[id] = true
		for _, dep := range p.After {
			if err := visit(dep); err != nil {
				return err
			}
		}
		delete(visiting, id)
		done[id] = true
		return nil
	}
	for _, id := range ids {
		if err := visit(id); err != nil {
			return nil, err
		}
	}
	for _, id := range ids {
		p := points[id]
		after := map[string]bool{}
		for _, dep := range p.After {
			if points[dep].Stage != "classify" || p.Stage != "calculate" || after[dep] {
				return nil, fmt.Errorf("point %s: dependencies must advance from classify to calculate", id)
			}
			after[dep] = true
		}
		s := PreparationStep{Point: id, Version: p.Version, Stage: p.Stage, Owner: p.Owner, OwnerSource: sources[p.Owner], Field: p.Field, After: append([]string(nil), p.After...), Fallback: p.Fallback, point: p, provider: providers[id], field: fields[p.Field]}
		sort.Strings(s.After)
		for _, ref := range p.Inputs {
			typ := preparationCoreFields[ref]
			if f, ok := fields[ref]; ok {
				if f.Owner != p.Owner {
					return nil, fmt.Errorf("point %s: input %s must use its owner's schema", id, ref)
				}
				typ = f.Type
			}
			if typ != "string" && typ != "int" && typ != "bool" && typ != "double" {
				return nil, fmt.Errorf("point %s: input %s needs a declared scalar field schema", id, ref)
			}
			if writer := writers[ref]; writer != "" && writer != id && !after[writer] {
				return nil, fmt.Errorf("point %s must declare after: %s to consume %s", id, writer, ref)
			}
			s.Inputs = append(s.Inputs, PreparationInput{ref, typ})
		}
		if d := s.provider; d != nil {
			s.Provider = d.ID
			s.ProviderSource = sources[d.Owner]
			if d.Layer == "book" {
				s.ProviderSource = "book:" + o.BookSHA
			}
		}
		steps = append(steps, s)
	}
	sort.Slice(steps, func(i, j int) bool {
		if steps[i].Stage != steps[j].Stage {
			return steps[i].Stage == "classify"
		}
		return steps[i].Point < steps[j].Point
	})
	return steps, nil
}
