package book

import (
	"fmt"
	"strconv"

	"gopkg.in/yaml.v3"
)

// opening_inventory in book.yaml writes amounts the way journal files do:
// cost at the book currency's scale and quantity at the unit's
// ("acquisition_cost: 1234.56", "quantity: 0.5"). An entry written with
// *_minor keys is the earlier form, minor-unit integers and a scaled-integer
// quantity; it still reads as written, so no book is read at the wrong scale.
// InventoryOpening's own YAML tags describe only that earlier form; the
// engine keeps minor units, and its JSON (hashed by holdings) is unchanged.

type openingInventoryText struct {
	Account              string                    `yaml:"account"`
	Unit                 string                    `yaml:"unit"`
	Method               string                    `yaml:"method,omitempty"`
	Quantity             yaml.Node                 `yaml:"quantity"`
	CarryingValue        yaml.Node                 `yaml:"carrying_value"`
	AcquisitionCost      yaml.Node                 `yaml:"acquisition_cost"`
	AllocationCost       yaml.Node                 `yaml:"allocation_cost"`
	CarryingValueMinor   yaml.Node                 `yaml:"carrying_value_minor"`
	AcquisitionCostMinor yaml.Node                 `yaml:"acquisition_cost_minor"`
	AllocationCostMinor  yaml.Node                 `yaml:"allocation_cost_minor"`
	AllocationPolicy     string                    `yaml:"allocation_policy,omitempty"`
	Lots                 []openingInventoryLotText `yaml:"lots"`
}

type openingInventoryLotText struct {
	ID        string    `yaml:"id"`
	Date      Date      `yaml:"date"`
	Quantity  yaml.Node `yaml:"quantity"`
	Cost      yaml.Node `yaml:"cost"`
	CostMinor yaml.Node `yaml:"cost_minor"`
}

// The written form. acquisition_cost is always written, null when unknown,
// so an entry always says which form it is in.
type openingInventoryOut struct {
	Account          string                   `yaml:"account"`
	Unit             string                   `yaml:"unit"`
	Method           string                   `yaml:"method,omitempty"`
	Quantity         *yaml.Node               `yaml:"quantity"`
	CarryingValue    *yaml.Node               `yaml:"carrying_value,omitempty"`
	AcquisitionCost  *yaml.Node               `yaml:"acquisition_cost"`
	Lots             []openingInventoryLotOut `yaml:"lots,omitempty"`
	AllocationCost   *yaml.Node               `yaml:"allocation_cost,omitempty"`
	AllocationPolicy string                   `yaml:"allocation_policy,omitempty"`
}

type openingInventoryLotOut struct {
	ID       string     `yaml:"id"`
	Date     Date       `yaml:"date"`
	Quantity *yaml.Node `yaml:"quantity"`
	Cost     *yaml.Node `yaml:"cost"`
}

func present(n yaml.Node) bool { return n.Kind != 0 }

func null(n yaml.Node) bool { return n.Kind == 0 || n.Tag == "!!null" }

// parseOpeningInventory reads the opening_inventory sequence at the book's
// scale and unit table.
func parseOpeningInventory(node *yaml.Node, scale int, units Units) ([]InventoryOpening, error) {
	var entries []openingInventoryText
	if err := node.Decode(&entries); err != nil {
		return nil, err
	}
	var out []InventoryOpening
	for i, e := range entries {
		where := fmt.Sprintf("opening_inventory[%d]", i)
		legacy := present(e.CarryingValueMinor) || present(e.AcquisitionCostMinor) || present(e.AllocationCostMinor)
		decimal := present(e.CarryingValue) || present(e.AcquisitionCost) || present(e.AllocationCost)
		for _, lot := range e.Lots {
			legacy = legacy || present(lot.CostMinor)
			decimal = decimal || present(lot.Cost)
		}
		if legacy && decimal {
			return nil, fmt.Errorf("%s mixes *_minor fields with decimal amounts; write one form", where)
		}
		o := InventoryOpening{Account: e.Account, Unit: e.Unit, Method: e.Method, AllocationPolicy: e.AllocationPolicy}
		var quantity func(yaml.Node, string) (int64, error)
		var cost func(yaml.Node, string) (*int64, error)
		text := func(n yaml.Node, field string) (string, bool, error) {
			t, ok, err := amountNodeText(n)
			if err != nil {
				return "", false, fmt.Errorf("%s.%s: %w", where, field, err)
			}
			return t, ok, nil
		}
		if legacy {
			integer := func(t, field string) (int64, error) {
				v, err := strconv.ParseInt(t, 10, 64)
				if err != nil {
					return 0, fmt.Errorf("%s.%s: %q is not a minor-unit integer", where, field, t)
				}
				return v, nil
			}
			quantity = func(n yaml.Node, field string) (int64, error) {
				t, ok, err := text(n, field)
				if !ok || err != nil {
					return 0, err
				}
				return integer(t, field)
			}
			cost = func(n yaml.Node, field string) (*int64, error) {
				t, ok, err := text(n, field)
				if !ok || err != nil {
					return nil, err
				}
				v, err := integer(t, field)
				return &v, err
			}
		} else {
			unit, ok := units.Lookup(e.Unit)
			if !ok {
				return nil, fmt.Errorf("%s: unit %q is not in the book's unit table", where, e.Unit)
			}
			quantity = func(n yaml.Node, field string) (int64, error) {
				t, ok, err := text(n, field)
				if !ok || err != nil {
					return 0, err
				}
				v, err := ParseDecimalAmount(t, unit.Scale)
				if err != nil {
					return 0, fmt.Errorf("%s.%s: %w", where, field, err)
				}
				return v, nil
			}
			cost = func(n yaml.Node, field string) (*int64, error) {
				t, ok, err := text(n, field)
				if !ok || err != nil {
					return nil, err
				}
				v, err := ParseDecimalAmount(t, scale)
				if err != nil {
					return nil, fmt.Errorf("%s.%s: %w", where, field, err)
				}
				return &v, nil
			}
		}
		pick := func(decimalNode, legacyNode yaml.Node) yaml.Node {
			if legacy {
				return legacyNode
			}
			return decimalNode
		}
		var err error
		if o.Quantity, err = quantity(e.Quantity, "quantity"); err != nil {
			return nil, err
		}
		if o.CarryingValueMinor, err = cost(pick(e.CarryingValue, e.CarryingValueMinor), "carrying_value"); err != nil {
			return nil, err
		}
		if o.AcquisitionCostMinor, err = cost(pick(e.AcquisitionCost, e.AcquisitionCostMinor), "acquisition_cost"); err != nil {
			return nil, err
		}
		if o.AllocationCostMinor, err = cost(pick(e.AllocationCost, e.AllocationCostMinor), "allocation_cost"); err != nil {
			return nil, err
		}
		for j, lot := range e.Lots {
			l := InventoryOpeningLot{ID: lot.ID, Date: lot.Date}
			if l.Quantity, err = quantity(lot.Quantity, fmt.Sprintf("lots[%d].quantity", j)); err != nil {
				return nil, err
			}
			c, err := cost(pick(lot.Cost, lot.CostMinor), fmt.Sprintf("lots[%d].cost", j))
			if err != nil {
				return nil, err
			}
			if c != nil {
				l.CostMinor = *c
			}
			o.Lots = append(o.Lots, l)
		}
		out = append(out, o)
	}
	return out, nil
}

// openingInventoryNode writes opening entries in the decimal form.
func openingInventoryNode(opening []InventoryOpening, scale int, units Units) (*yaml.Node, error) {
	cost := func(v *int64) *yaml.Node {
		if v == nil {
			return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
		}
		return amountScalar(*v, scale)
	}
	optional := func(v *int64) *yaml.Node {
		if v == nil {
			return nil
		}
		return amountScalar(*v, scale)
	}
	out := make([]openingInventoryOut, 0, len(opening))
	for _, o := range opening {
		unit, ok := units.Lookup(o.Unit)
		if !ok {
			return nil, fmt.Errorf("opening_inventory: unit %q is not in the book's unit table", o.Unit)
		}
		e := openingInventoryOut{Account: o.Account, Unit: o.Unit, Method: o.Method,
			Quantity:      amountScalar(o.Quantity, unit.Scale),
			CarryingValue: optional(o.CarryingValueMinor), AcquisitionCost: cost(o.AcquisitionCostMinor),
			AllocationCost: optional(o.AllocationCostMinor), AllocationPolicy: o.AllocationPolicy}
		for _, l := range o.Lots {
			e.Lots = append(e.Lots, openingInventoryLotOut{ID: l.ID, Date: l.Date, Quantity: amountScalar(l.Quantity, unit.Scale), Cost: amountScalar(l.CostMinor, scale)})
		}
		out = append(out, e)
	}
	return readableYAML(out)
}

// withoutKey returns a copy of a mapping node without key, and the value
// it held (nil when absent).
func withoutKey(node *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
	if node.Kind != yaml.MappingNode {
		return node, nil
	}
	var value *yaml.Node
	copied := *node
	copied.Content = make([]*yaml.Node, 0, len(node.Content))
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			value = node.Content[i+1]
			continue
		}
		copied.Content = append(copied.Content, node.Content[i], node.Content[i+1])
	}
	return &copied, value
}

// WithOpeningInventory changes one root field while preserving other YAML
// values/comments. Cost state travels with the new book, not a hidden cache.
// The entries are written in the decimal form at the book's own scales.
func WithOpeningInventory(data []byte, opening []InventoryOpening) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, &yaml.TypeError{Errors: []string{"book configuration must be a mapping"}}
	}
	cfg, err := ParseConfigBytes(data)
	if err != nil {
		return nil, err
	}
	value, err := openingInventoryNode(opening, cfg.Scale, cfg.UnitTable())
	if err != nil {
		return nil, err
	}
	root := doc.Content[0]
	replaced := false
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == "opening_inventory" {
			root.Content[i+1], replaced = value, true
			break
		}
	}
	if !replaced && len(opening) > 0 {
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "opening_inventory"}, value)
	}
	// The rest of the file is written again from what was read.
	quoteUnreadableText(&doc)
	return yaml.Marshal(&doc)
}
