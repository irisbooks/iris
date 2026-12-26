package overlay

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"slices"
	"sort"
	"strings"

	"cel.dev/cel-go/cel"
	"github.com/irisbooks/iris/accounting/autocomplete"
	"github.com/irisbooks/iris/book"
	"gopkg.in/yaml.v3"
)

// Completion chooses a checked native journal primitive. Unlike concern-field
// derivations, its output is one coordinated, balanced journal proposal.
type Completion struct {
	ID          string
	Call        string
	When        string
	Layer       string
	Owner       string
	Name        map[string]string
	Description map[string]string
	Params      []RecipeParam
	when        cel.Program
	input       cel.Program
	// fallback is the common completion a specialist of the same ID stands
	// in front of. It still applies to an entry the specialist's when
	// leaves alone, so selecting a specialist never removes a completion.
	fallback *Completion
}

type completionSpec struct {
	ID          string            `yaml:"id"`
	Call        string            `yaml:"call"`
	When        string            `yaml:"when"`
	With        string            `yaml:"with"`
	Params      []recipeParamSpec `yaml:"params"`
	Name        map[string]string `yaml:"name"`
	Description map[string]string `yaml:"description"`
}

// Why AutocompleteJournal proposes nothing. Hosts match them to explain it in
// the person's language.
var (
	ErrNoCompletion           = errors.New("no applicable journal completion")
	ErrConflictingCompletions = errors.New("conflicting journal completions")
)

// ConflictingCompletionsError carries every distinct proposal, so a host can set
// them side by side and let a person choose one. Nothing picks one silently.
type ConflictingCompletionsError struct{ Choices []JournalCompletion }

func (e ConflictingCompletionsError) Error() string {
	ids := make([]string, len(e.Choices))
	for i, choice := range e.Choices {
		ids[i] = choice.ID
	}
	return fmt.Sprintf("%v %s", ErrConflictingCompletions, strings.Join(ids, " and "))
}

func (e ConflictingCompletionsError) Unwrap() error { return ErrConflictingCompletions }

// CompletedJournalError is a rule the completed journal breaks. Issue carries
// the rule's own message in each language it declares.
type CompletedJournalError struct{ Issue book.Issue }

func (e CompletedJournalError) Error() string { return "completed journal: " + e.Issue.Message }

type JournalCompletion struct {
	Result      autocomplete.Result
	ID          string
	Source      string
	Primitive   string
	Params      map[string]any
	Preparation JournalPreparation
	// Name and Description are the completion's own short name and account of
	// what it calculates, by language. SourceName names a book's own layer.
	Name, Description, SourceName map[string]string
	// Policy is the inventory policy an inventory-policy completion applied, and
	// PolicyDescription what that policy says it does.
	Policy            string
	PolicyDescription map[string]string
}

func loadCompletions(fsys fs.FS, dir string, env *cel.Env, o *Overlay, layer string) error {
	files, err := fs.Glob(fsys, dir+"/completions/*.yaml")
	if err != nil {
		return err
	}
	sort.Strings(files)
	for _, file := range files {
		raw, err := fs.ReadFile(fsys, file)
		if err != nil {
			return err
		}
		var spec completionSpec
		decoder := yaml.NewDecoder(bytes.NewReader(raw))
		decoder.KnownFields(true)
		if err := decoder.Decode(&spec); err != nil {
			return err
		}
		if spec.ID == "" || spec.Description["en"] == "" || spec.When == "" || spec.Call != "balance" && spec.Call != "inventory" && spec.Call != "postings" && spec.Call != "inventory-policy" {
			return fmt.Errorf("%s: completion requires id, English description, when and a supported call (balance, inventory, postings or inventory-policy)", file)
		}
		if (spec.Call == "postings" || spec.Call == "inventory-policy") && o.RequiresBindings < 6 {
			return fmt.Errorf("%s requires bindings 6", spec.Call)
		}
		if len(spec.Name) > 0 && layer != "book" && o.RequiresBindings < wordingBindings {
			return fmt.Errorf("%s: a completion name requires bindings %d", file, wordingBindings)
		}
		if err := checkWording(file+": name", spec.Name, 60); err != nil {
			return err
		}
		if spec.With == "" {
			spec.With = "{}"
		}
		h, err := targetEnv(env, TargetJournal)
		if err != nil {
			return err
		}
		completionEnv, err := h.env.Extend(cel.Variable("journals", cel.DynType))
		if err != nil {
			return err
		}
		ce, params, err := parameterEnv(completionEnv, spec.Params)
		if err != nil {
			return err
		}
		compiler := o.compiler(layer)
		when, err := compiler.boolean(ce, spec.When)
		if err != nil {
			return err
		}
		_, input, err := compiler.program(ce, spec.With)
		if err != nil {
			return err
		}
		c := &Completion{ID: spec.ID, Call: spec.Call, When: spec.When, Name: spec.Name, Description: spec.Description, Params: params, Layer: layer, Owner: o.ID, when: when, input: input}
		if layer == "book" {
			c.Owner = "book"
		}
		replaced := false
		for i, old := range o.Completions {
			if old.ID != c.ID {
				continue
			}
			if old.Layer == layer {
				return fmt.Errorf("duplicate completion %s", c.ID)
			}
			c.Owner = old.Owner
			o.Completions[i] = c
			replaced = true
			break
		}
		if !replaced {
			o.Completions = append(o.Completions, c)
		}
	}
	return nil
}

// completionOverlays includes only explicitly enabled Book packages.
func (o *Overlay) completionOverlays() []*Overlay {
	if o == nil {
		return nil
	}
	return []*Overlay{o}
}

func (o *Overlay) completionSource(c *Completion) string {
	if c.Layer == "book" {
		return "book:" + o.BookSHA
	}
	for _, p := range o.Members() {
		if p.ID == c.Owner {
			return p.Pin()
		}
	}
	return o.Pin()
}

// commonDisposal reports the common package's own inventory calculation. A book's
// definition in its place is that book's explicit choice, so it never yields.
func (c *Completion) commonDisposal() bool {
	return c.Call == "inventory" && c.Layer != "book" && commonCompletionOwner(c.Owner)
}

// AutocompleteJournal evaluates independent proposals against the same input.
// Different proposals conflict, and the error carries each distinct one: rules
// cannot silently overwrite one another. Only the common disposal calculation
// yields, to an inventory policy that takes the entry. A rule that leaves the entry as it is
// proposes nothing, so it conflicts with nothing.
// An explicitly selected/book-local completion replaces a built-in with the
// same id. Arithmetic and journal checks remain in the native primitives.
func (o *Overlay) AutocompleteJournal(in autocomplete.Input) (JournalCompletion, error) {
	// The proposal has no lifecycle input, so a draft and a posted entry complete
	// the same way. What a host may write is up to posting permissions and seals.
	in.Journal.Status = book.StatusDraft
	checks := NewValidation(o, in.Config, nil)
	work, err := checks.completionInput(in)
	if err != nil {
		return JournalCompletion{}, err
	}
	preparation, err := o.prepareJournal(in, checks)
	if err != nil {
		return JournalCompletion{}, err
	}
	in.Journal = preparation.Journal
	type candidate struct {
		c      *Completion
		source string
	}
	candidates := []candidate{}
	seen := map[string]bool{}
	for _, p := range o.completionOverlays() {
		for _, c := range p.Completions {
			if !seen[c.ID] {
				candidates = append(candidates, candidate{c, p.completionSource(c)})
				seen[c.ID] = true
			}
		}
	}
	var out, unchanged JournalCompletion
	var found []JournalCompletion
	boundBook, boundJournal := checks.book, bindJournal(in.Journal)
	policyApplies, disposalDeferred := false, false
	for i := 0; i < len(candidates); i++ {
		item := candidates[i]
		if err := checks.budget.charge(1); err != nil {
			return out, err
		}
		c := item.c
		// The common disposal calculation is the general case of an inventory
		// policy. It waits for the others and leaves the entry to a policy that
		// takes it, so a book can use both, each on its own holdings.
		if c.commonDisposal() {
			if policyApplies {
				continue
			}
			if !disposalDeferred {
				disposalDeferred = true
				candidates = append(candidates, item)
				continue
			}
		}
		params, err := configuredParams(in.Config, c.Owner, "completions", c.ID, c.Params)
		if err != nil {
			return out, err
		}
		if err := checks.budget.input(params); err != nil {
			return out, err
		}
		act := map[string]any{"book": boundBook, "journal": boundJournal, "params": params, "journals": completionLedger(in, checks.budget)}
		match, err := checks.budget.bool(c.when, act)
		if err != nil {
			return out, fmt.Errorf("completion %s: %w", c.ID, err)
		}
		if !match {
			if c.fallback != nil {
				candidates = append(candidates, candidate{c.fallback, o.completionSource(c.fallback)})
			}
			continue
		}
		policyApplies = policyApplies || c.Call == "inventory-policy"
		value, err := checks.budget.eval(c.input, act)
		if err != nil {
			return out, fmt.Errorf("completion %s: %w", c.ID, err)
		}
		inputValue, err := limitedNative(value)
		if err != nil {
			return out, fmt.Errorf("completion %s: %w", c.ID, err)
		}
		inputs, ok := inputValue.(map[string]any)
		if !ok {
			return out, fmt.Errorf("completion %s: with must return a parameter map", c.ID)
		}
		if err := checkWorkflowValue(inputs, ""); err != nil {
			return out, fmt.Errorf("completion %s: %w", c.ID, err)
		}
		if err := checks.budget.charge(work); err != nil {
			return out, err
		}
		callInput := in
		var policy string
		var policyDescription map[string]string
		if c.Call == "postings" && c.Layer != "book" && o.RequiresBindings < wordingBindings && postingReasons(inputs) {
			return out, fmt.Errorf("completion %s: posting reasons require bindings %d", c.ID, wordingBindings)
		}
		if c.Call == "inventory-policy" {
			if err := nativeLedger(completionLedger(in, checks.budget), "inventory_basis_v1"); err != nil {
				return out, err
			}
			id, ok := inputs["policy"].(string)
			if !ok || len(inputs) != 2 {
				return out, fmt.Errorf("inventory-policy completion requires policy and gain_account")
			}
			p, _, err := o.inventoryPolicy(in.Config, id, c.Owner, nil, checks.budget)
			if err != nil {
				return out, err
			}
			callInput.InventoryPolicy = &p
			if definition, _, err := o.policyDefinition(id, c.Owner, nil); err == nil {
				policy, policyDescription = id, definition.Description
			}
		}
		result, err := autocomplete.Call(c.Call, callInput, inputs)
		if err != nil {
			return out, fmt.Errorf("completion %s: %w", c.ID, err)
		}
		done := JournalCompletion{Result: result, ID: c.ID, Source: item.source, Primitive: c.Call, Params: inputs, Preparation: preparation,
			Name: c.Name, Description: c.Description, Policy: policy, PolicyDescription: policyDescription}
		if c.Layer == "book" {
			done.SourceName = o.BookName
		}
		if reflect.DeepEqual(result.Journal.Lines, in.Journal.Lines) {
			if unchanged.ID == "" {
				unchanged = done
			}
			continue
		}
		if slices.ContainsFunc(found, func(f JournalCompletion) bool { return reflect.DeepEqual(f.Result.Journal.Lines, result.Journal.Lines) }) {
			continue
		}
		found = append(found, done)
	}
	if len(found) == 0 && unchanged.ID != "" {
		found = append(found, unchanged)
	}
	if len(found) == 0 {
		return out, ErrNoCompletion
	}
	for _, choice := range found {
		for _, issue := range checks.ValidateJournal(choice.Result.Journal, in.Journal.FilePath) {
			if issue.Severity == "error" {
				return out, CompletedJournalError{issue}
			}
		}
	}
	if len(found) > 1 {
		return found[0], ConflictingCompletionsError{found}
	}
	return found[0], nil
}

// postingReasons reports whether a postings proposal explains any of its figures.
func postingReasons(inputs map[string]any) bool {
	for _, key := range []string{"amounts", "append"} {
		list, _ := inputs[key].([]any)
		for _, item := range list {
			if entry, ok := item.(map[string]any); ok && entry["reason"] != nil {
				return true
			}
		}
	}
	return false
}

// CompletionMetadata is discovery for the same selected and implicit providers.
func (o *Overlay) CompletionMetadata() []map[string]any {
	items := []map[string]any{}
	seen := map[string]bool{}
	parts := o.completionOverlays()
	for _, p := range parts {
		for _, c := range p.Completions {
			if !seen[c.ID] {
				params := []map[string]any{}
				for _, param := range c.Params {
					params = append(params, map[string]any{"name": param.Name, "type": param.Type, "doc": param.Doc, "required": param.Required, "default": param.Default, "schema": ParamSchema(param)})
				}
				items = append(items, map[string]any{"id": c.ID, "call": c.Call, "when": c.When, "name": c.Name, "description": c.Description, "layer": c.Layer, "owner": c.Owner, "params": params, "overlay": p.completionSource(c), "implicit": p != o})
				seen[c.ID] = true
			}
		}
	}
	return items
}
