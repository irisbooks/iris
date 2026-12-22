package overlay

import (
	"fmt"
	"reflect"

	"github.com/irisbooks/iris/accounting/autocomplete"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookedit"
	"github.com/irisbooks/iris/book/bookmsg"
	"github.com/irisbooks/iris/jsonx"
)

// Validation shares one host budget across a fixed Book's candidate checks.
// It never prepares records. A session owns its copied config and must not be
// used concurrently; create another session for a different snapshot/request.
type Validation struct {
	o        *Overlay
	replay   *Overlay
	cfg      book.Config
	book     map[string]any
	budget   *executionBudget
	reported bool
}

func NewValidation(o *Overlay, cfg book.Config, source Source) *Validation {
	v := &Validation{o: o, cfg: cfg, budget: newExecutionBudget()}
	if source == nil && o != nil {
		source = o.source
	}
	if source != nil {
		source = &validationSource{base: source, budget: v.budget, cache: map[string]validationSourceResult{}}
	}
	v.replay = &Overlay{ID: "inactive", Version: "0", source: source}
	if o != nil {
		v.replay = withSource(o, source)
	}
	if v.budget.config(cfg) == nil {
		if cfg.Overlays != nil {
			v.cfg.Overlays = append([]string{}, cfg.Overlays...)
		}
		if cfg.Extra != nil {
			v.cfg.Extra = cloneValidationInput(reflect.ValueOf(cfg.Extra)).Interface().(map[string]any)
		}
		v.book = bindBook(v.cfg)
	}
	return v
}

func (v *Validation) Err() error { return v.budget.err }

type validationSourceResult struct {
	o   *Overlay
	err error
}

type validationSource struct {
	base   Source
	budget *executionBudget
	cache  map[string]validationSourceResult
}

func (s *validationSource) Lookup(pin string) (*Overlay, error) {
	if found, ok := s.cache[pin]; ok {
		return found.o, found.err
	}
	if len(s.cache) >= 64 {
		return nil, s.budget.fail("historical source count exceeds 64")
	}
	o, err := s.base.Lookup(pin)
	if o != nil {
		o = withSource(o, s)
	}
	s.cache[pin] = validationSourceResult{o, err}
	return o, err
}

// PendingIssues also reports a constructor failure for an otherwise empty Book.
func (v *Validation) PendingIssues() []book.Issue {
	return v.incomplete(book.FileBook)
}

func (v *Validation) incomplete(path string) []book.Issue {
	if v.budget.err == nil || v.reported {
		return nil
	}
	v.reported = true
	return []book.Issue{book.NewIssue("error", path, bookmsg.OverlayChecksIncomplete, map[string]any{"err": v.budget.err.Error()})}
}

func (v *Validation) finish(issues []book.Issue, target Target, path string) []book.Issue {
	if v.budget.err == nil && v.o != nil {
		for index := range issues {
			issues[index] = v.o.ReferenceIssues([]book.Issue{issues[index]}, target)[0]
			if len(issues[index].References) > 0 {
				raw, _ := jsonx.Marshal(issues[index].References)
				v.budget.outputBytes += len(raw)
				if v.budget.outputBytes > validationOutputLimit {
					v.budget.fail("issue references/1 MiB output")
					issues = issues[:index]
					break
				}
			}
		}
	}
	return append(issues, v.incomplete(path)...)
}

func (v *Validation) journalInput(j book.Journal) bool {
	if v.budget.err != nil {
		return false
	}
	if len(j.Lines) > validationCollectionLimit || len(j.Tags) > validationCollectionLimit {
		v.budget.fail("journal collection input")
		return false
	}
	v.budget.inputBytes += len(j.Payee) + len(j.Body) + len(j.FilePath)
	for _, tag := range j.Tags {
		v.budget.inputBytes += len(tag)
	}
	for _, line := range j.Lines {
		v.budget.inputBytes += 128 + len(line.Account) + len(line.Memo) + len(line.Unit) + len(line.Lot)
		if err := v.budget.input(line.Extra); err != nil {
			return false
		}
	}
	if v.budget.inputBytes > validationInputLimit {
		v.budget.fail("512 MiB aggregate input")
	}
	return v.budget.err == nil
}

func (v *Validation) assetInput(asset book.Asset) bool {
	if v.budget.err != nil {
		return false
	}
	if len(asset.Schedule) > validationCollectionLimit {
		v.budget.fail("asset schedule input")
		return false
	}
	v.budget.inputBytes += len(asset.Name) + len(asset.FilePath) + len(asset.Body) + 128*len(asset.Schedule)
	v.budget.inputBytes += len(asset.AssetAccount) + len(asset.DepreciationExpenseAccount) + len(asset.AccumulatedDepreciationAccount) + len(asset.AcquisitionJournal)
	if v.budget.input(asset.Extra) != nil {
		return false
	}
	if asset.ScheduleSource != nil && v.budget.input(asset.ScheduleSource.Params) != nil {
		return false
	}
	return v.budget.err == nil
}

func (v *Validation) completionInput(in autocomplete.Input) (uint64, error) {
	if !v.journalInput(in.Journal) {
		return 0, v.Err()
	}
	if len(in.Journal.Lines) > PreparationLineLimit || len(in.Journals) > validationCollectionLimit || len(in.Chart.Accounts) > validationCollectionLimit || len(in.Config.OpeningInventory) > validationCollectionLimit {
		return 0, v.budget.fail("completion collection input")
	}
	items := len(in.Chart.Accounts) + len(in.Config.OpeningInventory)
	for _, account := range in.Chart.Accounts {
		v.budget.inputBytes += len(account.Path) + len(account.Code)
		if items > validationCollectionLimit || v.budget.inputBytes > validationInputLimit {
			return 0, v.budget.fail("completion chart input")
		}
	}
	for _, opening := range in.Config.OpeningInventory {
		items += len(opening.Lots)
		v.budget.inputBytes += len(opening.Account) + len(opening.Unit) + len(opening.Method)
		if items > validationCollectionLimit {
			return 0, v.budget.fail("completion opening input")
		}
		for _, lot := range opening.Lots {
			v.budget.inputBytes += 128 + len(lot.ID)
		}
	}
	for _, journal := range in.Journals {
		items += len(journal.Lines)
		if items > validationCollectionLimit || !v.journalInput(journal) {
			return 0, v.budget.fail("completion ledger input")
		}
	}
	if v.budget.inputBytes > validationInputLimit {
		return 0, v.budget.fail("completion input exceeds 512 MiB")
	}
	// Include normalisation, inventory grouping/sorting and per-line lot replay
	// before invoking a native proposal. Repeated candidates pay this work again.
	work := uint64(items+1) * uint64(len(in.Journal.Lines)+1) * 32
	return work, v.budget.err
}

func (v *Validation) ValidateJournal(j book.Journal, path string) []book.Issue {
	if !v.journalInput(j) {
		return v.incomplete(path)
	}
	var out []book.Issue
	if v.o != nil {
		bound := bindJournal(j)
		out = v.o.run(TargetJournal, map[string]any{"book": v.book, "journal": bound}, path, v.budget)
		for index, line := range bound["lines"].([]any) {
			if v.budget.err != nil {
				break
			}
			out = append(out, v.o.run(TargetLine, map[string]any{"book": v.book, "journal": bound, "line": line, "line_index": index}, path, v.budget)...)
		}
	}
	return v.finish(out, TargetJournal, path)
}

func (v *Validation) ReplayPreparedFields(j book.Journal, path string) []book.Issue {
	if !v.journalInput(j) {
		return v.incomplete(path)
	}
	var out []book.Issue
	for _, issue := range replayPreparedFields(v.replay.source, j, path, v.budget) {
		v.budget.addIssue(&out, issue)
	}
	for index, line := range j.Lines {
		var pins []string
		preparationSourcePins(line.Extra[bookedit.PreparationSourceField], &pins)
		for _, issue := range v.correctedResults(path, fmt.Sprintf("line %d prepared fields", index), pins...) {
			v.budget.addIssue(&out, issue)
		}
	}
	return v.finish(out, TargetJournal, path)
}

func (v *Validation) ValidateFiling(f book.Filing, path string, journals []book.Journal) []book.Issue {
	return v.validateFiling(f, path, RunContext{Journals: journals})
}

func (v *Validation) validateFiling(f book.Filing, path string, context RunContext) []book.Issue {
	if v.budget.input(f.Figures) != nil || v.budget.input(f.Source.Params) != nil {
		return v.incomplete(path)
	}
	if v.budget.input(map[string]any{"inventory_policies": f.Source.InventoryPolicies}) != nil {
		return v.incomplete(path)
	}
	context.Book, context.budget = v.cfg, v.budget
	var out []book.Issue
	for _, issue := range v.replay.validateFilingWithContext(f, path, context) {
		issue.Source = SourceOwner(f.Source.Overlay)
		v.budget.addIssue(&out, issue)
	}
	for _, issue := range v.correctedResults(path, "filing figures", recipeSourcePins(f.Source)...) {
		v.budget.addIssue(&out, issue)
	}
	return v.finish(out, TargetJournal, path)
}

func (v *Validation) ValidateAsset(asset book.Asset) []book.Issue {
	if !v.assetInput(asset) {
		return v.incomplete(asset.FilePath)
	}
	var out []book.Issue
	if v.o != nil {
		out = v.o.run(TargetAsset, map[string]any{"book": v.book, "asset": bindAsset(asset)}, asset.FilePath, v.budget)
	}
	if v.budget.err == nil {
		for _, issue := range v.replay.replayAssetWithBudget(v.cfg, asset, v.budget) {
			issue.Source = SourceOwner(asset.ScheduleSource.Overlay)
			v.budget.addIssue(&out, issue)
		}
	}
	if asset.ScheduleSource != nil {
		for _, issue := range v.correctedResults(asset.FilePath, "asset schedule", recipeSourcePins(*asset.ScheduleSource)...) {
			v.budget.addIssue(&out, issue)
		}
	}
	return v.finish(out, TargetAsset, asset.FilePath)
}

func (v *Validation) ValidateAssets(assets []book.Asset) []book.Issue {
	if v.budget.err != nil {
		return v.incomplete(book.DirAssets)
	}
	if len(assets) > validationCollectionLimit {
		v.budget.fail("asset collection input")
		return v.incomplete(book.DirAssets)
	}
	if v.o == nil {
		return nil
	}
	list := make([]any, len(assets))
	for index, asset := range assets {
		if !v.assetInput(asset) {
			return v.incomplete(book.DirAssets)
		}
		list[index] = bindAsset(asset)
	}
	var out []book.Issue
	for index, asset := range assets {
		if v.budget.err != nil {
			break
		}
		out = append(out, v.o.run(TargetAssets, map[string]any{"book": v.book, "assets": list, "asset": list[index]}, asset.FilePath, v.budget)...)
	}
	return v.finish(out, TargetAssets, book.DirAssets)
}

func (v *Validation) DeriveJournal(j book.Journal, path string) ([]Proposal, []book.Issue) {
	if !v.journalInput(j) {
		return nil, v.incomplete(path)
	}
	if v.o == nil {
		return nil, nil
	}
	var proposals []Proposal
	var issues []book.Issue
	bound := bindJournal(j)
	for index, line := range bound["lines"].([]any) {
		act := map[string]any{"book": v.book, "journal": bound, "line": line, "line_index": index}
		for _, derivation := range v.o.Derivations {
			if v.budget.charge(1) != nil {
				break
			}
			if derivation.Target != TargetLine || derivation.Point != "" || v.budget.err != nil {
				continue
			}
			proposal, issue := v.o.derive(derivation, act, path, index, v.budget)
			if issue != nil {
				v.budget.addIssue(&issues, *issue)
			}
			if proposal != nil && v.budget.err == nil {
				v.budget.addIssue(&issues, proposal.Issue)
				if v.budget.err == nil {
					proposals = append(proposals, *proposal)
				}
			}
		}
		if v.budget.err != nil {
			break
		}
	}
	// Proposal hints are carried by proposals, not duplicated in warnings.
	warnings := issues[:0]
	for _, issue := range issues {
		if issue.Severity != "hint" {
			warnings = append(warnings, issue)
		}
	}
	proposals, warnings = rejectConflictingProposals(proposals, warnings)
	warnings = v.finish(warnings, TargetJournal, path)
	if v.Err() != nil {
		proposals = nil
	}
	return proposals, warnings
}

func (v *Validation) DeriveAsset(asset book.Asset) ([]Proposal, []book.Issue) {
	if !v.assetInput(asset) {
		return nil, v.incomplete(asset.FilePath)
	}
	if v.o == nil {
		return nil, nil
	}
	var proposals []Proposal
	var issues []book.Issue
	bound := bindAsset(asset)
	for _, derivation := range v.o.Derivations {
		if v.budget.charge(1) != nil {
			break
		}
		if derivation.Target != TargetAsset || derivation.Point != "" || v.budget.err != nil {
			continue
		}
		proposal, issue := v.o.derive(derivation, map[string]any{"book": v.book, "asset": bound}, asset.FilePath, -1, v.budget)
		if issue != nil {
			v.budget.addIssue(&issues, *issue)
		}
		if proposal != nil && v.budget.err == nil {
			var metered []book.Issue
			v.budget.addIssue(&metered, proposal.Issue)
			if v.budget.err == nil {
				proposals = append(proposals, *proposal)
			}
		}
	}
	proposals, issues = rejectConflictingProposals(proposals, issues)
	issues = v.finish(issues, TargetAsset, asset.FilePath)
	if v.Err() != nil {
		proposals = nil
	}
	return proposals, issues
}

func cloneValidationInput(value reflect.Value) reflect.Value {
	switch value.Kind() {
	case reflect.Interface:
		if value.IsNil() {
			return value
		}
		out := reflect.New(value.Type()).Elem()
		out.Set(cloneValidationInput(value.Elem()))
		return out
	case reflect.Map:
		if value.IsNil() {
			return value
		}
		out := reflect.MakeMapWithSize(value.Type(), value.Len())
		iterator := value.MapRange()
		for iterator.Next() {
			out.SetMapIndex(iterator.Key(), cloneValidationInput(iterator.Value()))
		}
		return out
	case reflect.Slice:
		if value.IsNil() {
			return value
		}
		out := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
		for index := 0; index < value.Len(); index++ {
			out.Index(index).Set(cloneValidationInput(value.Index(index)))
		}
		return out
	default:
		return value
	}
}
