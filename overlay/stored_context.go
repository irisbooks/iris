package overlay

import (
	"sort"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
)

type StoredContextOptions struct {
	Package string
	Task    string
	Field   string
	Guide   string
	Example string
}

type StoredContextInput struct {
	Config      book.Config
	ConfigKnown bool
	Available   []PackageContext
	References  []StoredReference
	Options     StoredContextOptions
}

type StoredPackageSummary struct {
	Source           string              `json:"source"`
	SHA256           string              `json:"sha256,omitempty"`
	Description      string              `json:"description,omitempty"`
	RequiresBindings int                 `json:"requiresBindings,omitzero"`
	RequiresOverlays map[string][]string `json:"requiresOverlays,omitempty"`
	Extends          []string            `json:"extends,omitempty"`
	Fields           int                 `json:"fields"`
	FieldIndex       []string            `json:"fieldIndex,omitempty"`
	Tasks            []TaskIndexEntry    `json:"tasks"`
	Guides           []StoredGuide       `json:"guides,omitempty"`
}

type StoredTaskContext struct {
	Source string        `json:"source"`
	Task   Task          `json:"task"`
	Fields []StoredField `json:"fields"`
}

type StoredFieldContext struct {
	Source string      `json:"source"`
	Field  StoredField `json:"field"`
}

// StoredContext is the cloud-safe subset of Book context. Requiredness and
// operations are declarations; no compatibility/applicability/provider verdict
// or local validation evidence is manufactured by this builder.
type StoredContext struct {
	Book           string                 `json:"book"`
	FiscalYear     int                    `json:"fiscalYear"`
	Requested      []string               `json:"requested"`
	Available      []PackageContext       `json:"available"`
	Packages       []StoredPackageSummary `json:"packages"`
	Tasks          []StoredTaskContext    `json:"tasks,omitempty"`
	Fields         []StoredFieldContext   `json:"fields,omitempty"`
	Reading        *StoredReading         `json:"reading,omitempty"`
	Capabilities   []string               `json:"capabilities"`
	Unevaluated    []string               `json:"unevaluated"`
	Diagnostics    []ContextDiagnostic    `json:"diagnostics"`
	ReferenceData  bool                   `json:"referenceData"`
	OmittedTasks   int                    `json:"omittedTasks,omitzero"`
	StoredSettings map[string]string      `json:"storedSettings,omitempty"`
	OmittedValues  int                    `json:"omittedValues,omitzero"`
}

// BuildStoredContext is pure. Adapters capture/check source identities, perform
// bounded reference reads and enforce freshness/permissions around this call.
func BuildStoredContext(in StoredContextInput) StoredContext {
	cfg, available, references, options := in.Config, in.Available, in.References, in.Options
	requested := append([]string{}, cfg.Overlays...)
	if cfg.Overlays == nil && cfg.Overlay != "" {
		requested = []string{cfg.Overlay}
	}
	sort.Strings(requested)
	out := StoredContext{Book: cfg.BookID, FiscalYear: cfg.FiscalYear, Requested: requested, Available: available,
		Packages: []StoredPackageSummary{}, Capabilities: []string{"read-stored-reference"},
		Unevaluated: []string{"compatibility", "local-layer-trust", "view-resolution", "record-inputs", "applicability", "guarded-requiredness", "provider-selection", "execution-plan", "overlay-validation", "recipe-replay"},
		Diagnostics: []ContextDiagnostic{}, ReferenceData: true}
	references = append([]StoredReference(nil), references...)
	sort.Slice(references, func(i, j int) bool { return references[i].Source < references[j].Source })
	listed := 0
	valueBytes := 0
	withValue := func(field StoredField) StoredField {
		if !in.ConfigKnown || !strings.HasPrefix(field.Path, "book.") {
			return field
		}
		key := strings.TrimPrefix(field.Path, "book.")
		var value any
		present := true
		switch key {
		case "currency":
			value = cfg.Currency
		case "scale":
			value = cfg.Scale
		case "region":
			value = cfg.Region
		case "language":
			value = cfg.Language
		case "fiscal_year":
			value = cfg.FiscalYear
		case "fiscal_start_month":
			value = cfg.FiscalStartMonth
		default:
			value = any(cfg.Extra)
			for _, part := range strings.Split(key, ".") {
				mapping, ok := value.(map[string]any)
				if !ok {
					present = false
					break
				}
				value, present = mapping[part]
				if !present {
					break
				}
			}
		}
		field.Present = &present
		if present {
			raw, err := jsonx.Marshal(value)
			if err != nil || len(raw) > 4096 || valueBytes+len(raw) > 16<<10 {
				field.ValueOmitted = true
				out.OmittedValues++
			} else {
				text := string(raw)
				field.ValueJSON = &text
				valueBytes += len(raw)
			}
		}
		return field
	}
	for _, reference := range references {
		if options.Package != "" && options.Package != reference.Source {
			continue
		}
		summary := StoredPackageSummary{Source: reference.Source, SHA256: reference.SHA256, Description: reference.Description, RequiresBindings: reference.RequiresBindings, Fields: len(reference.Fields), Tasks: []TaskIndexEntry{}}
		if options.Package != "" {
			summary.Guides = reference.Guides
			summary.RequiresOverlays, summary.Extends = reference.RequiresOverlays, reference.Extends
			for _, field := range reference.Fields {
				summary.FieldIndex = append(summary.FieldIndex, field.Path)
			}
			if in.ConfigKnown {
				owner := reference.ID
				if strings.HasPrefix(reference.Source, "book:") {
					owner = "book"
				}
				if settings, ok := cfg.Extra["overlay_settings"].(map[string]any); ok {
					if value, present := settings[owner]; present {
						raw, err := jsonx.Marshal(value)
						if err != nil || len(raw) > 4096 || valueBytes+len(raw) > 16<<10 {
							out.OmittedValues++
						} else {
							if out.StoredSettings == nil {
								out.StoredSettings = map[string]string{}
							}
							out.StoredSettings[owner] = string(raw)
							valueBytes += len(raw)
						}
					}
				}
			}
		}
		out.Diagnostics = append(out.Diagnostics, reference.Diagnostics...)
		for _, task := range reference.Tasks {
			if listed < 16 {
				summary.Tasks = append(summary.Tasks, TaskIndexEntry{task.ID, task.Title})
				listed++
			} else {
				out.OmittedTasks++
			}
			if options.Task != task.ID {
				continue
			}
			detail := StoredTaskContext{Source: reference.Source, Task: task, Fields: []StoredField{}}
			for _, name := range task.Fields {
				found := false
				for _, field := range reference.Fields {
					if field.Path == name {
						found = true
						detail.Fields = append(detail.Fields, withValue(field))
					}
				}
				if !found && coreTaskFields[name] != "" {
					detail.Fields = append(detail.Fields, withValue(StoredField{Path: name, Type: coreTaskFields[name], Declaration: "host-schema"}))
				}
			}
			out.Tasks = append(out.Tasks, detail)
		}
		for _, field := range reference.Fields {
			if options.Field == field.Path {
				out.Fields = append(out.Fields, StoredFieldContext{reference.Source, withValue(field)})
			}
		}
		out.Packages = append(out.Packages, summary)
	}
	if options.Task != "" && len(out.Tasks) == 0 {
		out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: "warning", Code: "reference.task-unavailable", Message: "The stored sources do not declare the requested task"})
	}
	if options.Field != "" && len(out.Fields) == 0 {
		if typ := coreTaskFields[options.Field]; typ != "" {
			out.Fields = append(out.Fields, StoredFieldContext{Source: "core", Field: withValue(StoredField{Path: options.Field, Type: typ, Declaration: "host-schema"})})
		} else {
			out.Diagnostics = append(out.Diagnostics, ContextDiagnostic{Severity: "warning", Code: "reference.field-unavailable", Message: "The stored sources do not declare the requested field; observed data does not establish a field contract"})
		}
	}
	return out
}
