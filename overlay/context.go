package overlay

import (
	"fmt"
	"sort"
	"strings"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/jsonx"
	"github.com/irisbooks/iris/validate"
)

// ContextInput is already resolved for one consistent accounting view. Adapters
// own IO, revision capture and permissions; this builder only reads its inputs.
type ContextInput struct {
	Config    book.Config
	Overlay   *Overlay
	Available []Snapshot
	Issues    []book.Issue
	Task      string
	Views     []string
	Journal   *book.Journal
	Asset     *book.Asset
	Chart     *book.ChartOfAccounts
	Revisions map[string]string
}

type Context struct {
	Book              string               `json:"book"`
	FiscalYear        int                  `json:"fiscalYear"`
	Views             []string             `json:"views"`
	Bindings          int                  `json:"bindings"`
	Requested         []string             `json:"requested"`
	Available         []Snapshot           `json:"available"`
	Enabled           []PackageContext     `json:"enabled"`
	CommonCompletions []string             `json:"commonCompletions"`
	LocalLayer        string               `json:"localLayer,omitempty"`
	Capabilities      []string             `json:"capabilities"`
	Tasks             []TaskIndexEntry     `json:"tasks"`
	OmittedTasks      int                  `json:"omittedTasks,omitzero"`
	Task              *TaskContext         `json:"task,omitempty"`
	Diagnostics       []ContextDiagnostic  `json:"diagnostics"`
	Revisions         map[string]string    `json:"revisions"`
	ReferenceData     bool                 `json:"referenceData"`
	Preparation       []PreparationSummary `json:"preparation,omitempty"`
}

type PreparationSummary struct {
	Point    string `json:"point"`
	Stage    string `json:"stage"`
	Provider string `json:"provider,omitempty"`
	Source   string `json:"source,omitempty"`
	Field    string `json:"field"`
	Fallback string `json:"fallback,omitempty"`
}

type PackageContext struct {
	Pin       string `json:"pin"`
	SHA256    string `json:"sha256"`
	Discovery string `json:"discovery"`
}

type TaskIndexEntry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type ContextDiagnostic struct {
	Severity   string   `json:"severity"`
	Code       string   `json:"code"`
	Message    string   `json:"message"`
	Field      string   `json:"field,omitempty"`
	References []string `json:"references,omitempty"`
}

type TaskContext struct {
	ID            string             `json:"id"`
	Title         string             `json:"title"`
	Summary       string             `json:"summary"`
	Provider      string             `json:"provider"`
	Applicability string             `json:"applicability"`
	Fields        []ContextField     `json:"fields"`
	Operations    []ContextOperation `json:"operations"`
	Rules         []ContextRule      `json:"rules"`
	Coverage      []string           `json:"coverage"`
	Judgment      []string           `json:"judgment"`
	Guide         string             `json:"guide"`
	GuideWords    int                `json:"guideWords"`
	Examples      []string           `json:"examples"`
}

type ContextField struct {
	Path         string        `json:"path"`
	Type         string        `json:"type"`
	Description  string        `json:"description,omitempty"`
	Required     bool          `json:"required"`
	When         string        `json:"when,omitempty"`
	Choices      []FieldChoice `json:"choices,omitempty"`
	Value        any           `json:"value,omitempty"`
	ValueOmitted bool          `json:"valueOmitted,omitzero"`
	Present      *bool         `json:"present,omitempty"`
	Applicable   *bool         `json:"applicable,omitempty"`
	Account      string        `json:"resolvedAccount,omitempty"`
}

type ContextOperation struct {
	Kind     string             `json:"kind"`
	ID       string             `json:"id"`
	Package  string             `json:"package,omitempty"`
	Provider string             `json:"provider"`
	Inputs   []ContextParameter `json:"inputs,omitempty"`
}

type ContextParameter struct {
	Name   string         `json:"name"`
	Schema map[string]any `json:"schema"`
	Value  any            `json:"value,omitempty"`
	Source string         `json:"source"`
}

type ContextRule struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Layer    string `json:"layer"`
}

func BuildContext(in ContextInput) Context {
	pins := append([]string{}, in.Config.Overlays...)
	if in.Config.Overlays == nil && in.Config.Overlay != "" {
		pins = []string{in.Config.Overlay}
	}
	sort.Strings(pins)
	out := Context{Book: in.Config.BookID, FiscalYear: in.Config.FiscalYear, Views: in.Views, Bindings: BindingsVersion, Requested: pins,
		Available: in.Available, Enabled: []PackageContext{}, CommonCompletions: []string{}, Capabilities: []string{"read-reference", "core-validation"}, Tasks: []TaskIndexEntry{}, Diagnostics: []ContextDiagnostic{}, Revisions: in.Revisions, ReferenceData: true}
	for _, issue := range in.Issues {
		out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: issue.Severity, Code: string(issue.MsgCode), Message: issue.Message})
	}
	if in.Overlay == nil {
		if in.Task != "" {
			out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: "warning", Code: "task.unavailable", Message: "No enabled Book definition supplies task " + in.Task})
		}
		return out
	}
	o := in.Overlay
	checks := NewValidation(o, in.Config, nil)
	plan, err := o.PreparationPlan()
	if err != nil {
		out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: "error", Code: "preparation.incompatible", Message: err.Error()})
	}
	for _, step := range plan {
		out.Preparation = append(out.Preparation, PreparationSummary{Point: step.Point, Stage: step.Stage, Provider: step.Provider, Source: step.ProviderSource, Field: step.Field, Fallback: step.Fallback})
	}
	out.LocalLayer = o.BookSHA
	if !hasContextErrors(out.Diagnostics) {
		out.Capabilities = append(out.Capabilities, "local-overlay-validation", "local-recipe-preview", "local-completion-preview")
	}
	for _, part := range o.Members() {
		discovery := "tasks"
		if len(part.Tasks) == 0 {
			discovery = "limited; inspect exact package with iris status --packages"
		}
		out.Enabled = append(out.Enabled, PackageContext{Pin: part.Pin(), SHA256: part.SnapshotSHA, Discovery: discovery})
		if commonCompletionOwner(part.ID) {
			out.CommonCompletions = append(out.CommonCompletions, part.Pin())
		}
	}
	for _, task := range o.Tasks {
		if len(out.Tasks) < 16 {
			out.Tasks = append(out.Tasks, TaskIndexEntry{ID: task.ID, Title: task.Title})
		} else {
			out.OmittedTasks++
		}
		if task.ID != in.Task {
			continue
		}
		detail := TaskContext{ID: task.ID, Title: task.Title, Summary: task.Summary, Applicability: "record not supplied; eligibility undetermined", Fields: []ContextField{}, Operations: []ContextOperation{}, Rules: []ContextRule{}, Coverage: task.Coverage, Judgment: task.Judgment, Guide: task.Guide, Examples: task.Examples}
		for _, part := range o.Members() {
			if part.ID == task.Owner {
				detail.Provider = part.Pin()
			}
		}
		if guide, err := o.GuideText(task.Guide); err == nil {
			detail.GuideWords = len(strings.Fields(guide.Content))
		}
		act := map[string]any{"book": checks.book}
		file := book.FileBook
		if task.Target == Target("book") {
			detail.Applicability = "Book settings inspected; eligibility still requires judgment"
		}
		if task.Target == TargetAsset && in.Asset != nil && checks.assetInput(*in.Asset) {
			act["asset"] = bindAsset(*in.Asset)
			file = in.Asset.FilePath
			detail.Applicability = "asset inspected; eligibility still requires judgment"
		}
		if task.Target == TargetJournal && in.Journal != nil && checks.journalInput(*in.Journal) {
			act["journal"] = bindJournal(*in.Journal)
			file = in.Journal.FilePath
			detail.Applicability = "journal inspected; eligibility still requires judgment"
		}
		valueBytes := 0
		for _, ref := range task.Fields {
			f := ContextField{Path: ref, Type: coreTaskFields[ref]}
			for _, field := range o.Fields {
				if field.Path != ref {
					continue
				}
				f.Type, f.Description, f.Required, f.When, f.Choices = field.Type, field.Description["en"], field.Required, field.When, field.Enum
				if act[string(field.Target)] != nil {
					applies := true
					if field.when != nil {
						var err error
						applies, err = checks.budget.bool(field.when, act)
						if err != nil {
							out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: "error", Code: "field.applicability", Message: err.Error(), Field: ref})
						}
					}
					f.Applicable = &applies
					if issue := field.validateWithBudget(act, file, checks.budget); issue != nil && checks.Err() == nil {
						out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: issue.Severity, Code: string(issue.MsgCode), Message: issue.Message, Field: ref, References: taskReferences(task)})
					}
				}
			}
			if target, _, _ := strings.Cut(ref, "."); act[target] != nil {
				value, present := contextValue(act, ref)
				f.Present = &present
				if present {
					// Record context stays compact even for large journal collections.
					// Bound the tree before encoding, then bound individual/total values.
					if newExecutionBudget().input(map[string]any{"value": value}) != nil {
						f.ValueOmitted = true
					} else if raw, err := jsonx.Marshal(value); err != nil || len(raw) > 4096 || valueBytes+len(raw) > 16<<10 {
						f.ValueOmitted = true
					} else {
						f.Value = value
						valueBytes += len(raw)
					}
				}
				if in.Chart != nil && (strings.HasSuffix(ref, "_account")) {
					chart, err := accounting.NewChart(*in.Chart)
					if err != nil {
						out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: "error", Code: "chart.invalid", Message: err.Error()})
					} else if account, ok := value.(string); ok && account != "" {
						if chart.Lookup(account) != nil {
							f.Account = account
						} else {
							out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: "error", Code: "account.missing", Message: "Account reference does not exist in the selected chart", Field: ref, References: taskReferences(task)})
						}
					}
				}
			}
			detail.Fields = append(detail.Fields, f)
		}
		for _, ref := range task.Rules {
			for _, rule := range o.Rules {
				if rule.ID == ref {
					detail.Rules = append(detail.Rules, ContextRule{ID: ref, Provider: o.provider(rule.Owner, rule.Layer), Layer: rule.Layer})
				}
			}
		}
		for _, op := range task.Operations {
			item := ContextOperation{Kind: op.Kind, ID: op.ID, Package: op.Package, Provider: "core"}
			if op.Package != "" {
				if o.provider(op.Package, "") == "unavailable" {
					item.Provider = "unavailable"
					out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: "warning", Code: "task.operation-unselected", Message: fmt.Sprintf("Select package %s to use %s %s", op.Package, op.Kind, op.ID), References: taskReferences(task)})
					detail.Operations = append(detail.Operations, item)
					continue
				}
				if !o.provides(op) {
					item.Provider = "unavailable"
					out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: "error", Code: "task.operation-missing", Message: fmt.Sprintf("Selected package %s does not provide %s %s", op.Package, op.Kind, op.ID), References: taskReferences(task)})
					detail.Operations = append(detail.Operations, item)
					continue
				}
			}
			if op.Kind == "recipe" {
				r := o.Recipe(op.ID)
				item.Provider = o.SourceFor(r)
				values, err := RecipeDefaults(in.Config, r)
				if err != nil {
					out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: "error", Code: "recipe.settings", Message: err.Error()})
				}
				for _, param := range r.Params {
					source := "invocation required"
					value, present := values[param.Name]
					if present {
						source = "overlay_settings"
					} else if !param.Required {
						value = param.Default
						source = "package default"
					}
					item.Inputs = append(item.Inputs, ContextParameter{Name: param.Name, Schema: ParamSchema(param), Value: value, Source: source})
				}
			}
			if op.Package != "" && op.Kind != "recipe" {
				item.Provider = o.provider(op.Package, "")
			}
			if op.Kind == "completion" && op.Package == "" {
				for _, c := range o.Completions {
					if c.ID == op.ID {
						item.Provider = o.provider(c.Owner, c.Layer)
					}
				}
			}
			if op.Kind == "derivation" && op.Package == "" {
				for _, d := range o.Derivations {
					if d.ID == op.ID {
						item.Provider = o.provider(d.Owner, d.Layer)
					}
				}
			}
			detail.Operations = append(detail.Operations, item)
		}
		if task.Target == TargetAsset && in.Asset != nil {
			for _, issue := range validate.StructuralAssetIssues(*in.Asset, in.Config.Scale) {
				out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: "error", Code: string(issue.MsgCode), Message: issue.Message, Field: issue.Field, References: taskReferences(task)})
			}
			for _, issue := range checks.ValidateAsset(*in.Asset) {
				for _, rule := range task.Rules {
					if string(issue.MsgCode) == rule {
						out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: issue.Severity, Code: string(issue.MsgCode), Message: issue.Message, References: taskReferences(task)})
					}
				}
			}
		}
		if task.Target == TargetJournal && in.Journal != nil {
			for _, issue := range book.JournalIssues(*in.Journal) {
				out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: "error", Code: string(issue.MsgCode), Message: issue.Message, Field: issue.Field, References: taskReferences(task)})
			}
			for _, issue := range checks.ValidateJournal(*in.Journal, in.Journal.FilePath) {
				for _, rule := range task.Rules {
					if string(issue.MsgCode) == rule {
						out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: issue.Severity, Code: string(issue.MsgCode), Message: issue.Message, References: taskReferences(task)})
					}
				}
			}
		}
		out.Task = &detail
	}
	if in.Task != "" && out.Task == nil {
		out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: "warning", Code: "task.unavailable", Message: fmt.Sprintf("Task %s is not supplied by the enabled exact packages", in.Task)})
	}
	if checks.Err() != nil {
		out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: "error", Code: string(bookmsg.OverlayChecksIncomplete), Message: checks.Err().Error()})
		out.Capabilities = []string{"read-reference", "core-validation"}
	}
	return out
}

func contextValue(root map[string]any, key string) (any, bool) {
	var value any = root
	for _, p := range strings.Split(key, ".") {
		m, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		var found bool
		value, found = m[p]
		if !found {
			return nil, false
		}
	}
	return value, true
}

func hasContextErrors(issues []ContextDiagnostic) bool {
	for _, issue := range issues {
		if issue.Severity == "error" {
			return true
		}
	}
	return false
}
func taskReferences(task Task) []string {
	return append([]string{task.ID, task.Guide}, task.Examples...)
}

// provides reports whether the package op names supplies op in this
// composition. Recipe IDs are unique across a composition; completion and
// derivation IDs may repeat, so their owner must match.
func (o *Overlay) provides(op TaskOperation) bool {
	switch op.Kind {
	case "recipe":
		r := o.Recipe(op.ID)
		return r != nil && r.Owner == op.Package
	case "completion":
		for _, c := range o.Completions {
			if c.ID == op.ID && c.Owner == op.Package {
				return true
			}
		}
	case "derivation":
		for _, d := range o.Derivations {
			if d.ID == op.ID && d.Owner == op.Package {
				return true
			}
		}
	}
	return false
}

func (o *Overlay) provider(owner, layer string) string {
	if layer == "book" {
		return "book:" + o.BookSHA
	}
	for _, p := range o.Members() {
		if p.ID == owner {
			return p.Pin()
		}
	}
	return "unavailable"
}
