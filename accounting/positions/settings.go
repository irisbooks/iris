package positions

import (
	"fmt"

	"github.com/irisbooks/iris/accounting/inventory"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/bykey"
)

// Settings is the book's `inventory:` block: which holdings it covers, their
// cost method and where a cost correction goes.
type Settings struct {
	Method      inventory.Method // empty when the book selects none
	Accounts    []string         // empty covers every account
	Commodity   string           // empty covers every unit
	GainAccount string
}

// ReadSettings reads cfg's `inventory:` block. A book without one gets the
// zero Settings and declared is false. A key iris doesn't know is an error:
// a misspelled method would otherwise be calculated as FIFO.
func ReadSettings(cfg book.Config) (s Settings, declared bool, err error) {
	raw, ok := cfg.Extra["inventory"]
	if !ok || raw == nil {
		return Settings{}, ok, nil
	}
	block, ok := raw.(map[string]any)
	if !ok {
		return Settings{}, true, fmt.Errorf("inventory must be a mapping")
	}
	var params map[string]any
	for key, value := range bykey.All(block) {
		switch key {
		case "recipe":
			if value != nil && value != "" {
				return Settings{}, true, fmt.Errorf("inventory recipes require the pending typed overlay result contract")
			}
		case "params":
			if params, ok = value.(map[string]any); value != nil && !ok {
				return Settings{}, true, fmt.Errorf("inventory params must be a mapping")
			}
		default:
			return Settings{}, true, fmt.Errorf("unknown inventory setting %q", key)
		}
	}
	if s, err = ParseParams(params); err != nil {
		return Settings{}, true, err
	}
	if _, ok := cfg.UnitTable().Lookup(s.Commodity); s.Commodity != "" && !ok {
		return Settings{}, true, fmt.Errorf("inventory commodity %q is undeclared", s.Commodity)
	}
	return s, true, nil
}

// ParseParams reads inventory.params, which a completion also passes.
func ParseParams(params map[string]any) (Settings, error) {
	var s Settings
	var method string
	text := map[string]*string{"method": &method, "gain_account": &s.GainAccount, "commodity": &s.Commodity}
	for key, value := range bykey.All(params) {
		if key == "accounts" {
			continue
		}
		target, known := text[key]
		if !known {
			return Settings{}, fmt.Errorf("unknown inventory parameter %q", key)
		}
		if value == nil {
			continue
		}
		v, ok := value.(string)
		if !ok {
			return Settings{}, fmt.Errorf("inventory %s must be a string", key)
		}
		*target = v
	}
	s.Method = inventory.Method(method)
	if !supported(s.Method) {
		return Settings{}, fmt.Errorf("unsupported inventory method %q", method)
	}
	accounts, ok := params["accounts"].(map[string]any)
	if params["accounts"] != nil && !ok {
		return Settings{}, fmt.Errorf("inventory accounts must be a mapping")
	}
	for key, value := range bykey.All(accounts) {
		exact, ok := value.([]any)
		if key != "exact" || value != nil && !ok {
			return Settings{}, fmt.Errorf("inventory accounts supports an exact list of account references")
		}
		for _, item := range exact {
			account, ok := item.(string)
			if !ok || account == "" {
				return Settings{}, fmt.Errorf("inventory exact accounts must be nonempty strings")
			}
			if account == s.GainAccount {
				return Settings{}, fmt.Errorf("inventory accounts must differ from gain_account")
			}
			s.Accounts = append(s.Accounts, account)
		}
	}
	return s, nil
}

func supported(m inventory.Method) bool {
	switch inventory.EffectiveMethod(m) {
	case inventory.FIFO, inventory.Specific, inventory.MovingAverage:
		return true
	}
	return false
}

// Covers reports whether the settings select the holding. Money without a
// unit is never one.
func (s Settings) Covers(k Key) bool {
	if k.Unit == "" || s.Commodity != "" && k.Unit != s.Commodity {
		return false
	}
	for _, account := range s.Accounts {
		if account == k.Account {
			return true
		}
	}
	return len(s.Accounts) == 0
}

// MethodFor is the holding's cost method: the one the settings select, else
// the one its opening was carried forward under, else FIFO.
func (s Settings) MethodFor(cfg book.Config, k Key) inventory.Method {
	if s.Method != "" && s.Covers(k) {
		return s.Method
	}
	for _, o := range cfg.OpeningInventory {
		if o.Account == k.Account && o.Unit == k.Unit {
			return inventory.EffectiveMethod(inventory.Method(o.Method))
		}
	}
	return inventory.FIFO
}
