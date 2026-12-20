package overlay

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/irisbooks/iris/book"
)

// Members returns the independent published packages in deterministic order.
// Each package's CEL helpers remain private to its compiled environment.
func (o *Overlay) Members() []*Overlay {
	if len(o.components) != 0 {
		return o.components
	}
	return []*Overlay{o}
}

// Supports reports whether version satisfies a requires_overlays entry. The
// lowest listed version is the minimum: a later release of a package never
// changes a result an earlier release produced, so it satisfies too.
func Supports(required []string, version string) bool {
	return len(required) != 0 && version != "" && CompareVersions(version, minimumVersion(required)) >= 0
}

func minimumVersion(versions []string) string {
	least := ""
	for _, v := range versions {
		if least == "" || CompareVersions(v, least) < 0 {
			least = v
		}
	}
	return least
}

func (o *Overlay) Pins() []string {
	pins := make([]string, 0, len(o.Members()))
	for _, part := range o.Members() {
		pins = append(pins, part.ID+"@"+part.Version)
	}
	sort.Strings(pins)
	return pins
}

func configIssue(err error) book.Issue {
	return book.NewIssue("error", book.FileBook, book.MsgOverlayConfigInvalid, map[string]any{"err": err.Error()})
}

// pinError names the pin that failed to load, so a caller can say which
// package needs a newer iris.
type pinError struct {
	pin string
	err error
}

func (e *pinError) Error() string { return fmt.Sprintf("overlay %s: %v", e.pin, e.err) }
func (e *pinError) Unwrap() error { return e.err }

// NewerThanCarried lists the pins a newer iris would be needed for: what a
// Book set up by a newer iris names. That is a version newer than any this
// iris carries or its package index lists, or a listed version that needs
// newer bindings. A listed, compatible version is only a download away
// (iris overlay install), so it is not listed here.
func NewerThanCarried(pins []string) []string {
	newest := map[string]string{}
	for _, carried := range EmbeddedPins() {
		id, version := ParsePin(carried)
		newest[id] = version // EmbeddedPins sorts each id's versions ascending
	}
	tooNew := map[string]bool{}
	if index, err := EmbeddedCatalog(); err == nil {
		for _, e := range index.Packages {
			id, version := ParsePin(e.Pin)
			if top, ok := newest[id]; !ok || CompareVersions(version, top) > 0 {
				newest[id] = version
			}
			tooNew[e.Pin] = e.RequiresBindings > BindingsVersion
		}
	}
	var out []string
	for _, pin := range pins {
		id, version := ParsePin(pin)
		if top, ok := newest[id]; tooNew[pin] || ok && CompareVersions(version, top) > 0 {
			out = append(out, pin)
		}
	}
	return out
}

// needsNewerIris says which pins stopped resolution because this iris is too
// old for them, or nil when that isn't why it failed.
func needsNewerIris(pins []string, err error) []string {
	var failed *pinError
	if !errors.As(err, &failed) {
		return nil
	}
	if errors.Is(err, ErrNeedsNewerEngine) {
		return []string{failed.pin}
	}
	if errors.Is(err, ErrPinUnavailable) {
		return NewerThanCarried(pins)
	}
	return nil
}

func resolveSet(cfg book.Config, src Source) (*Overlay, error) {
	if cfg.Overlay != "" {
		return nil, fmt.Errorf("use overlay or overlays, not both")
	}
	if len(cfg.Overlays) == 0 {
		return nil, nil
	}
	if len(cfg.Overlays) > 16 {
		return nil, fmt.Errorf("at most 16 published overlays may be pinned")
	}
	seen := map[string]bool{}
	parts := make([]*Overlay, 0, len(cfg.Overlays))
	for _, pin := range cfg.Overlays {
		id, _ := ParsePin(pin)
		if !ValidPin(pin) {
			return nil, fmt.Errorf("invalid exact overlay pin %q", pin)
		}
		if seen[id] {
			return nil, fmt.Errorf("duplicate overlay id %s", id)
		}
		seen[id] = true
		part, err := Pinned(pin, src)
		if err != nil {
			return nil, &pinError{pin: pin, err: err}
		}
		if part.Region != "" && !strings.EqualFold(part.Region, cfg.Region) {
			return nil, fmt.Errorf("overlay %s requires region %s, book is %s", pin, part.Region, cfg.Region)
		}
		// Older region packages have no region metadata; their IDs are region codes.
		if _, err := book.LookupRegion(strings.ToUpper(part.ID)); err == nil && part.Region == "" && !strings.EqualFold(part.ID, cfg.Region) {
			return nil, fmt.Errorf("regional overlay %s is incompatible with region %s", pin, cfg.Region)
		}
		parts = append(parts, part)
	}
	return Compose(cfg.Region, parts, src)
}

// Compose joins independently compiled packages. A specialist completion
// stands in front of the common completion of the same ID, which still
// applies where the specialist's when does not; other published collisions
// are errors.
// Dependencies name a minimum version among the selected packages, without
// hidden fetches.
func Compose(region string, parts []*Overlay, src Source) (*Overlay, error) {
	if len(parts) == 0 {
		return nil, fmt.Errorf("no published overlays")
	}
	parts = append([]*Overlay(nil), parts...)
	sort.Slice(parts, func(i, j int) bool { return parts[i].ID < parts[j].ID })
	byID := map[string]*Overlay{}
	primary := parts[0]
	for _, p := range parts {
		if byID[p.ID] != nil {
			return nil, fmt.Errorf("duplicate overlay id %s", p.ID)
		}
		byID[p.ID] = p
		if strings.EqualFold(p.ID, region) {
			primary = p
		}
	}
	for _, p := range parts {
		for id, versions := range p.RequiresOverlays {
			dep := byID[id]
			if dep == nil {
				return nil, fmt.Errorf("%s requires pinned overlay %s", p.Pin(), id)
			}
			if !Supports(versions, dep.Version) {
				return nil, fmt.Errorf("%s requires %s %s or later, the Book selects %s", p.Pin(), id, minimumVersion(versions), dep.Pin())
			}
		}
	}
	// Check cycles independently of package enumeration order, before any execution.
	visiting, visited := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(id string) error {
		if visiting[id] {
			return fmt.Errorf("overlay dependency cycle at %s", id)
		}
		if visited[id] {
			return nil
		}
		visiting[id] = true
		deps := make([]string, 0, len(byID[id].RequiresOverlays))
		for dep := range byID[id].RequiresOverlays {
			deps = append(deps, dep)
		}
		sort.Strings(deps)
		for _, dep := range deps {
			if err := visit(dep); err != nil {
				return err
			}
		}
		visiting[id], visited[id] = false, true
		return nil
	}
	for _, p := range parts {
		if err := visit(p.ID); err != nil {
			return nil, err
		}
	}
	out := *primary
	out.source, out.components = src, parts
	out.Rules, out.Recipes, out.Derivations, out.Fields, out.Guides = nil, nil, nil, nil, nil
	out.Completions = nil
	out.Tasks = nil
	out.Points = nil
	out.InventoryPolicies = nil
	out.Fixes = nil // Each member keeps its own; Members() reaches them.
	seen := map[string]bool{}
	completionIndex := map[string]int{}
	add := func(kind, id string) error {
		key := kind + ":" + id
		if seen[key] {
			return fmt.Errorf("published %s collision: %s", kind, id)
		}
		seen[key] = true
		return nil
	}
	for _, p := range parts {
		if p.RequiresBindings > out.RequiresBindings {
			out.RequiresBindings = p.RequiresBindings
		}
		out.Points = append(out.Points, p.Points...)
		for _, policy := range p.InventoryPolicies {
			if err := add("inventory policy", policy.ID); err != nil {
				return nil, err
			}
			out.InventoryPolicies = append(out.InventoryPolicies, policy)
		}
		for _, task := range p.Tasks {
			if err := add("task", task.ID); err != nil {
				return nil, err
			}
			out.Tasks = append(out.Tasks, task)
		}
		for _, r := range p.Rules {
			if err := add("rule", r.ID); err != nil {
				return nil, err
			}
			out.Rules = append(out.Rules, r)
		}
		for _, r := range p.Recipes {
			if err := add("recipe", r.ID); err != nil {
				return nil, err
			}
			out.Recipes = append(out.Recipes, r)
		}
		for _, d := range p.Derivations {
			if err := add("derivation", d.ID); err != nil {
				return nil, err
			}
			out.Derivations = append(out.Derivations, d)
		}
		for _, c := range p.Completions {
			if index, ok := completionIndex[c.ID]; ok {
				old := out.Completions[index]
				// Copy before linking: the members are shared with other sets.
				if commonCompletionOwner(old.Owner) && !commonCompletionOwner(c.Owner) {
					specialist := *c
					specialist.fallback = old
					out.Completions[index] = &specialist
					continue
				}
				if commonCompletionOwner(c.Owner) && !commonCompletionOwner(old.Owner) {
					specialist := *old
					specialist.fallback = c
					out.Completions[index] = &specialist
					continue
				}
				return nil, fmt.Errorf("published completion collision: %s", c.ID)
			}
			completionIndex[c.ID] = len(out.Completions)
			out.Completions = append(out.Completions, c)
		}
		for _, f := range p.Fields {
			if err := add("field", f.Path); err != nil {
				return nil, err
			}
			out.Fields = append(out.Fields, f)
		}
		for _, g := range p.Guides {
			if err := add("guide", g.ID); err != nil {
				return nil, err
			}
			out.Guides = append(out.Guides, g)
		}
	}
	if _, err := out.PreparationPlan(); err != nil {
		return nil, err
	}
	return &out, nil
}

// The function-level common packages retain the specialist override contract
// for their function. Two baseline providers still collide.
func commonCompletionOwner(id string) bool {
	return id == "journal-balance" || id == "inventory-disposal"
}
