package overlay

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"

	"cel.dev/cel-go/cel"
	"github.com/irisbooks/iris/accounting/autocomplete"
	"github.com/irisbooks/iris/accounting/holdings"
	"github.com/irisbooks/iris/book"
	"gopkg.in/yaml.v3"
)

// InventoryPolicy is a deliberately narrow exported policy contract. Package
// dependencies share its checked result, never another package's CEL helpers.
type InventoryPolicy struct {
	ID, Owner string
	// Description is the policy's own account of how it allocates cost, by language.
	Description map[string]string
	when, input cel.Program
}

func loadInventoryPolicies(fsys fs.FS, dir string, o *Overlay) error {
	files, err := fs.Glob(fsys, path.Join(dir, "inventory", "*.yaml"))
	if err != nil {
		return err
	}
	sort.Strings(files)
	if len(files) > 16 {
		return fmt.Errorf("at most 16 inventory policies per package")
	}
	for _, file := range files {
		if o.RequiresBindings < 6 {
			return fmt.Errorf("inventory policies require bindings 6")
		}
		raw, err := fs.ReadFile(fsys, file)
		if err != nil {
			return err
		}
		if len(raw) > 64<<10 {
			return fmt.Errorf("inventory policy exceeds 64 KiB")
		}
		var spec struct {
			ID          string            `yaml:"id"`
			When        string            `yaml:"when"`
			With        string            `yaml:"with"`
			Description map[string]string `yaml:"description"`
		}
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		dec.KnownFields(true)
		if err := dec.Decode(&spec); err != nil {
			return err
		}
		if err := dec.Decode(new(any)); err != io.EOF {
			return fmt.Errorf("inventory policy must contain one YAML document")
		}
		if !idRe.MatchString(spec.ID) || spec.When == "" || spec.With == "" {
			return fmt.Errorf("inventory policy requires id, when and with")
		}
		if len(spec.Description) > 0 && o.RequiresBindings < wordingBindings {
			return fmt.Errorf("an inventory policy description requires bindings %d", wordingBindings)
		}
		if err := checkWording("inventory policy description", spec.Description, 240); err != nil {
			return err
		}
		for _, expr := range []string{spec.When, spec.With} {
			if err := bookExprChecker("published")(expr); err != nil {
				return err
			}
		}
		env, err := o.env.Extend(cel.Variable("book", mapT))
		if err != nil {
			return err
		}
		when, err := compileBoolWithHelpers(env, spec.When, o.functionExprs)
		if err != nil {
			return err
		}
		_, input, err := compileWithHelpers(env, spec.With, o.functionExprs)
		if err != nil {
			return err
		}
		for _, old := range o.InventoryPolicies {
			if old.ID == o.ID+"."+spec.ID {
				return fmt.Errorf("duplicate inventory policy %s", spec.ID)
			}
		}
		o.InventoryPolicies = append(o.InventoryPolicies, &InventoryPolicy{ID: o.ID + "." + spec.ID, Owner: o.ID, Description: spec.Description, when: when, input: input})
	}
	return nil
}

func decodeInventoryPolicy(id string, provider *Overlay, params map[string]any, cfg book.Config, src Source) (holdings.Policy, error) {
	if err := checkWorkflowValue(params, ""); err != nil {
		return holdings.Policy{}, err
	}
	raw, err := yaml.Marshal(params)
	if err != nil {
		return holdings.Policy{}, err
	}
	var p holdings.Policy
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil {
		return p, err
	}
	p.ID, p.Source = id, provider.Pin()
	p.Continues = continuedOpenings(cfg, provider, id, src)
	return p, p.Validate(cfg)
}

// continuedOpenings lists the Book's opening labels that another release of
// the provider wrote for this policy. Releases keep an earlier release's
// results (the overlays repository's release rule; see continuity.go), so
// that carried state continues under the current pin.
// The label must name a release the Book retains that declares this policy:
// an invented or discarded version is still refused.
func continuedOpenings(cfg book.Config, provider *Overlay, id string, src Source) []string {
	var out []string
	seen := map[string]bool{"": true, provider.Pin() + "#" + id: true}
	for _, opening := range cfg.OpeningInventory {
		label := opening.AllocationPolicy
		if seen[label] {
			continue
		}
		seen[label] = true
		pin, policy, ok := holdings.SplitLabel(label)
		if pkg, _ := ParsePin(pin); !ok || policy != id || pkg != provider.ID {
			continue
		}
		if release, err := Pinned(pin, src); err == nil && release.declaresInventoryPolicy(id) {
			out = append(out, label)
		}
	}
	return out
}

func (o *Overlay) declaresInventoryPolicy(id string) bool {
	for _, p := range o.InventoryPolicies {
		if p.ID == id {
			return true
		}
	}
	return false
}

func (o *Overlay) policyPackage(owner string) *Overlay {
	for _, part := range o.Members() {
		if part.ID == owner {
			return part
		}
	}
	return nil
}

func (o *Overlay) inventoryPolicy(cfg book.Config, id, consumer string, recorded map[string]map[string]any, budget *executionBudget) (holdings.Policy, map[string]any, error) {
	definition, provider, err := o.policyDefinition(id, consumer, recorded)
	if err != nil {
		return holdings.Policy{}, nil, err
	}
	if recorded != nil {
		snapshot, ok := recorded[id]
		if !ok || snapshot["source"] != provider.Pin() {
			return holdings.Policy{}, nil, fmt.Errorf("recorded inventory policy %s is missing or differs from its exact provider", id)
		}
		params, ok := snapshot["params"].(map[string]any)
		if !ok {
			return holdings.Policy{}, nil, fmt.Errorf("invalid recorded inventory policy %s", id)
		}
		if err := budget.input(params); err != nil {
			return holdings.Policy{}, nil, err
		}
		p, err := decodeInventoryPolicy(id, provider, params, cfg, o.source)
		return p, snapshot, err
	}
	act := map[string]any{"book": bindBook(cfg)}
	active, err := budget.bool(definition.when, act)
	if err != nil {
		return holdings.Policy{}, nil, err
	}
	if !active {
		return holdings.Policy{}, nil, fmt.Errorf("inventory policy %s is not configured", id)
	}
	value, err := budget.eval(definition.input, act)
	if err != nil {
		return holdings.Policy{}, nil, err
	}
	native, err := limitedNative(value)
	if err != nil {
		return holdings.Policy{}, nil, err
	}
	params, ok := native.(map[string]any)
	if !ok {
		return holdings.Policy{}, nil, fmt.Errorf("inventory policy with must return a map")
	}
	if err := checkWorkflowValue(params, ""); err != nil {
		return holdings.Policy{}, nil, err
	}
	p, err := decodeInventoryPolicy(id, provider, params, cfg, o.source)
	return p, map[string]any{"source": provider.Pin(), "params": params}, err
}

// policyDefinition finds the definition of a qualified inventory policy and the
// exact package that provides it, which a consumer must require by version.
// recorded holds the policies a saved result used, keyed by id (nil if none).
func (o *Overlay) policyDefinition(id, consumer string, recorded map[string]map[string]any) (*InventoryPolicy, *Overlay, error) {
	owner, _, ok := strings.Cut(id, ".")
	if !ok {
		return nil, nil, fmt.Errorf("inventory policy must be qualified")
	}
	provider := o.policyPackage(owner)
	consumerPackage := o.policyPackage(consumer)
	if consumerPackage == nil {
		return nil, nil, fmt.Errorf("inventory policy consumer %s is unavailable", consumer)
	}
	if owner != consumer {
		versions := consumerPackage.RequiresOverlays[owner]
		if len(versions) == 0 {
			return nil, nil, fmt.Errorf("%s must require %s to consume its policy", consumer, owner)
		}
		// A recorded result replays with the exact provider that produced it.
		// Otherwise the selected provider serves every consumer, so one Book
		// year labels a position with one release whichever package asks.
		pin := ""
		if snapshot, ok := recorded[id]; ok {
			pin, _ = snapshot["source"].(string)
		} else if provider == nil {
			pin = owner + "@" + minimumVersion(versions)
		}
		if pin != "" && (provider == nil || provider.Pin() != pin) {
			var err error
			provider, err = Pinned(pin, o.source)
			if err != nil {
				return nil, nil, err
			}
		}
		if provider != nil && !Supports(versions, provider.Version) {
			return nil, nil, fmt.Errorf("%s requires %s %s or later to consume its policy", consumer, owner, minimumVersion(versions))
		}
	}
	if provider == nil {
		return nil, nil, fmt.Errorf("inventory policy provider %s unavailable", owner)
	}
	var definition *InventoryPolicy
	for _, p := range provider.InventoryPolicies {
		if p.ID == id {
			definition = p
		}
	}
	if definition == nil {
		return nil, nil, fmt.Errorf("unknown inventory policy %s", id)
	}
	return definition, provider, nil
}

// InventoryOpenings supplies independently replayable policy basis alongside
// native carrying openings. The caller publishes them with the normal rollover.
func (o *Overlay) InventoryOpenings(cfg book.Config, journals []book.Journal) ([]book.InventoryOpening, error) {
	if o == nil || len(o.InventoryPolicies) == 0 {
		return nil, nil
	}
	checks := NewValidation(o, cfg, nil)
	budget := checks.budget
	if checks.Err() != nil {
		return nil, checks.Err()
	}
	if len(journals) > validationCollectionLimit {
		return nil, budget.fail("rollover journal collection input")
	}
	lines := 0
	for _, journal := range journals {
		lines += len(journal.Lines)
		if lines > validationCollectionLimit || !checks.journalInput(journal) {
			return nil, budget.fail("rollover ledger input")
		}
	}
	var out []book.InventoryOpening
	seen := map[string]bool{}
	from, to := book.FiscalYearRange(cfg.FiscalYear, cfg.FiscalStartMonth)
	to = to.AddDate(0, 0, -1)
	for _, definition := range o.InventoryPolicies {
		active, err := budget.bool(definition.when, map[string]any{"book": bindBook(cfg)})
		if err != nil {
			return nil, err
		}
		if !active {
			continue
		}
		// Rollover enters the same bounded native replay boundary as recipes
		// and completions; direct host invocation cannot bypass source limits.
		if err := nativeLedger(completionLedger(autocomplete.Input{Config: cfg, Journals: journals}, budget), "inventory_basis_v1"); err != nil {
			return nil, err
		}
		p, _, err := o.inventoryPolicy(cfg, definition.ID, definition.Owner, nil, budget)
		if err != nil {
			return nil, err
		}
		result, err := holdings.Calculate(cfg, journals, p, from, to)
		if err != nil {
			return nil, err
		}
		for _, account := range p.Accounts {
			for _, unit := range p.Commodities {
				key := account + "\x00" + unit
				if seen[key] {
					return nil, fmt.Errorf("inventory policies overlap at %s/%s", account, unit)
				}
				seen[key] = true
			}
		}
		out = append(out, result.Openings...)
	}
	return out, nil
}
