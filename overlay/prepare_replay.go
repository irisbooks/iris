package overlay

import (
	jsonv2 "encoding/json/v2"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookedit"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/jsonx"
)

type preparationSource struct {
	Point        string         `json:"point"`
	Version      int            `json:"interface_version"`
	Provider     string         `json:"provider"`
	Overlay      string         `json:"overlay"`
	OwnerOverlay string         `json:"owner_overlay"`
	Bindings     int            `json:"bindings"`
	Inputs       map[string]any `json:"inputs"`
	Params       map[string]any `json:"params"`
}

// ReplayPreparedFieldsFrom checks saved outputs without enabling any package,
// dispatching preparation, or reading current book settings. Only the exact
// retained owner/provider programs run against their recorded scalar inputs.
func ReplayPreparedFieldsFrom(src Source, j book.Journal, rel string) []book.Issue {
	return NewValidation(nil, book.Config{}, src).ReplayPreparedFields(j, rel)
}

func replayPreparedFields(src Source, j book.Journal, rel string, parent *executionBudget) []book.Issue {
	var issues []book.Issue
	budget := preparationBudget{parent: parent}
	entries, sourceBytes := 0, 0
	loaded := map[string]*Overlay{}
	issue := func(code bookmsg.Code, severity, field string, err error) {
		issues = append(issues, book.NewIssue(severity, rel, code, map[string]any{"field": field, "err": err.Error()}))
	}
	for index, line := range j.Lines {
		raw, present := line.Extra[bookedit.PreparationSourceField]
		if !present {
			continue
		}
		label := fmt.Sprintf("line %d", index)
		root, ok := raw.(map[string]any)
		if !ok || len(root) == 0 {
			issue(bookmsg.PreparationReplayInvalid, "error", label, fmt.Errorf("preparation_source must be a nonempty mapping"))
			continue
		}
		encoded, err := book.EncodeExtraJSON(root)
		sourceBytes += len(encoded)
		if err != nil || sourceBytes > 64<<10 {
			issue(bookmsg.PreparationReplayInvalid, "error", label, fmt.Errorf("recorded preparation sources exceed bounded JSON/64 KiB contract"))
			return issues
		}
		var visit func(map[string]any, string) error
		visit = func(node map[string]any, field string) error {
			if len(node) == 0 {
				return fmt.Errorf("empty preparation source for %s", field)
			}
			if _, leaf := node["point"].(string); leaf {
				entries++
				if entries > 256 || index >= PreparationLineLimit {
					return fmt.Errorf("recorded preparation exceeds 256 sources/%d lines", PreparationLineLimit)
				}
				label := fmt.Sprintf("line %d field %s", index, field)
				data, err := jsonx.Marshal(node)
				if err != nil {
					return err
				}
				var saved preparationSource
				if err := jsonv2.Unmarshal(data, &saved, jsonv2.RejectUnknownMembers(true), jsonx.ExactNumbers); err != nil {
					issue(bookmsg.PreparationReplayInvalid, "error", label, err)
					return nil
				}
				if err := saved.replay(src, loaded, j, index, field, &budget); err != nil {
					code, severity := bookmsg.PreparationReplayInvalid, "error"
					if _, unavailable := err.(preparationUnavailable); unavailable {
						code, severity = bookmsg.PreparationReplayUnavailable, "warning"
					}
					issue(code, severity, label, err)
				}
				return nil
			}
			keys := make([]string, 0, len(node))
			for key := range node {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				child, ok := node[key].(map[string]any)
				if !ok || key == "" || strings.Contains(key, ".") {
					return fmt.Errorf("invalid preparation source path %s", key)
				}
				name := key
				if field != "" {
					name = field + "." + key
				}
				if err := visit(child, name); err != nil {
					return err
				}
			}
			return nil
		}
		if err := visit(root, ""); err != nil {
			issue(bookmsg.PreparationReplayInvalid, "error", label, err)
			return issues
		}
	}
	return issues
}

type preparationUnavailable struct{ error }

func (s preparationSource) replay(src Source, loaded map[string]*Overlay, j book.Journal, index int, field string, budget *preparationBudget) error {
	if s.Bindings < preparationBindings || !qualifiedPointID(s.Point) || !qualifiedPointID(s.Provider) || s.Version < 1 || s.Inputs == nil || s.Params == nil {
		return fmt.Errorf("incomplete preparation provenance")
	}
	if s.Bindings > BindingsVersion {
		return preparationUnavailable{fmt.Errorf("recorded bindings v%d require a newer engine", s.Bindings)}
	}
	lookup := func(identity string) (*Overlay, error) {
		if o := loaded[identity]; o != nil {
			return o, nil
		}
		if len(loaded) >= 32 {
			return nil, fmt.Errorf("recorded preparation exceeds 32 source identities")
		}
		if src == nil {
			return nil, preparationUnavailable{fmt.Errorf("Book source %s unavailable", identity)}
		}
		o, err := src.Lookup(identity)
		if err != nil || o == nil {
			return nil, preparationUnavailable{fmt.Errorf("Book source %s unavailable: %v", identity, err)}
		}
		if identity != o.Pin() && (o.BookSHA == "" || identity != "book:"+o.BookSHA) {
			return nil, fmt.Errorf("source identity does not match %s", identity)
		}
		loaded[identity] = o
		return o, nil
	}
	owner, err := lookup(s.OwnerOverlay)
	if err != nil {
		return err
	}
	var point *PreparationPoint
	fields := map[string]Field{}
	for _, f := range owner.Fields {
		fields[f.Path] = f
	}
	for _, p := range owner.Points {
		if p.ID == s.Point {
			point = p
		}
	}
	if point == nil || point.Version != s.Version || point.Field != "line."+field || point.Owner != owner.ID {
		return fmt.Errorf("recorded point/interface/output does not match %s", s.OwnerOverlay)
	}
	provider, err := lookup(s.Overlay)
	if err != nil {
		return err
	}
	var derivation *Derivation
	for _, d := range provider.Derivations {
		if d.ID == s.Provider {
			derivation = d
		}
	}
	if derivation == nil || derivation.Point != s.Point || derivation.PointVersion != s.Version || derivation.Target != TargetLine || derivation.Field != "" && derivation.Field != field || derivation.Layer == "book" && s.Overlay != "book:"+provider.BookSHA {
		return fmt.Errorf("recorded provider does not match the point/interface/output")
	}
	inputs := map[string]any{}
	current := map[string]any{"line": bindLine(j.Lines[index]), "journal": bindJournal(j)}
	for _, ref := range point.Inputs {
		value, present := s.Inputs[ref]
		if !present {
			if fields[ref].Required && ref != point.Field {
				return fmt.Errorf("missing required recorded input %s", ref)
			}
			continue
		}
		typ := preparationCoreFields[ref]
		f, hasSchema := fields[ref]
		if hasSchema {
			if f.Owner != point.Owner {
				return fmt.Errorf("recorded input %s uses another package's schema", ref)
			}
			typ = f.Type
			value, err = preparationFieldValue(f, value)
		} else {
			value, err = preparationScalar(typ, value)
		}
		if err != nil {
			return fmt.Errorf("recorded input %s: %w", ref, err)
		}
		inputs[ref] = value
		if !strings.HasPrefix(ref, "book.") {
			actual, present, err := preparationValue(current, ref)
			if err == nil && present {
				actual, err = preparationScalar(typ, actual)
			}
			if err != nil || !present || !reflect.DeepEqual(actual, value) {
				return fmt.Errorf("recorded input %s differs from current source facts", ref)
			}
		}
	}
	if len(inputs) != len(s.Inputs) {
		return fmt.Errorf("recorded inputs contain undeclared fields")
	}
	params := map[string]any{}
	for _, param := range derivation.Params {
		value, present := s.Params[param.Name]
		if !present {
			return fmt.Errorf("missing recorded parameter %s", param.Name)
		}
		value, err := preparationScalar(param.Type, value)
		if err != nil {
			return err
		}
		params[param.Name], err = checkedParam(param, value)
		if err != nil {
			return err
		}
	}
	if len(params) != len(s.Params) {
		return fmt.Errorf("recorded parameters contain undeclared fields")
	}
	for _, check := range []struct {
		program cel.Program
		inputs  map[string]any
	}{{point.when, map[string]any{"inputs": inputs}}, {derivation.when, map[string]any{"inputs": inputs, "params": params}}} {
		value, err := budget.eval(check.program, check.inputs)
		if err != nil || value != types.True {
			return fmt.Errorf("recorded applicability is invalid: %v", err)
		}
	}
	value, err := budget.eval(derivation.expr, map[string]any{"inputs": inputs, "params": params})
	if err != nil {
		return err
	}
	output, ok := fields[point.Field]
	if !ok || output.Owner != point.Owner {
		return fmt.Errorf("recorded output schema unavailable")
	}
	nativeValue, err := preparationCELScalar(value)
	if err != nil {
		return err
	}
	proposed, err := preparationFieldValue(output, nativeValue)
	if err != nil {
		return err
	}
	recorded, present, err := preparationValue(current, point.Field)
	if err == nil && present {
		recorded, err = preparationFieldValue(output, recorded)
	}
	if err != nil || !present || !reflect.DeepEqual(proposed, recorded) {
		return fmt.Errorf("replayed output differs from recorded value")
	}
	return nil
}
