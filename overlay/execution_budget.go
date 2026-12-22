package overlay

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"time"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"
	"cel.dev/cel-go/interpreter"
	"github.com/irisbooks/iris/accounting/asset"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
)

var errExecutionLimit = errors.New("Overlay evaluation limit exceeded")

const (
	validationCostLimit       = 50_000_000
	validationCallLimit       = 1_000_000
	validationInputLimit      = 512 << 20
	validationOutputLimit     = 1 << 20
	validationCollectionLimit = 100_000
)

type executionBudget struct {
	cost, limit                    uint64
	calls, inputBytes, outputBytes int
	issues                         int
	err                            error
}

func newExecutionBudget() *executionBudget {
	return &executionBudget{limit: validationCostLimit}
}

func (b *executionBudget) fail(reason string) error {
	if b.err == nil {
		b.err = fmt.Errorf("%w: %s", errExecutionLimit, reason)
	}
	return b.err
}

func (b *executionBudget) charge(cost uint64) error {
	if b.err != nil {
		return b.err
	}
	if b.cost > b.limit || cost > b.limit-b.cost {
		return b.fail("aggregate execution cost")
	}
	b.cost += cost
	return nil
}

func (b *executionBudget) eval(prg cel.Program, act map[string]any) (ref.Val, error) {
	if b.err != nil {
		return nil, b.err
	}
	b.calls++
	if b.calls > validationCallLimit {
		return nil, b.fail("expression count")
	}
	value, details, err := prg.Eval(act)
	if details != nil && details.ActualCost() != nil {
		if budgetErr := b.charge(*details.ActualCost()); budgetErr != nil {
			return nil, budgetErr
		}
	}
	var cancelled interpreter.EvalCancelledError
	if errors.As(err, &cancelled) && cancelled.Cause == interpreter.CostLimitExceeded || errors.Is(err, errExecutionLimit) {
		return nil, b.fail("expression/native helper cost or allocation")
	}
	return value, err
}

func (b *executionBudget) bool(prg cel.Program, act map[string]any) (bool, error) {
	value, err := b.eval(prg, act)
	if err != nil {
		return false, err
	}
	v, ok := value.(types.Bool)
	if !ok {
		return false, fmt.Errorf("expected bool, got %s", value.Type())
	}
	return bool(v), nil
}

func (b *executionBudget) input(extra map[string]any) error {
	if b.err != nil {
		return b.err
	}
	// Check the Go tree before JSON encoding: cyclic/shared containers and
	// oversized strings must not expand into an unbounded intermediate buffer.
	nodes, bytes := 0, 0
	var walk func(reflect.Value, int) bool
	walk = func(value reflect.Value, depth int) bool {
		if value.IsValid() && value.Kind() == reflect.Interface && !value.IsNil() {
			return walk(value.Elem(), depth)
		}
		nodes++
		if nodes > 4096 || depth > 16 || bytes > book.MaxExtraJSONBytes {
			return false
		}
		if !value.IsValid() {
			return true
		}
		if value.Kind() == reflect.Interface {
			return true // nil interface
		}
		switch value.Kind() {
		case reflect.Map:
			if value.Type().Key().Kind() != reflect.String || value.Len() > 4096-nodes {
				return false
			}
			for iterator := value.MapRange(); iterator.Next(); {
				key := iterator.Key().String()
				bytes += len(key)
				if len(key) > 256 || !walk(iterator.Value(), depth+1) {
					return false
				}
			}
		case reflect.Slice, reflect.Array:
			if value.Len() > 4096-nodes {
				return false
			}
			for index := 0; index < value.Len(); index++ {
				if !walk(value.Index(index), depth+1) {
					return false
				}
			}
		case reflect.String:
			bytes += value.Len()
		case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
			bytes += 24
		case reflect.Struct:
			switch value.Interface().(type) {
			case time.Time, book.Date, book.Month:
				bytes += 64
			default:
				return false
			}
		default:
			return false
		}
		return bytes <= book.MaxExtraJSONBytes
	}
	if !walk(reflect.ValueOf(extra), 0) {
		return b.fail("extension input exceeds data/depth/count/256 KiB bounds")
	}
	raw, err := book.EncodeExtraJSON(extra)
	if err != nil {
		return b.fail("invalid/bounded extension input: " + err.Error())
	}
	b.inputBytes += len(raw)
	if b.inputBytes > validationInputLimit {
		return b.fail("512 MiB aggregate input")
	}
	return b.err
}

func (b *executionBudget) config(cfg book.Config) error {
	if len(cfg.Units) > 256 {
		return b.fail("declared unit count exceeds 256")
	}
	for _, unit := range cfg.Units {
		if err := b.input(map[string]any{"symbol": unit.Symbol, "scale": unit.Scale}); err != nil {
			return err
		}
	}
	if err := b.input(cfg.Extra); err != nil {
		return err
	}
	return b.input(map[string]any{"book_id": cfg.BookID, "name": cfg.Name, "region": cfg.Region, "language": cfg.Language, "currency": cfg.Currency, "overlay": cfg.Overlay, "overlays": cfg.Overlays})
}

func (b *executionBudget) addIssue(out *[]book.Issue, issue book.Issue) {
	if b.err != nil {
		return
	}
	if len(issue.FilePath) > 4096 || len(issue.MsgCode) > 4096 || len(issue.Message) > 16384 || len(issue.Texts) > 32 || len(issue.References) > 256 {
		b.fail("issue field allocation")
		return
	}
	for language, text := range issue.Texts {
		if len(language) > 256 || len(text) > 16384 {
			b.fail("issue text allocation")
			return
		}
	}
	// The whole issue counts, not only the fields the cloud's answers carry.
	raw, err := jsonx.Marshal(struct {
		Severity, FilePath, Code, Message string
		Args                              map[string]any
		Texts                             map[string]string
		References                        []string
		Source                            string
	}{issue.Severity, issue.FilePath, string(issue.MsgCode), issue.Message, issue.Args, issue.Texts, issue.References, issue.Source})
	if err != nil {
		b.fail("non-data issue output")
		return
	}
	b.outputBytes += len(raw)
	b.issues++
	if b.outputBytes > validationOutputLimit || b.issues > 10000 {
		b.fail("issue count/1 MiB output")
		return
	}
	*out = append(*out, issue)
}

// Table size is known from scalar inputs. Refuse excessive native work before
// the arithmetic primitive allocates rows, including flat_table's derived size.
func (b *executionBudget) table(name string, args map[string]any) error {
	rows, _ := asset.ArgInt(args["periods"])
	if name == "flat_table" {
		basis, basisOK := asset.ArgInt(args["basis"])
		amount, amountOK := asset.ArgInt(args["amount_per_row"])
		salvage := int64(0)
		salvageOK := true
		if raw, exists := args["salvage"]; exists {
			salvage, salvageOK = asset.ArgInt(raw)
		}
		if basisOK && amountOK && salvageOK && basis > 0 && amount > 0 && salvage >= 0 && salvage <= basis {
			total := basis - salvage
			rows = total / amount
			if total%amount != 0 {
				rows++
			}
		}
	}
	if rows > book.MaxAssetScheduleRows {
		return b.fail("native table exceeds 4096 rows")
	}
	if rows > 0 {
		return b.charge(uint64(rows)*4 + 1)
	}
	return b.charge(1) // Invalid scalar arguments are diagnosed by the primitive.
}

func (b *executionBudget) legacyTable(name string, args map[string]any) error {
	// The historical decoder accepts integer prefixes and unsafe float inputs.
	// If the current estimator cannot read those scalars, charge the full host
	// row bound; ordinary exact arguments pay only for their actual row count.
	for _, key := range []string{"periods", "basis", "amount_per_row", "salvage"} {
		if value, exists := args[key]; exists {
			if _, ok := asset.ArgInt(value); !ok {
				return b.charge(uint64(book.MaxAssetScheduleRows)*8 + 1)
			}
		}
	}
	return b.table(name, args) // v1 also executes a bounded scalar-validation pass.
}

// CEL values can share nested containers; converting a small expression's DAG
// into an unrestricted Go tree could allocate far beyond its top-level size.
// Bound every native conversion before creating message/proposal/result data.
func limitedNative(value ref.Val) (any, error) {
	nodes, bytes := 0, 0
	var convert func(ref.Val, int) (any, error)
	convert = func(value ref.Val, depth int) (any, error) {
		nodes++
		if nodes > 4096 || depth > 16 || bytes > book.MaxExtraJSONBytes {
			return nil, fmt.Errorf("%w: native value exceeds depth/count/256 KiB", errExecutionLimit)
		}
		switch v := value.(type) {
		case types.Null:
			return nil, nil
		case types.Bool:
			bytes += 5
			return bool(v), nil
		case types.Int:
			bytes += 24
			return int64(v), nil
		case types.Uint:
			bytes += 24
			return uint64(v), nil
		case types.Double:
			if math.IsInf(float64(v), 0) || math.IsNaN(float64(v)) {
				return nil, fmt.Errorf("unsupported non-finite number")
			}
			bytes += 32
			return float64(v), nil
		case types.String:
			bytes += len(v)
			if bytes > book.MaxExtraJSONBytes {
				return nil, fmt.Errorf("%w: native strings exceed 256 KiB", errExecutionLimit)
			}
			return string(v), nil
		case types.Timestamp:
			bytes += 64
			return v.Time, nil
		case traits.Lister:
			size, ok := v.Size().(types.Int)
			if !ok || size < 0 || size > types.Int(4096-nodes) {
				return nil, fmt.Errorf("%w: native list exceeds value count", errExecutionLimit)
			}
			out := make([]any, 0, int(size))
			for iterator := v.Iterator(); iterator.HasNext() == types.True; {
				item, err := convert(iterator.Next(), depth+1)
				if err != nil {
					return nil, err
				}
				out = append(out, item)
			}
			return out, nil
		case traits.Mapper:
			size, ok := v.Size().(types.Int)
			if !ok || size < 0 || size > types.Int(4096-nodes) {
				return nil, fmt.Errorf("%w: native map exceeds value count", errExecutionLimit)
			}
			out := make(map[string]any, int(size))
			for iterator := v.Iterator(); iterator.HasNext() == types.True; {
				key, ok := iterator.Next().(types.String)
				if !ok || len(key) > 256 {
					return nil, fmt.Errorf("native maps require bounded string keys")
				}
				bytes += len(key)
				item, err := convert(v.Get(key), depth+1)
				if err != nil {
					return nil, err
				}
				out[string(key)] = item
			}
			return out, nil
		default:
			return nil, fmt.Errorf("cannot expose opaque/non-data CEL value %s", value.Type())
		}
	}
	out, err := convert(value, 0)
	if err == nil && bytes > book.MaxExtraJSONBytes {
		return nil, fmt.Errorf("%w: native value exceeds 256 KiB", errExecutionLimit)
	}
	return out, err
}
