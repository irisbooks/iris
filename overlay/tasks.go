package overlay

import (
	"bytes"
	"fmt"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/bundleddocs"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Task contains references to existing definitions, never executable policy.
type Task struct {
	ID         string          `json:"id" yaml:"id"`
	Title      string          `json:"title" yaml:"title"`
	Summary    string          `json:"summary" yaml:"summary"`
	Target     Target          `json:"target" yaml:"target"`
	Fields     []string        `json:"fields" yaml:"fields"`
	Rules      []string        `json:"rules,omitempty" yaml:"rules"`
	Operations []TaskOperation `json:"operations,omitempty" yaml:"operations"`
	Guide      string          `json:"guide" yaml:"guide"`
	Examples   []string        `json:"examples" yaml:"examples"`
	Coverage   []string        `json:"coverage" yaml:"coverage"`
	Judgment   []string        `json:"judgment" yaml:"judgment"`
	Owner      string          `json:"owner" yaml:"-"`
}

type TaskOperation struct {
	Kind string `json:"kind" yaml:"kind"` // recipe | derivation | completion | core
	ID   string `json:"id" yaml:"id"`
	// Package names another package that provides the operation. It is
	// resolved against the Book's selection when context is built, never at
	// load: a task may point at a package the Book has not selected, and
	// pointing at it never selects it.
	Package string `json:"package,omitempty" yaml:"package"`
}

// Native fields referenced by catalog tasks; extension schemas come from packages.
var coreTaskFields = map[string]string{
	"book.currency": "string", "book.scale": "int", "book.region": "string",
	"journal.date": "date", "journal.payee": "string", "journal.lines": "list",
	"asset.schema_version": "int", "asset.name": "string", "asset.category": "string",
	"asset.acquisition_date": "date", "asset.acquisition_cost": "int", "asset.salvage_value": "int",
	"asset.useful_life_months": "int", "asset.method": "string", "asset.asset_account": "string",
	"asset.depreciation_expense_account": "string", "asset.accumulated_depreciation_account": "string",
	"asset.acquisition_journal": "string",
}

func loadTasks(fsys fs.FS, dir string, o *Overlay) error {
	raw, err := fs.ReadFile(fsys, path.Join(dir, "tasks.yaml"))
	if isNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(raw) > maxBookLayerFileBytes {
		return fmt.Errorf("overlay %s tasks exceed size limit", o.ID)
	}
	var doc struct {
		Tasks []Task `yaml:"tasks"`
	}
	d := yaml.NewDecoder(bytes.NewReader(raw))
	d.KnownFields(true)
	if err = d.Decode(&doc); err != nil {
		return fmt.Errorf("overlay %s tasks: %w", o.ID, err)
	}
	var trailing any
	if err = d.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("overlay %s tasks must be one YAML document", o.ID)
	}
	if len(doc.Tasks) > 32 {
		return fmt.Errorf("overlay %s has more than 32 tasks", o.ID)
	}
	seen := map[string]bool{}
	for _, task := range doc.Tasks {
		if len(task.Fields) > 24 || len(task.Rules) > 32 || len(task.Operations) > 8 || len(task.Examples) > 8 || len(task.Title) > 120 || len(task.Summary) > 320 {
			return fmt.Errorf("task %s exceeds context metadata limits", task.ID)
		}
		words := len(strings.Fields(strings.Join(append(append([]string{}, task.Coverage...), task.Judgment...), " ")))
		if words > 240 {
			return fmt.Errorf("task %s coverage/judgment exceeds 240 words", task.ID)
		}
		if !strings.HasPrefix(task.ID, o.ID+".") || !idRe.MatchString(strings.TrimPrefix(task.ID, o.ID+".")) || seen[task.ID] {
			return fmt.Errorf("duplicate or unqualified task %q", task.ID)
		}
		seen[task.ID] = true
		task.Owner = o.ID
		if task.Title == "" || task.Summary == "" || len(task.Coverage) == 0 || len(task.Judgment) == 0 {
			return fmt.Errorf("task %s requires title, summary, coverage and judgment", task.ID)
		}
		if task.Target != TargetAsset && task.Target != TargetJournal && task.Target != Target("book") {
			return fmt.Errorf("task %s: target must be book, asset or journal", task.ID)
		}
		for _, ref := range task.Fields {
			found := coreTaskFields[ref] != ""
			for _, field := range o.Fields {
				if field.Path == ref {
					found = true
				}
			}
			if !found {
				return fmt.Errorf("task %s: unknown field %s", task.ID, ref)
			}
		}
		for _, ref := range task.Rules {
			found := false
			for _, rule := range o.Rules {
				if rule.ID == ref {
					found = true
				}
			}
			if !found {
				return fmt.Errorf("task %s: unknown rule %s", task.ID, ref)
			}
		}
		for _, op := range task.Operations {
			if op.Package != "" {
				// Recipe IDs carry their package; completion and derivation IDs do not.
				if op.Package == o.ID || !idRe.MatchString(op.Package) || op.ID == "" ||
					(op.Kind != "recipe" && op.Kind != "completion" && op.Kind != "derivation") ||
					(op.Kind == "recipe" && !strings.HasPrefix(op.ID, op.Package+".")) {
					return fmt.Errorf("task %s: invalid operation %s:%s from package %q", task.ID, op.Kind, op.ID, op.Package)
				}
				continue
			}
			found := false
			switch op.Kind {
			case "recipe":
				found = o.Recipe(op.ID) != nil
			case "derivation":
				for _, d := range o.Derivations {
					if d.ID == op.ID {
						found = true
					}
				}
			case "completion":
				for _, c := range o.Completions {
					if c.ID == op.ID {
						found = true
					}
				}
			case "core":
				found = op.ID == "asset.schedule"
			}
			if !found {
				return fmt.Errorf("task %s: unknown operation %s:%s", task.ID, op.Kind, op.ID)
			}
		}
		found := false
		guideID, section, _ := strings.Cut(task.Guide, "#")
		for _, guide := range o.Guides {
			if guide.ID == guideID {
				if section != "" {
					if _, err := bundleddocs.SectionText(guide.Content, section); err != nil {
						return fmt.Errorf("task %s: %w", task.ID, err)
					}
				}
				found = true
			}
		}
		if !found {
			return fmt.Errorf("task %s: unknown guide %s", task.ID, task.Guide)
		}
		if len(task.Examples) == 0 {
			return fmt.Errorf("task %s requires executable examples", task.ID)
		}
		for _, ref := range task.Examples {
			file, name, ok := strings.Cut(ref, "#")
			if !ok || !fs.ValidPath(file) || !strings.HasPrefix(file, "tests/") || path.Ext(file) != ".yaml" || name == "" {
				return fmt.Errorf("task %s: invalid example %q", task.ID, ref)
			}
			raw, err := fs.ReadFile(fsys, path.Join(dir, file))
			if err != nil {
				return fmt.Errorf("task %s example: %w", task.ID, err)
			}
			var suite suite
			if err = yaml.Unmarshal(raw, &suite); err != nil {
				return err
			}
			count := 0
			for _, c := range suite.Cases {
				if c.Name == name {
					count++
				}
			}
			if count != 1 {
				return fmt.Errorf("task %s: example %q must name one fixture case", task.ID, ref)
			}
		}
		o.Tasks = append(o.Tasks, task)
	}
	sort.Slice(o.Tasks, func(i, j int) bool { return o.Tasks[i].ID < o.Tasks[j].ID })
	return nil
}

// ReferenceIssues derives navigation from checked task references. Native asset
// checks use the same task path without moving their conditions into metadata.
func (o *Overlay) ReferenceIssues(issues []book.Issue, target Target) []book.Issue {
	if o == nil {
		return issues
	}
	for i := range issues {
		if len(issues[i].References) > 0 {
			continue
		}
		for _, task := range o.Tasks {
			match := task.Target == target && target == TargetAsset && issues[i].Args["field"] != ""
			for _, ref := range task.Rules {
				if ref == string(issues[i].MsgCode) {
					match = true
				}
			}
			for _, ref := range task.Fields {
				if ref == issues[i].Args["field"] {
					match = true
				}
			}
			if match {
				issues[i].References = append(issues[i].References, taskReferences(task)...)
			}
		}
	}
	return issues
}
