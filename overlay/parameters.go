package overlay

import (
	"fmt"
	"maps"
	"math"
	"reflect"
	"regexp"
	"strings"
	"time"

	"cel.dev/cel-go/cel"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/internal/bykey"
)

var paramNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func compileParams(specs []recipeParamSpec) ([]RecipeParam, error) {
	out := make([]RecipeParam, 0, len(specs))
	seen := map[string]bool{}
	for _, s := range specs {
		if !paramNameRe.MatchString(s.Name) || seen[s.Name] || s.Name == "book" || s.Name == "journals" || s.Name == "params" || s.Name == "write" {
			return nil, fmt.Errorf("param %q: missing, reserved or duplicate name", s.Name)
		}
		seen[s.Name] = true
		if _, err := paramCELType(s.Type); err != nil {
			return nil, fmt.Errorf("param %s: %w", s.Name, err)
		}
		p := RecipeParam{Name: s.Name, Type: s.Type, Doc: s.Doc, Required: true}
		for _, v := range s.Enum {
			value, err := coerceParam(p, v)
			if err != nil {
				return nil, fmt.Errorf("param %s enum: %w", s.Name, err)
			}
			for _, old := range p.Enum {
				if reflect.DeepEqual(old, value) {
					return nil, fmt.Errorf("param %s: duplicate enum value", s.Name)
				}
			}
			p.Enum = append(p.Enum, value)
		}
		if s.Default.Kind != 0 {
			var raw any
			if err := s.Default.Decode(&raw); err != nil {
				return nil, fmt.Errorf("param %s default: %w", s.Name, err)
			}
			v, err := checkedParam(p, raw)
			if err != nil {
				return nil, fmt.Errorf("param %s default: %w", s.Name, err)
			}
			p.Default, p.Required = v, false
		}
		out = append(out, p)
	}
	return out, nil
}

func checkedParam(p RecipeParam, raw any) (any, error) {
	v, err := coerceParam(p, raw)
	if err != nil {
		return nil, err
	}
	if len(p.Enum) > 0 {
		for _, choice := range p.Enum {
			if reflect.DeepEqual(choice, v) {
				return v, nil
			}
		}
		return nil, fmt.Errorf("must be one of %v, got %v", p.Enum, v)
	}
	return v, nil
}

func parameterEnv(env *cel.Env, specs []recipeParamSpec) (*cel.Env, []RecipeParam, error) {
	params, err := compileParams(specs)
	if err != nil {
		return nil, nil, err
	}
	env, err = env.Extend(cel.Variable("params", mapT))
	return env, params, err
}

// settingsParams reads persistent values. There is no per-call rule override.
func settingsParams(cfg book.Config, owner, kind, id string) (map[string]any, error) {
	out := map[string]any{}
	raw, ok := cfg.Extra["overlay_settings"]
	if !ok {
		return out, nil
	}
	root, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("overlay_settings must be a mapping")
	}
	raw, ok = root[owner]
	if !ok {
		return out, nil
	}
	group, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("overlay_settings.%s must be a mapping", owner)
	}
	raw, ok = group[kind]
	if !ok {
		return out, nil
	}
	items, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("overlay_settings.%s.%s must be a mapping", owner, kind)
	}
	shortID := id[strings.LastIndex(id, ".")+1:]
	if kind == "recipes" && shortID != id {
		_, full := items[id]
		_, short := items[shortID]
		if full && short {
			return nil, fmt.Errorf("duplicate recipe settings for %s", id)
		}
	}
	entry, ok := items[id]
	if !ok && kind == "recipes" {
		entry, ok = items[shortID]
	}
	if !ok {
		return out, nil
	}
	item, ok := entry.(map[string]any)
	if !ok || len(item) != 1 {
		return nil, fmt.Errorf("settings for %s must contain only params", id)
	}
	values, ok := item["params"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("settings for %s require a params mapping", id)
	}
	for k, v := range bykey.All(values) {
		if err := validatePersistentValue(v); err != nil {
			return nil, fmt.Errorf("param %s: %w", k, err)
		}
		out[k] = v
	}
	return out, nil
}

func configuredParams(cfg book.Config, owner, kind, id string, params []RecipeParam) (map[string]any, error) {
	values, err := settingsParams(cfg, owner, kind, id)
	if err != nil {
		return nil, err
	}
	if err := validateSettingTypes(params, values); err != nil {
		return nil, err
	}
	return coerceParams(params, values, false)
}

// ValidateSettings catches typos and absent required inputs before evaluation.
func (o *Overlay) ValidateSettings(cfg book.Config) error {
	budget := newExecutionBudget()
	if err := budget.config(cfg); err != nil {
		return err
	}
	known := map[string]map[string]map[string][]RecipeParam{}
	add := func(owner, kind, id string, params []RecipeParam) {
		if known[owner] == nil {
			known[owner] = map[string]map[string][]RecipeParam{}
		}
		if known[owner][kind] == nil {
			known[owner][kind] = map[string][]RecipeParam{}
		}
		known[owner][kind][id] = params
	}
	for _, r := range o.Rules {
		add(r.Owner, "rules", r.ID, r.Params)
		if _, err := configuredParams(cfg, r.Owner, "rules", r.ID, r.Params); err != nil {
			return fmt.Errorf("rule %s: %w", r.ID, err)
		}
	}
	for _, d := range o.Derivations {
		add(d.Owner, "derivations", d.ID, d.Params)
		if _, err := configuredParams(cfg, d.Owner, "derivations", d.ID, d.Params); err != nil {
			return fmt.Errorf("derivation %s: %w", d.ID, err)
		}
	}
	for _, r := range o.Recipes {
		add(r.Owner, "recipes", r.ID, r.Params)
		add(r.Owner, "recipes", r.Name, r.Params)
	}
	for _, c := range o.Completions {
		for ; c != nil; c = c.fallback {
			add(c.Owner, "completions", c.ID, c.Params)
			if _, err := configuredParams(cfg, c.Owner, "completions", c.ID, c.Params); err != nil {
				return fmt.Errorf("completion %s: %w", c.ID, err)
			}
		}
	}
	if raw, exists := cfg.Extra["overlay_settings"]; exists {
		root, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("overlay_settings must be a mapping")
		}
		for owner, raw := range bykey.All(root) {
			// Disabled packages retain their settings for an explicit re-enable.
			if known[owner] == nil {
				continue
			}
			groups, ok := raw.(map[string]any)
			if !ok {
				return fmt.Errorf("overlay_settings.%s must be a mapping", owner)
			}
			for kind, raw := range bykey.All(groups) {
				if kind != "rules" && kind != "recipes" && kind != "derivations" && kind != "completions" {
					return fmt.Errorf("unknown overlay settings kind %s", kind)
				}
				items, ok := raw.(map[string]any)
				if !ok {
					return fmt.Errorf("settings %s.%s must be a mapping", owner, kind)
				}
				for id := range bykey.All(items) {
					params, ok := known[owner][kind][id]
					if !ok {
						return fmt.Errorf("unknown overlay settings item %s.%s.%s", owner, kind, id)
					}
					values, err := settingsParams(cfg, owner, kind, id)
					if err != nil {
						return err
					}
					if err = validateSettingTypes(params, values); err != nil {
						return fmt.Errorf("settings %s: %w", id, err)
					}
					if _, err = coerceParams(params, values, kind == "recipes"); err != nil {
						return fmt.Errorf("settings %s: %w", id, err)
					}
				}
			}
			if known[owner] == nil {
				return fmt.Errorf("unknown overlay settings owner %s", owner)
			}
		}
	}
	boundBook := bindBook(cfg)
	for _, f := range o.Fields {
		if f.Target == "book" {
			if issue := f.validateWithBudget(map[string]any{"book": boundBook}, book.FileBook, budget); issue != nil {
				if budget.err != nil {
					return budget.err
				}
				return fmt.Errorf("%s", issue.Message)
			}
		}
	}
	return nil
}

// ParamSchema is the common discovery/MCP representation of a declared input.
func ParamSchema(p RecipeParam) map[string]any {
	typ := p.Type
	switch typ {
	case "int":
		typ = "integer"
	case "double":
		typ = "number"
	case "bool":
		typ = "boolean"
	case "map":
		typ = "object"
	case "list":
		typ = "array"
	case "month", "account_selector":
		typ = "string"
	}
	out := map[string]any{"type": typ}
	if p.Type == "account_selector" {
		out["type"] = "object"
		out["properties"] = map[string]any{"exact": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "subtree": map[string]any{"type": "string"}, "contains": map[string]any{"type": "string"}}
		out["additionalProperties"] = false
		out["minProperties"] = 1
		out["maxProperties"] = 1
	}
	if p.Doc != "" {
		out["description"] = p.Doc
	}
	if len(p.Enum) > 0 {
		out["enum"] = p.Enum
	}
	if !p.Required {
		out["default"] = p.Default
	}
	if p.Type == "month" {
		out["pattern"] = `^\d{4}-\d{2}$`
	}
	return out
}

func configFromActivation(act map[string]any) book.Config {
	b, _ := act["book"].(map[string]any)
	return book.Config{Extra: b}
}

func parameterIssue(file, id string, err error) book.Issue {
	return book.NewIssue("error", file, bookmsg.OverlayParamsInvalid, map[string]any{"item": id, "err": err.Error()})
}

func validateSettingTypes(params []RecipeParam, values map[string]any) error {
	for _, p := range params {
		v, exists := values[p.Name]
		if !exists {
			continue
		}
		if err := validatePersistentValue(v); err != nil {
			return fmt.Errorf("param %s: %w", p.Name, err)
		}
		if _, err := strictFieldValue(p.Type, v); err != nil {
			return fmt.Errorf("param %s: %w", p.Name, err)
		}
	}
	return nil
}

// RecipeDefaults exposes checked book defaults to discovery without requiring
// inputs that are supplied only when the recipe is invoked.
func RecipeDefaults(cfg book.Config, r *Recipe) (map[string]any, error) {
	values, err := settingsParams(cfg, r.Owner, "recipes", r.ID)
	if err != nil {
		return nil, err
	}
	if err = validateSettingTypes(r.Params, values); err != nil {
		return nil, err
	}
	return coerceParams(r.Params, values, true)
}

// ValidatePublishedSettings checks the active published contracts while a local
// layer is withheld for trust or awaiting repair after a pin change. Its book
// settings stay in the file and are checked once that layer can be loaded.
func (o *Overlay) ValidatePublishedSettings(cfg book.Config) error {
	if err := validatePersistentValue(cfg.Extra["overlay_settings"]); err != nil {
		return err
	}
	cfg.Extra = maps.Clone(cfg.Extra)
	if root, ok := cfg.Extra["overlay_settings"].(map[string]any); ok {
		root = maps.Clone(root)
		delete(root, "book")
		cfg.Extra["overlay_settings"] = root
	}
	return o.ValidateSettings(cfg)
}

func validatePersistentValue(v any) error {
	switch x := v.(type) {
	case time.Time:
		return fmt.Errorf("quote date/timestamp settings as strings (for example '2026-09-01')")
	case map[string]any:
		for _, value := range bykey.All(x) {
			if err := validatePersistentValue(value); err != nil {
				return err
			}
		}
	case []any:
		for _, value := range x {
			if err := validatePersistentValue(value); err != nil {
				return err
			}
		}
	}
	return nil
}

// Parameter containers use integer semantics for whole numbers in YAML and
// JSON alike. Non-integral numbers stay doubles; named double inputs retain
// their declared type through coerceParam.
func normalizeParamContainer(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for key, value := range x {
			out[key] = normalizeParamContainer(value)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, value := range x {
			out[i] = normalizeParamContainer(value)
		}
		return out
	case int:
		return int64(x)
	case float64:
		if x >= -9223372036854775808.0 && x < 9223372036854775808.0 && math.Trunc(x) == x {
			return int64(x)
		}
	}
	return v
}
