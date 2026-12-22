package overlay

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/irisbooks/iris/book/bookedit"
	"github.com/irisbooks/iris/internal/bykey"

	exprpb "google.golang.org/genproto/googleapis/api/expr/v1alpha1"
)

// ErrIncompatibleBindings identifies definitions that require workflow inputs
// removed in bindings v4. Reinstalling an old immutable package cannot restore
// those inputs: its author must publish a compatible definition.
var ErrIncompatibleBindings = errors.New("incompatible overlay bindings v4: workflow state belongs to the host")

func workflowKey(key, parent string) bool {
	return bookedit.IsWorkflowField(key, parent)
}

func checkWorkflowPath(path string) error {
	parts := strings.Split(path, ".")
	parent := ""
	for _, key := range parts {
		if workflowKey(key, parent) {
			return fmt.Errorf("%w: %s", ErrIncompatibleBindings, path)
		}
		parent = key
	}
	return nil
}

// recordFacts copies nested extension data without lifecycle metadata. Copying
// rather than deleting also keeps the author's source and host guards intact.
func recordFacts(value any, parent string) any {
	switch v := value.(type) {
	case map[string]any:
		if _, lines := v["lines"]; lines && v["date"] != nil {
			parent = "journal"
		}
		out := make(map[string]any, len(v))
		for key, item := range v {
			if !workflowKey(key, parent) {
				out[key] = recordFacts(item, key)
			}
		}
		return out
	case map[any]any:
		if _, lines := v["lines"]; lines && v["date"] != nil {
			parent = "journal"
		}
		out := make(map[any]any, len(v))
		for key, item := range v {
			name, _ := key.(string)
			if !workflowKey(name, parent) {
				out[key] = recordFacts(item, name)
			}
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = recordFacts(item, parent)
		}
		return out
	case []map[string]any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = recordFacts(item, parent)
		}
		return out
	default:
		return value
	}
}

func checkWorkflowValue(value any, parent string) error {
	switch v := value.(type) {
	case map[string]any:
		if _, lines := v["lines"]; lines && v["date"] != nil {
			parent = "journal"
		}
		for key, item := range bykey.All(v) {
			if workflowKey(key, parent) {
				return fmt.Errorf("%w: output field %s", ErrIncompatibleBindings, key)
			}
			if err := checkWorkflowValue(item, key); err != nil {
				return err
			}
		}
	case map[any]any:
		if _, lines := v["lines"]; lines && v["date"] != nil {
			parent = "journal"
		}
		text := func(a, b any) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) }
		for _, key := range slices.SortedFunc(maps.Keys(v), text) {
			name, _ := key.(string)
			if workflowKey(name, parent) {
				return fmt.Errorf("%w: output field %s", ErrIncompatibleBindings, name)
			}
			if err := checkWorkflowValue(v[key], name); err != nil {
				return err
			}
		}
	case []any:
		for _, item := range v {
			if err := checkWorkflowValue(item, parent); err != nil {
				return err
			}
		}
	}
	return nil
}

func expressionKey(e *exprpb.Expr) string {
	if s := e.GetSelectExpr(); s != nil {
		return s.Field
	}
	if c := e.GetCallExpr(); c != nil && c.Function == "_[_]" && len(c.Args) == 2 {
		return c.Args[1].GetConstExpr().GetStringValue()
	}
	return ""
}

// Check the parsed expression, including helper bodies, guards, map outputs
// and has() expansions. Computed keys cannot evade the recordFacts boundary.
func checkWorkflowExpression(e *exprpb.Expr, parent string) error {
	if e == nil {
		return nil
	}
	check := func(child *exprpb.Expr) error { return checkWorkflowExpression(child, "") }
	if s := e.GetSelectExpr(); s != nil {
		if workflowKey(s.Field, expressionKey(s.Operand)) {
			return fmt.Errorf("%w: field %s", ErrIncompatibleBindings, s.Field)
		}
		return check(s.Operand)
	}
	if c := e.GetCallExpr(); c != nil {
		if c.Function == "_[_]" && len(c.Args) == 2 {
			key := c.Args[1].GetConstExpr().GetStringValue()
			if workflowKey(key, expressionKey(c.Args[0])) {
				return fmt.Errorf("%w: field %s", ErrIncompatibleBindings, key)
			}
		}
		if err := check(c.Target); err != nil {
			return err
		}
		for _, arg := range c.Args {
			if err := check(arg); err != nil {
				return err
			}
		}
	}
	if l := e.GetListExpr(); l != nil {
		for _, item := range l.Elements {
			if err := checkWorkflowExpression(item, parent); err != nil {
				return err
			}
		}
	}
	if m := e.GetStructExpr(); m != nil {
		for _, entry := range m.Entries {
			key := entry.GetMapKey().GetConstExpr().GetStringValue()
			if key == "" {
				key = entry.GetFieldKey()
			}
			if workflowKey(key, parent) {
				return fmt.Errorf("%w: output field %s", ErrIncompatibleBindings, key)
			}
			if err := check(entry.GetMapKey()); err != nil {
				return err
			}
			if err := checkWorkflowExpression(entry.Value, key); err != nil {
				return err
			}
		}
	}
	if c := e.GetComprehensionExpr(); c != nil {
		for _, child := range []*exprpb.Expr{c.IterRange, c.AccuInit, c.LoopCondition, c.LoopStep, c.Result} {
			if err := check(child); err != nil {
				return err
			}
		}
	}
	return nil
}
