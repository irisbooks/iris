package overlay

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"reflect"
	"sort"
	"strings"

	"cel.dev/cel-go/cel"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
	"gopkg.in/yaml.v3"
)

// Field declares the supported shape of an optional concern field. Required and
// when are explicit so definitions do not silently make every record mandatory.
type Field struct {
	Path        string            `json:"path" yaml:"-"`
	Type        string            `json:"type" yaml:"type"`
	Description map[string]string `json:"description,omitempty" yaml:"description"`
	Enum        []FieldChoice     `json:"enum,omitempty" yaml:"enum"`
	Required    bool              `json:"required" yaml:"required"`
	When        string            `json:"when,omitempty" yaml:"when"`
	// AccountTypes narrows an account or accounts field to these chart types.
	AccountTypes []string `json:"accountTypes,omitempty" yaml:"account_types"`
	Owner        string   `json:"owner" yaml:"-"`
	Target       Target   `json:"target" yaml:"-"`
	field        string
	when         cel.Program
}

// Name is the field's path within its record, such as tax.amount.
func (f Field) Name() string { return f.field }

// BookSetting is a book-level field a package declares, as it stands in one
// config: whether its guard holds, its value, and what validation says.
type BookSetting struct {
	Field
	Applies bool
	// Set is false when the field is absent; Value is then nil.
	Set     bool
	Value   any
	Problem *book.Issue
}

// BookSettings lists the book-level fields o declares and, for cfg, whether
// each applies and whether its value is valid, so a settings form can be built
// from the declarations without region code. Unlike ValidateSettings it reports
// every field rather than the first failure. A guard that can't be evaluated
// leaves its field not applying, with the evaluation error as its problem.
// Reference fields are also checked against the book: units against cfg, and
// accounts against chart when it is given.
func (o *Overlay) BookSettings(cfg book.Config, chart *book.ChartOfAccounts) []BookSetting {
	out := []BookSetting{}
	if o == nil {
		return out
	}
	bound := bindBook(cfg)
	act := map[string]any{"book": bound}
	budget := newExecutionBudget()
	for _, f := range o.Fields {
		if f.Target != "book" {
			continue
		}
		s := BookSetting{Field: f, Applies: true}
		if f.when != nil {
			active, err := budget.bool(f.when, act)
			s.Applies = err == nil && active
		}
		var value any = bound
		s.Set = true
		for _, part := range strings.Split(f.field, ".") {
			m, ok := value.(map[string]any)
			if !ok {
				s.Set, value = false, nil
				break
			}
			if value, ok = m[part]; !ok {
				s.Set, value = false, nil
				break
			}
		}
		s.Value = value
		s.Problem = f.validateWithBudget(act, book.FileBook, budget)
		if s.Problem == nil && s.Set && s.Applies && ReferenceType(f.Type) {
			if texts := f.referenceProblem(value, cfg, chart); texts != nil {
				s.Problem = referenceIssue(f, texts)
			}
		}
		out = append(out, s)
	}
	return out
}

// LineFields lists the scalar fields the selected overlays declare for journal
// lines, and which apply to each line of j, so a form can offer them without
// region code of its own. Maps and lists are left to the source. A guard that
// can't be evaluated leaves its field out: validation reports the real problem.
func (o *Overlay) LineFields(cfg book.Config, j book.Journal) ([]Field, [][]string) {
	applies := make([][]string, len(j.Lines))
	declared := []Field{}
	if o == nil {
		return declared, applies
	}
	boundBook, boundJournal := bindBook(cfg), bindJournal(j)
	budget := newExecutionBudget()
	for _, f := range o.Fields {
		if f.Target != TargetLine || fieldCELType(f.Type) == "map" || fieldCELType(f.Type) == "list" || f.Type == "account_selector" {
			continue
		}
		used := false
		for i, line := range j.Lines {
			if f.when != nil {
				active, err := budget.bool(f.when, map[string]any{"book": boundBook, "journal": boundJournal, "line": bindLine(line), "line_index": int64(i)})
				if err != nil || !active {
					continue
				}
			}
			applies[i] = append(applies[i], f.field)
			used = true
		}
		if used {
			declared = append(declared, f)
		}
	}
	return declared, applies
}

type FieldChoice struct {
	Value any               `json:"value" yaml:"value"`
	Label map[string]string `json:"label,omitempty" yaml:"label"`
}

// Guide is versioned package data, never an elevated tool description.
type Guide struct {
	ID      string `json:"id"`
	Content string `json:"content"`
	Owner   string `json:"owner"`
}

func loadMetadata(fsys fs.FS, dir string, o *Overlay) error {
	raw, err := fs.ReadFile(fsys, path.Join(dir, "fields.yaml"))
	if err != nil && !isNotExist(err) {
		return err
	}
	if err == nil {
		var doc struct {
			Fields map[string]Field `yaml:"fields"`
		}
		if err = yaml.Unmarshal(raw, &doc); err != nil {
			return fmt.Errorf("overlay %s fields: %w", o.ID, err)
		}
		keys := make([]string, 0, len(doc.Fields))
		for key := range doc.Fields {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if err := checkWorkflowPath(key); err != nil {
				return err
			}
			f := doc.Fields[key]
			target, field, ok := strings.Cut(key, ".")
			if !ok || field == "" || strings.Contains(field, "..") {
				return fmt.Errorf("invalid field path %q", key)
			}
			f.Path, f.Target, f.field, f.Owner = key, Target(target), field, o.ID
			if dir == book.DirOverlays {
				f.Owner = "book"
			}
			if _, err := paramCELType(fieldCELType(f.Type)); err != nil && !ReferenceType(f.Type) {
				return fmt.Errorf("field %s: %w (or account | accounts | unit | units)", key, err)
			}
			if err := checkReferenceDeclaration(f, o, dir == book.DirOverlays); err != nil {
				return err
			}
			var env *cel.Env
			if target == "book" {
				env, err = o.env.Extend(cel.Variable("book", mapT))
			} else {
				if f.Target != TargetLine && f.Target != TargetAsset && f.Target != TargetJournal {
					return fmt.Errorf("field %s: target must be book, asset, journal or line", key)
				}
				var h envHandle
				h, err = targetEnv(o.env, f.Target)
				env = h.env
			}
			if err != nil {
				return err
			}
			if dir == book.DirOverlays {
				if err = checkBookExpr(f.When); err != nil {
					return fmt.Errorf("field %s: %w", key, err)
				}
			}
			if f.When != "" {
				if f.when, err = compileBoolWithHelpers(env, f.When, o.functionExprs); err != nil {
					return fmt.Errorf("field %s when: %w", key, err)
				}
			}
			for i, choice := range f.Enum {
				value, err := strictFieldValue(f.Type, choice.Value)
				if err != nil {
					return fmt.Errorf("field %s enum: %w", key, err)
				}
				for _, old := range f.Enum[:i] {
					if reflect.DeepEqual(old.Value, value) {
						return fmt.Errorf("field %s: duplicate enum value", key)
					}
				}
				f.Enum[i].Value = value
			}
			for _, old := range o.Fields {
				if old.Path == key {
					return fmt.Errorf("duplicate field definition %s", key)
				}
			}
			o.Fields = append(o.Fields, f)
		}
	}
	if dir == book.DirOverlays {
		return nil
	} // only published packages supply workflow guides
	files, err := fs.Glob(fsys, path.Join(dir, "guides", "*.md"))
	if err != nil {
		return err
	}
	sort.Strings(files)
	for _, file := range files {
		raw, err := fs.ReadFile(fsys, file)
		if err != nil {
			return err
		}
		if len(raw) > maxBundleFileSize {
			return fmt.Errorf("guide %s exceeds size limit", file)
		}
		id := o.ID + "." + strings.TrimSuffix(path.Base(file), ".md")
		o.Guides = append(o.Guides, Guide{ID: id, Content: string(raw), Owner: o.ID})
	}
	return nil
}

func isNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }

func strictFieldValue(typ string, v any) (any, error) {
	if ReferenceType(typ) {
		return referenceShape(typ, v)
	}
	ok := false
	switch typ {
	case "string", "month":
		_, ok = v.(string)
	case "int":
		switch v.(type) {
		case int, int32, int64, float64:
			ok = true
		}
	case "double":
		switch v.(type) {
		case float64, float32, int, int32, int64:
			ok = true
		}
	case "bool":
		_, ok = v.(bool)
	case "map", "account_selector":
		_, ok = v.(map[string]any)
	case "list":
		_, ok = v.([]any)
	}
	if !ok {
		return nil, fmt.Errorf("expected %s, got %T", typ, v)
	}
	return checkedParam(RecipeParam{Type: typ}, v)
}

func (f Field) validate(act map[string]any, file string) *book.Issue {
	return f.validateWithBudget(act, file, newExecutionBudget())
}

func (f Field) validateWithBudget(act map[string]any, file string, budget *executionBudget) *book.Issue {
	fail := func(err error) *book.Issue {
		issue := book.NewIssue("error", file, bookmsg.OverlayFieldInvalid, map[string]any{"field": f.Path, "err": err.Error(), "overlay": f.Owner})
		issue.Texts = map[string]string{"en": issue.Message, "ja": bookmsg.Format(issue.MsgCode, issue.Args, "ja")}
		return &issue
	}
	if err := budget.charge(uint64(len(f.Path)+len(f.Enum)) + 1); err != nil {
		return fail(err)
	}
	if f.when != nil {
		ok, err := budget.bool(f.when, act)
		if err != nil {
			return fail(err)
		}
		if !ok {
			return nil
		}
	}
	record, ok := act[string(f.Target)].(map[string]any)
	if !ok {
		return fail(fmt.Errorf("missing target"))
	}
	var value any = record
	for _, part := range strings.Split(f.field, ".") {
		m, ok := value.(map[string]any)
		if !ok {
			return fail(fmt.Errorf("parent of %s must be a mapping", part))
		}
		var exists bool
		value, exists = m[part]
		if !exists {
			if f.Required {
				return fail(fmt.Errorf("required"))
			}
			return nil
		}
	}
	v, err := strictFieldValue(f.Type, value)
	if err != nil {
		return fail(err)
	}
	if text, ok := v.(string); ok {
		if err := budget.charge(uint64(len(text)) * uint64(len(f.Enum)+1)); err != nil {
			return fail(err)
		}
	}
	if len(f.Enum) > 0 {
		for _, choice := range f.Enum {
			if reflect.DeepEqual(v, choice.Value) {
				return nil
			}
		}
		return fail(fmt.Errorf("unknown value %v; expected %v", v, f.enumValues()))
	}
	return nil
}

func (f Field) enumValues() []any {
	out := make([]any, 0, len(f.Enum))
	for _, c := range f.Enum {
		out = append(out, c.Value)
	}
	return out
}
