package asset

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
)

// The named-argument surface of the table primitives.
//
// Recipes in region overlays and the MCP calculator tools both call the
// primitives through here, by name with named arguments, so the Go
// signatures above can change freely while the public contract stays
// put. The contract's rules (bindings compatibility, see
// architecture/2026-09-16-cel-region-overlays.md §2):
//
//   - every added argument has a default that reproduces prior output
//     bit-for-bit, and defaults are frozen forever;
//   - same inputs → same rows, per Version, forever. A change that alters
//     output for any existing input is a new Version; the old one stays
//     in the binary because replay of a sealed record is an integrity
//     check, not a correctness check.
//
// A recorded schedule's provenance names the primitive versions it ran
// under, and replay refuses to guess when they are gone.

// PrimitiveArg documents one named argument.
type PrimitiveArg struct {
	Name     string
	Type     string // int | month | rounding
	Required bool
	Default  any
	Doc      string
}

// Primitive is one table calculator by name.
type Primitive struct {
	Name    string
	Version int
	Doc     string
	Args    []PrimitiveArg
	run     func(a primitiveArgs) ([]book.ScheduleRow, error)
}

var primitives = []Primitive{
	{
		Name: "declining_table", Version: 2,
		Doc: "Declining-balance rows: each row is remaining_book_value × rate_bp/10000. The last row is NOT forced onto salvage — a declining series never exhausts its basis, which is why jurisdictions bolt a switch onto it. Use for the head of a two-phase schedule with salvage 0.",
		Args: []PrimitiveArg{
			{Name: "basis", Type: "int", Required: true, Doc: "Basis to depreciate from, integer minor units (yen, cents) — usually acquisition_cost for a head."},
			{Name: "rate_bp", Type: "int", Required: true, Doc: "Rate PER ROW in basis points (1 bp = 0.0001). With step_months=12 this is the published annual rate verbatim: 0.500 → 5000."},
			{Name: "periods", Type: "int", Required: true, Doc: "Number of rows to emit."},
			{Name: "salvage", Type: "int", Default: int64(0), Doc: "Residual the table terminates on. 0 for a head — the tail lands on the residual (JP 備忘価額 1 円 goes on the tail)."},
			{Name: "start", Type: "month", Required: true, Doc: "Month of the first row, YYYY-MM. For an annual-cadence book the fiscal year's last month."},
			{Name: "step_months", Type: "int", Default: int64(12), Doc: "Calendar months between rows: 12 for annual rows (the usual case), 1 for monthly."},
			{Name: "rounding", Type: "rounding", Default: string(RoundFloor), Doc: "How a fractional charge is settled: floor (default) | half_up | ceil."},
		},
		run: func(a primitiveArgs) ([]book.ScheduleRow, error) {
			return DecliningTable(a.int64("basis"), int(a.int64("rate_bp")), int(a.int64("periods")), a.int64("salvage"), a.month("start"), int(a.int64("step_months")), a.rounding("rounding"))
		},
	},
	{
		Name: "flat_table", Version: 2,
		Doc: "Fixed-charge rows: amount_per_row every row until the basis is written down to salvage, then a final short row. The row count is derived. This is the post-switch tail shape (JP 改定取得価額 × 改定償却率 is a fixed yearly amount shown on every tail row of 別表16(2)).",
		Args: []PrimitiveArg{
			{Name: "basis", Type: "int", Required: true, Doc: "Basis to depreciate from — the book value at the switch (JP 改定取得価額)."},
			{Name: "amount_per_row", Type: "int", Required: true, Doc: "The fixed charge on every row, integer minor units, already rounded the way the jurisdiction prescribes."},
			{Name: "salvage", Type: "int", Default: int64(0), Doc: "Residual the table terminates on (JP 備忘価額: 1)."},
			{Name: "start", Type: "month", Required: true, Doc: "Month of the first row, YYYY-MM."},
			{Name: "step_months", Type: "int", Default: int64(12), Doc: "Calendar months between rows: 12 for annual rows, 1 for monthly."},
		},
		run: func(a primitiveArgs) ([]book.ScheduleRow, error) {
			return FlatTable(a.int64("basis"), a.int64("amount_per_row"), a.int64("salvage"), a.month("start"), int(a.int64("step_months")))
		},
	},
	{
		Name: "straight_line_table", Version: 2,
		Doc: "Straight-line rows: (basis − salvage) split evenly over periods rows; the rows always sum exactly. Use for 定額法 outright, or for a tail that prescribes an even split (US MACRS crossover).",
		Args: []PrimitiveArg{
			{Name: "basis", Type: "int", Required: true, Doc: "Basis to depreciate from — acquisition_cost outright, or the book value at the switch for a tail."},
			{Name: "periods", Type: "int", Required: true, Doc: "Number of rows to emit."},
			{Name: "salvage", Type: "int", Default: int64(0), Doc: "Residual the table terminates on."},
			{Name: "start", Type: "month", Required: true, Doc: "Month of the first row, YYYY-MM."},
			{Name: "step_months", Type: "int", Default: int64(12), Doc: "Calendar months between rows: 12 for annual rows, 1 for monthly."},
			{Name: "rounding", Type: "rounding", Default: string(RoundFloor), Doc: "How the per-row charge is settled: floor (default) | half_up | ceil."},
		},
		run: func(a primitiveArgs) ([]book.ScheduleRow, error) {
			return StraightLineTable(a.int64("basis"), int(a.int64("periods")), a.int64("salvage"), a.month("start"), int(a.int64("step_months")), a.rounding("rounding"))
		},
	},
}

// Primitives lists the calculators, in a stable order.
func Primitives() []Primitive { return primitives }

// PrimitiveByName looks one up.
func PrimitiveByName(name string) (Primitive, bool) {
	for _, p := range primitives {
		if p.Name == name {
			return p, true
		}
	}
	return Primitive{}, false
}

// PrimitiveByVersion retains historical arithmetic for exact source replay.
// Host allocation/calendar bounds apply to every version.
func PrimitiveByVersion(name string, version int) (Primitive, bool) {
	p, ok := PrimitiveByName(name)
	if !ok || (version != 1 && version != p.Version) {
		return Primitive{}, false
	}
	if version == 1 {
		p.Version = 1
		if name == "declining_table" {
			p.run = func(a primitiveArgs) ([]book.ScheduleRow, error) {
				return decliningTableV1(a.int64("basis"), int(a.int64("rate_bp")), int(a.int64("periods")), a.int64("salvage"), a.month("start"), int(a.int64("step_months")), a.rounding("rounding"))
			}
		}
		if name == "flat_table" {
			p.run = func(a primitiveArgs) ([]book.ScheduleRow, error) {
				return flatTableV1(a.int64("basis"), a.int64("amount_per_row"), a.int64("salvage"), a.month("start"), int(a.int64("step_months")))
			}
		}
	}
	return p, true
}

// CallPrimitive runs a calculator by name with named arguments. Numbers
// may arrive as int, int64, float64 (integral), jsonx.Number or a decimal
// string; months as "YYYY-MM" or book.Month; rounding as its name.
// Unknown argument names are an error — a misspelt option must not
// silently become its default.
func CallPrimitive(name string, args map[string]any) ([]book.ScheduleRow, error) {
	p, ok := PrimitiveByName(name)
	if !ok {
		return nil, fmt.Errorf("asset: unknown primitive %q", name)
	}
	pa, err := p.decode(args)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return p.run(pa)
}

func CallPrimitiveVersion(name string, version int, args map[string]any) ([]book.ScheduleRow, error) {
	p, ok := PrimitiveByVersion(name, version)
	if !ok {
		return nil, fmt.Errorf("asset: primitive %s@%d is unavailable", name, version)
	}
	pa, err := p.decode(args)
	if err != nil {
		return nil, fmt.Errorf("%s@%d: %w", name, version, err)
	}
	return p.run(pa)
}

type primitiveArgs map[string]any

// ArgError is a bad named argument: Arg is the argument's name and
// Detail the rest of the sentence (" is required", ": … is not YYYY-MM").
// Typed so a caller that exposes an argument under another name (the
// MCP calculators' start_period) can report its own spelling.
type ArgError struct {
	Arg    string
	Detail string
}

func (e *ArgError) Error() string { return e.Arg + e.Detail }

func (a primitiveArgs) int64(name string) int64      { return a[name].(int64) }
func (a primitiveArgs) month(name string) book.Month { return a[name].(book.Month) }
func (a primitiveArgs) rounding(name string) Rounding {
	return a[name].(Rounding)
}

func (p Primitive) decode(args map[string]any) (primitiveArgs, error) {
	out := primitiveArgs{}
	known := map[string]bool{}
	for _, spec := range p.Args {
		known[spec.Name] = true
		v, present := args[spec.Name]
		if !present || v == nil {
			if spec.Required {
				return nil, &ArgError{Arg: spec.Name, Detail: " is required"}
			}
			v = spec.Default
		}
		switch spec.Type {
		case "int":
			n, ok := ArgInt(v)
			if p.Version == 1 {
				n, ok = legacyArgInt(v)
			}
			if !ok {
				return nil, &ArgError{Arg: spec.Name, Detail: fmt.Sprintf(" must be an integer, got %v", v)}
			}
			if (spec.Name == "periods" || spec.Name == "rate_bp" || spec.Name == "step_months") && int64(int(n)) != n {
				return nil, &ArgError{Arg: spec.Name, Detail: " exceeds the native integer range"}
			}
			out[spec.Name] = n
		case "month":
			m, err := ArgMonth(v)
			if err != nil {
				return nil, &ArgError{Arg: spec.Name, Detail: ": " + err.Error()}
			}
			out[spec.Name] = m
		case "rounding":
			s, _ := v.(string)
			if r, ok := v.(Rounding); ok {
				s = string(r)
			}
			r, err := ParseRounding(s)
			if err != nil {
				return nil, err
			}
			out[spec.Name] = r
		}
	}
	for k := range args {
		if !known[k] {
			return nil, fmt.Errorf("unknown argument %q", k)
		}
	}
	return out, nil
}

// Version 1 accepted a numeric string's leading integer and converted integral
// floats directly. Preserve that decoding only for recorded-version replay.
func legacyArgInt(v any) (int64, bool) {
	if n, ok := v.(string); ok {
		var value int64
		_, err := fmt.Sscanf(strings.TrimSpace(n), "%d", &value)
		return value, err == nil
	}
	if n, ok := v.(float64); ok {
		if n != math.Trunc(n) {
			return 0, false
		}
		return int64(n), true
	}
	return ArgInt(v)
}

// ArgInt accepts the numeric shapes a named argument can arrive in.
// Floats must be integral and within the exact JSON-number range. Larger
// amounts use int64, jsonx.Number or decimal integer strings instead.
func ArgInt(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) || n != math.Trunc(n) || math.Abs(n) > 9007199254740991 {
			return 0, false
		}
		return int64(n), true
	case jsonx.Number:
		i, err := n.Int64()
		if err != nil {
			return 0, false
		}
		return i, true
	case string:
		i, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64)
		return i, err == nil
	}
	return 0, false
}

// ArgMonth accepts a book.Month or a "YYYY-MM" string.
func ArgMonth(v any) (book.Month, error) {
	switch m := v.(type) {
	case book.Month:
		return m, nil
	case string:
		var out book.Month
		if err := out.UnmarshalJSON([]byte(`"` + strings.TrimSpace(m) + `"`)); err != nil {
			return book.Month{}, fmt.Errorf("%q is not YYYY-MM", m)
		}
		return out, nil
	}
	return book.Month{}, fmt.Errorf("expected YYYY-MM, got %v", v)
}
