package book

import (
	jsonv2 "encoding/json/v2"
	"fmt"
	"reflect"

	"gopkg.in/yaml.v3"
)

// A pointer preserves the distinction between omitted precision and an
// explicitly declared whole-unit denomination (scale: 0).
type unitDefInput struct {
	Symbol string `yaml:"symbol" json:"symbol"`
	Scale  *int   `yaml:"scale" json:"scale"`
	Name   string `yaml:"name" json:"name"`
}

func (in unitDefInput) resolve() (UnitDef, error) {
	out := UnitDef{Symbol: in.Symbol, Name: in.Name}
	if in.Scale != nil {
		if *in.Scale < 0 || *in.Scale > MaxAmountScale {
			return UnitDef{}, fmt.Errorf("unit %q: scale must be between 0 and %d", in.Symbol, MaxAmountScale)
		}
		out.Scale = *in.Scale
		return out, nil
	}
	if scale, known := DefaultScale(in.Symbol); known {
		out.Scale = scale
		return out, nil
	}
	return UnitDef{}, fmt.Errorf("unit %q: scale is required for an unknown symbol", in.Symbol)
}

// UnmarshalYAML resolves known currency defaults and refuses to silently
// assume zero precision for custom units in book.yaml.
func (u *UnitDef) UnmarshalYAML(node *yaml.Node) error {
	var in unitDefInput
	if err := rejectFractions(node, reflect.TypeOf(in)); err != nil {
		return err
	}
	if err := node.Decode(&in); err != nil {
		return err
	}
	out, err := in.resolve()
	if err != nil {
		return err
	}
	*u = out
	return nil
}

// UnmarshalJSON applies the same rule to account unit templates submitted
// through the API and unit definitions loaded from server projections.
func (u *UnitDef) UnmarshalJSON(data []byte) error {
	var in unitDefInput
	if err := jsonv2.Unmarshal(data, &in); err != nil {
		return err
	}
	out, err := in.resolve()
	if err != nil {
		return err
	}
	*u = out
	return nil
}
