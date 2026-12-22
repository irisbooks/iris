package overlay

import (
	"strings"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookedit"
	"github.com/irisbooks/iris/book/bookmsg"
)

func TestPreparedFieldsRetainExactSourcesAndReplayWithoutActiveSelection(t *testing.T) {
	policy, provider, in := preparationFixture(t)
	source := composedSource{policy.Pin(): policy, provider.Pin(): provider}
	o, err := Compose("JP", []*Overlay{policy, provider}, source)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := o.PrepareJournal(in)
	if err != nil {
		t.Fatal(err)
	}
	metadata := prepared.Journal.Lines[0].Extra[bookedit.PreparationSourceField].(map[string]any)["tax"].(map[string]any)
	classification := metadata["category"].(map[string]any)
	if classification["point"] != "tax-policy.purchase-classification" || classification["overlay"] != provider.Pin() || classification["owner_overlay"] != policy.Pin() || classification["bindings"] != BindingsVersion {
		t.Fatal("missing exact owner/provider provenance", classification)
	}
	if len(prepared.Edits) != 4 {
		t.Fatal("field and source are not applied together", prepared.Edits)
	}
	// Current configuration is deliberately absent from historical replay.
	// Neither the active selection nor current settings supply its inputs.
	if issues := ReplayPreparedFieldsFrom(source, prepared.Journal, in.Journal.FilePath); len(issues) != 0 {
		t.Fatal("retained outputs could not replay", issues)
	}
	in.Journal = prepared.Journal
	again, err := o.PrepareJournal(in)
	if err != nil || len(again.Edits) != 0 {
		t.Fatal("prepared record is not stable", err)
	}
	delete(source, provider.Pin())
	issues := ReplayPreparedFieldsFrom(source, prepared.Journal, in.Journal.FilePath)
	if len(issues) != 1 || issues[0].MsgCode != bookmsg.PreparationReplayUnavailable || issues[0].Severity != "warning" {
		t.Fatal("missing exact provider silently substituted", issues)
	}
}

func TestPreparedReplayDetectsChangedFactsOutputsAndMalformedProvenance(t *testing.T) {
	policy, provider, in := preparationFixture(t)
	source := composedSource{policy.Pin(): policy, provider.Pin(): provider}
	o, err := Compose("JP", []*Overlay{policy, provider}, source)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := o.PrepareJournal(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*book.Journal){
		func(j *book.Journal) { j.Lines[0].Debit++ },
		func(j *book.Journal) { j.Lines[0].Extra["tax"].(map[string]any)["amount"] = 101 },
		func(j *book.Journal) {
			j.Lines[0].Extra[bookedit.PreparationSourceField].(map[string]any)["tax"].(map[string]any)["amount"].(map[string]any)["interface_version"] = 2
		},
		func(j *book.Journal) { j.Lines[0].Extra[bookedit.PreparationSourceField] = []any{"not a mapping"} },
	} {
		j := clonePreparationJournal(prepared.Journal)
		mutate(&j)
		issues := ReplayPreparedFieldsFrom(source, j, j.FilePath)
		if len(issues) == 0 || issues[0].MsgCode != bookmsg.PreparationReplayInvalid || issues[0].Severity != "error" {
			t.Fatal("modified provenance or facts accepted", issues)
		}
	}
	// A recorded value is never retrospectively attributed to a provider.
	in.Journal.Lines[0].Extra["tax"].(map[string]any)["category"] = "taxable_purchase"
	prepared, err = o.PrepareJournal(in)
	if err != nil {
		t.Fatal(err)
	}
	metadata := prepared.Journal.Lines[0].Extra[bookedit.PreparationSourceField].(map[string]any)["tax"].(map[string]any)
	if _, present := metadata["category"]; present {
		t.Fatal("owner-authored field falsely attributed")
	}
	// A source without its value needs an explicit owner repair.
	in.Journal = prepared.Journal
	delete(in.Journal.Lines[0].Extra["tax"].(map[string]any), "amount")
	if _, err := o.PrepareJournal(in); err == nil || !strings.Contains(err.Error(), "recorded provenance") {
		t.Fatal("existing provenance overwritten", err)
	}
}
