package overlay

import (
	"fmt"
	"sort"
	"strings"

	"github.com/irisbooks/iris/accounting/holdings"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

// Package releases add behavior and keep the results an earlier release
// produced: the overlays repository's release rule, which its CI checks and
// iris relies on without checking (TESTING.md, I12). Exact pins therefore
// matter only for replaying a saved result;
// carried state and dependencies follow the package ID. A release that does
// correct an earlier result declares it in `fixes`, and these checks point the
// Book at every result it holds from a corrected release.

// ValidateOpenings checks the carried inventory openings in book.yaml against
// the current selection. An allocation basis must continue under a selected
// release of the package policy that calculated it, because every basis
// calculation refuses it otherwise. An opening calculated by a release that
// the selected one corrects is reported for review.
func (v *Validation) ValidateOpenings() []book.Issue {
	var out []book.Issue
	add := func(issue book.Issue) { v.budget.addIssue(&out, issue) }
	var source Source
	if v.replay != nil {
		source = v.replay.source
	}
	for _, opening := range v.cfg.OpeningInventory {
		label := opening.AllocationPolicy
		if label == "" {
			continue
		}
		what := opening.Account + "/" + opening.Unit
		problem := func(severity, reason string) {
			add(book.NewIssue(severity, book.FileBook, bookmsg.OverlayOpeningNotContinued, map[string]any{"what": what, "label": label, "reason": reason}))
		}
		pin, policy, ok := holdings.SplitLabel(label)
		pkg, version := ParsePin(pin)
		if !ok || !ValidPin(pin) {
			problem("error", "it is not a <package>@<version>#<policy> label")
			continue
		}
		var provider *Overlay
		if v.o != nil {
			provider = v.o.policyPackage(pkg)
		}
		switch {
		case provider == nil:
			problem("warning", fmt.Sprintf("this Book does not select %s, so the carried allocation basis is unused", pkg))
			continue
		case !provider.declaresInventoryPolicy(policy):
			problem("error", fmt.Sprintf("the selected %s does not declare %s", provider.Pin(), policy))
			continue
		case provider.Version != version:
			if release, err := Pinned(pin, source); err != nil || !release.declaresInventoryPolicy(policy) {
				problem("error", fmt.Sprintf("%s is not a release this Book retains", pin))
				continue
			}
		}
		for _, f := range provider.correcting(version) {
			add(correctionIssue(bookmsg.OverlayOpeningCorrected, book.FileBook, what, pin, provider.Pin(), f))
		}
	}
	return out
}

// correctedResults reports results recorded under releases that the current
// selection corrects. pins are the recorded `<id>@<version>` provenances.
func (v *Validation) correctedResults(path, what string, pins ...string) []book.Issue {
	if v.o == nil {
		return nil
	}
	var out []book.Issue
	seen := map[string]bool{}
	for _, pin := range pins {
		if seen[pin] || !ValidPin(pin) {
			continue
		}
		seen[pin] = true
		pkg, version := ParsePin(pin)
		provider := v.o.policyPackage(pkg)
		if provider == nil {
			continue
		}
		for _, f := range provider.correcting(version) {
			v.budget.addIssue(&out, correctionIssue(bookmsg.OverlayResultCorrected, path, what, pin, provider.Pin(), f))
		}
	}
	return out
}

// recipeSourcePins lists the package pins a recipe-produced record depends on:
// the recipe's own package and each recorded inventory policy provider.
func recipeSourcePins(src book.RecipeSource) []string {
	pins := []string{src.Overlay}
	ids := make([]string, 0, len(src.InventoryPolicies))
	for id := range src.InventoryPolicies {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if pin, ok := src.InventoryPolicies[id]["source"].(string); ok {
			pins = append(pins, pin)
		}
	}
	return pins
}

// preparationSourcePins collects the package pins named in a line's recorded
// preparation_source tree (provider and owner packages).
func preparationSourcePins(node any, out *[]string) {
	m, ok := node.(map[string]any)
	if !ok {
		return
	}
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		switch value := m[key].(type) {
		case string:
			if key == "overlay" || key == "owner_overlay" {
				*out = append(*out, value)
			}
		case map[string]any:
			preparationSourcePins(value, out)
		}
	}
}

// correcting returns this release's fixes that correct results version made.
func (o *Overlay) correcting(version string) []Fix {
	if version == o.Version {
		return nil
	}
	var out []Fix
	for _, f := range o.Fixes {
		if f.Corrects(version) {
			out = append(out, f)
		}
	}
	return out
}

func correctionIssue(code bookmsg.Code, path, what, recorded, current string, f Fix) book.Issue {
	args := map[string]any{"what": what, "recorded": recorded, "current": current, "note": strings.TrimSpace(f.Message["en"])}
	issue := book.NewIssue("warning", path, code, args)
	issue.Texts = map[string]string{}
	for _, lang := range []string{"en", "ja"} {
		localized := map[string]any{}
		for key, value := range args {
			localized[key] = value
		}
		localized["note"] = strings.TrimSpace(f.Message[lang])
		issue.Texts[lang] = bookmsg.Format(code, localized, lang)
	}
	issue.Message = issue.Texts["en"]
	issue.Source = SourceOwner(current)
	return issue
}

// SourceOwner names the package behind a recorded provenance: the package ID
// of an `<id>@<version>` pin, "book" for the book's own layer (`book:<sha>`),
// or "" when the provenance names neither.
func SourceOwner(provenance string) string {
	if strings.HasPrefix(provenance, "book:") {
		return "book"
	}
	if !ValidPin(provenance) {
		return ""
	}
	id, _ := ParsePin(provenance)
	return id
}
