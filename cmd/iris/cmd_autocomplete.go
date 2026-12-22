package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/autocomplete"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
	"github.com/irisbooks/iris/overlay"
)

type autocompletePreview struct {
	Path             string                     `json:"path"`
	View             string                     `json:"view,omitempty"`
	Revision         string                     `json:"revision"`
	Changed          bool                       `json:"changed"`
	Applied          bool                       `json:"applied"`
	Completion       string                     `json:"completion,omitempty"`
	Overlay          string                     `json:"overlay,omitempty"`
	Primitive        string                     `json:"primitive,omitempty"`
	PrimitiveVersion int                        `json:"primitiveVersion"`
	Params           map[string]any             `json:"params,omitempty"`
	Name             map[string]string          `json:"name,omitempty"`
	Description      map[string]string          `json:"description,omitempty"`
	OverlayName      map[string]string          `json:"overlayName,omitempty"`
	Policy           *previewPolicy             `json:"policy,omitempty"`
	Proposal         string                     `json:"proposal"`
	Allocations      []map[string]any           `json:"allocations"`
	Balanced         []int                      `json:"balanced,omitempty"`
	Reasons          map[int]map[string]string  `json:"reasons,omitempty"`
	PreparationPlan  []overlay.PreparationStep  `json:"preparationPlan,omitempty"`
	PreparationTrace []overlay.PreparationTrace `json:"preparationTrace,omitempty"`
	// allocated is Allocations as the engine returned them, for hosts that format them.
	allocated []autocomplete.Allocation
}

// autocompleteRefusal is why a journal got no proposal: a reason key that every
// host shares (the local page uses the same ones), the engine's own words, and,
// when the book's completions disagree, each one's preview, to choose from with
// --completion. Nothing is picked for the caller.
type autocompleteRefusal struct {
	Path    string                `json:"path"`
	Refusal autocompleteReason    `json:"refusal"`
	Choices []autocompletePreview `json:"choices,omitempty"`
}

type autocompleteReason struct {
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

// completionReason names why a completion proposed nothing, in the keys hosts
// share: what to change for the cases a person or an AI can fix, and
// completeOther for the rest, whose message carries the engine's reason.
func completionReason(err error) string {
	for _, known := range []struct {
		err    error
		reason string
	}{
		{autocomplete.ErrSeveralMissing, "completeSeveral"},
		{autocomplete.ErrQuantityMissing, "completeQuantity"},
		{autocomplete.ErrUnbalanced, "completeUnbalanced"},
		{autocomplete.ErrZeroMissing, "completeZero"},
		{autocomplete.ErrWrongSide, "completeSide"},
		{autocomplete.ErrOutsideFiscalYear, "year"},
		{overlay.ErrNoCompletion, "completeNone"},
		{overlay.ErrConflictingCompletions, "completeConflict"},
	} {
		if errors.Is(err, known.err) {
			return known.reason
		}
	}
	var invalid accounting.ValidationError
	if errors.As(err, &invalid) && invalid.Code == book.MsgAccountMissing {
		return "completeAccount"
	}
	return "completeOther"
}

// complete asks the book's completions about the journal. When they disagree,
// choice takes that completion's proposal; otherwise it must name the one that
// proposed. A refusal is an answer, not a failure: err is for what went wrong.
func (s autocompleteSnapshot) complete(choice string) (autocompletePreview, *autocompleteRefusal, error) {
	refuse := func(reason, message string) *autocompleteRefusal {
		return &autocompleteRefusal{Path: s.doc.Path, Refusal: autocompleteReason{Reason: reason, Message: message}}
	}
	completion, err := s.ov.AutocompleteJournal(s.input)
	var conflict overlay.ConflictingCompletionsError
	switch {
	case errors.As(err, &conflict):
		refusal := refuse(completionReason(err), err.Error())
		for _, c := range conflict.Choices {
			preview, err := s.previewOf(c)
			if err != nil {
				return autocompletePreview{}, nil, err
			}
			if c.ID == choice {
				return preview, nil, nil
			}
			refusal.Choices = append(refusal.Choices, preview)
		}
		if choice != "" {
			refusal.Refusal.Message += "; " + choice + " is not one of them"
		}
		return autocompletePreview{}, refusal, nil
	case err != nil:
		return autocompletePreview{}, refuse(completionReason(err), err.Error()), nil
	case choice != "" && completion.ID != choice:
		return autocompletePreview{}, refuse("completeNotChosen", fmt.Sprintf("%s did not propose this journal; %s did", choice, completion.ID)), nil
	}
	preview, err := s.previewOf(completion)
	return preview, nil, err
}

// retainReferencedLocalOverlay keeps a copy of the book's own overlay layer when
// source refers to it (a field's preparation_source names book:<sha>), before
// that source is written, so validation can replay the field after the layer
// changes. Both writers call it: --apply and the local page's Save. A reference
// to another version of the layer is left alone: its copy came with it, or
// validation warns. Matching the exact identity in the text is enough, since
// retaining is additive and immutable.
func retainReferencedLocalOverlay(root string, source []byte) error {
	if !bookLayerPresent(root) {
		return nil
	}
	sha, _, err := overlay.RetainBookLayer(os.DirFS(root), bookLayerParents(root))
	if err != nil {
		return err
	}
	if !bytes.Contains(source, []byte("book:"+sha)) {
		return nil
	}
	return retainLocalOverlay(root, "book:"+sha)
}

// previewPolicy is the inventory policy a completion applied, in its own words.
type previewPolicy struct {
	ID          string            `json:"id"`
	Description map[string]string `json:"description,omitempty"`
}

type autocompleteSnapshot struct {
	input    autocomplete.Input
	doc      *book.Document
	ov       *overlay.Overlay
	view     string
	files    map[string]string
	raw      []byte
	set      book.ViewSet
	archived bool
}

func cmdAutocomplete(e *env, args []string) int { return cmdAutocompleteAt(e, args, "") }

// journalCompleteFlags are the flags of `iris journal complete`. The group's
// `iris journal --help` prints them too, so both stay the same list.
type journalCompleteFlags struct {
	root, view, revision, choice *string
	apply, asJSON                *bool
}

func addJournalCompleteFlags(flags *flag.FlagSet, pinnedRoot string) journalCompleteFlags {
	f := journalCompleteFlags{
		root:     flags.String("book-path", pinnedRoot, "Book folder; defaults to the current book"),
		view:     flags.String("view", "", "Accounting view; omission selects the book default"),
		apply:    flags.Bool("apply", false, "Write the freshly checked proposal to the journal; never changes its status or syncs"),
		revision: flags.String("revision", "", "Require the revision returned by a previous preview"),
		choice:   flags.String("completion", "", "When the book's completions disagree, take the proposal of this one (an id from choices)"),
		asJSON:   addJSONFlag(flags),
	}
	unlistFlags(flags, "view")
	return f
}

const journalCompleteSynopsis = "Usage: iris journal complete [--book-path PATH] [--completion ID] [--apply] [--revision HASH] [--json] <journal>"

// printJournalCompleteHelp describes the command: what it fills, what it
// writes and when, and what it never does, under the given usage line.
// parseFlagsHelp adds the flags.
func printJournalCompleteHelp(w io.Writer, usage string) {
	fmt.Fprintln(w, usage)
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Fills the amounts an existing journal leaves as null, draft or posted. Write")
	fmt.Fprintln(w, "null for each amount you want calculated.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "What can be filled, and how, comes from the book's selected packages:")
	fmt.Fprintln(w, "this command runs their completions and calculates nothing of its own. With no")
	fmt.Fprintln(w, "selected package that completes the entry, it refuses. `iris status`")
	fmt.Fprintln(w, "shows what the book has selected; each package's docs say what it completes.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Without --apply it only previews and changes nothing: it prints the proposed")
	fmt.Fprintln(w, "Markdown, how each figure was calculated and a revision. --apply --revision")
	fmt.Fprintln(w, "<that revision> writes the proposal into the journal file, and refuses if the")
	fmt.Fprintln(w, "journal or the book's rules changed since the preview.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Completion never changes a journal's status, never posts and never syncs. Run")
	fmt.Fprintln(w, "`iris validate`, then set `status: posted` once the entry is right.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "With no proposal it prints the reason and exits 1. When the book's completions")
	fmt.Fprintln(w, "disagree it shows each one's preview under choices; --completion ID takes one.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "<journal> is a book-relative journals/*.md path.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Examples:")
	fmt.Fprintln(w, "  iris journal complete journals/2026-10/2026-10-21-sale.md")
	fmt.Fprintln(w, "  iris journal complete --apply --revision <revision> journals/2026-10/2026-10-21-sale.md")
}

func cmdAutocompleteAt(e *env, args []string, pinnedRoot string) int {
	const command = "iris journal complete"
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	opts := addJournalCompleteFlags(flags, pinnedRoot)
	rootFlag, view, apply, revision, choice, asJSON := opts.root, opts.view, opts.apply, opts.revision, opts.choice, opts.asJSON
	flags.Usage = func() { printJournalCompleteHelp(flags.Output(), journalCompleteSynopsis) }
	if err := parseFlags(e, flags, args); err != nil {
		return flagExitCode(err)
	}
	if flags.NArg() != 1 {
		flags.Usage()
		return 2
	}
	fail := func(err error) int { fmt.Fprintln(e.Err, command+":", err); return 1 }
	root, code := resolveBookPath(command, *rootFlag, e.Err)
	if code != 0 {
		return code
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return fail(err)
	}
	rel := filepath.ToSlash(filepath.Clean(flags.Arg(0)))
	if filepath.IsAbs(rel) || !strings.HasPrefix(rel, book.DirJournals+"/") || !strings.HasSuffix(rel, ".md") {
		return fail(fmt.Errorf("journal must be a book-relative journals/*.md path"))
	}
	if err := checkBookSymlinks(root); err != nil {
		return fail(err)
	}
	snapshot, err := loadAutocompleteSnapshot(root, rel, *view)
	if err != nil {
		return fail(err)
	}
	preview, refusal, err := snapshot.complete(*choice)
	if err != nil {
		return fail(err)
	}
	if refusal != nil {
		emitOutput(e, refusal, nil, *asJSON, textOptions{})
		return 1
	}
	if *revision != "" && *revision != preview.Revision {
		return fail(fmt.Errorf("autocomplete inputs or proposal changed; preview again"))
	}
	if *apply {
		if err := applyAutocomplete(root, rel, *view, preview); err != nil {
			return fail(err)
		}
		preview.Applied = true
	}
	return emitOutput(e, preview, nil, *asJSON, textOptions{})
}

func loadAutocompleteSnapshot(root, target, view string) (autocompleteSnapshot, error) {
	return loadAutocompleteCandidate(root, target, view, nil)
}

// loadAutocompleteCandidate lets unsaved source stand in for target, which need
// not exist yet. A blank amount stored on disk stops the book's reports, so the
// local page completes an entry before it writes one.
func loadAutocompleteCandidate(root, target, view string, candidate []byte) (autocompleteSnapshot, error) {
	s := autocompleteSnapshot{files: map[string]string{}}
	content := func(rel string) ([]byte, error) {
		if candidate != nil && rel == target {
			return candidate, nil
		}
		return os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	}
	read := func(rel string) (*book.Document, error) {
		raw, err := content(rel)
		if err != nil {
			return nil, err
		}
		s.files[rel] = book.HashBytes(raw)
		return book.ParseDocument(rel, raw)
	}
	config, err := read(book.FileBook)
	if err != nil {
		return s, err
	}
	base, err := config.BaseBytes()
	if err != nil {
		return s, err
	}
	sharedConfig, err := book.ParseConfigBytes(base)
	if err != nil {
		return s, err
	}
	s.archived = sharedConfig.IsArchive()
	set, err := config.BookViews()
	if err != nil {
		return s, err
	}
	selection := []string{}
	if view != "" {
		selection = append(selection, view)
	}
	names, err := set.SelectViews(selection)
	if err != nil {
		return s, err
	}
	s.view = names[0]
	s.set = set
	resolved, err := config.ResolveViews(set, names, book.ViewConflictsError)
	if err != nil {
		return s, err
	}
	s.input.Config, err = book.ParseConfigBytes(resolved)
	if err != nil {
		return s, err
	}
	s.archived = s.archived || s.input.Config.IsArchive()
	chart, err := read(book.FileChart)
	if err != nil {
		return s, err
	}
	resolved, err = chart.ResolveViews(set, names, book.ViewConflictsError)
	if err != nil {
		return s, err
	}
	s.input.Chart, err = book.ParseChartBytes(resolved)
	if err != nil {
		return s, err
	}
	visit := func(rel string) error {
		doc, err := read(rel)
		if err != nil {
			return err
		}
		resolved, err := doc.ResolveViews(set, names, book.ViewConflictsError)
		if err != nil {
			return err
		}
		j, err := book.ParseJournalBytes(rel, resolved, s.input.Config.Scale, s.input.Config.UnitTable())
		if err != nil {
			return err
		}
		if rel == target {
			s.doc, s.input.Journal = doc, j
			s.raw, err = content(rel)
			if err != nil {
				return err
			}
			if book.HashBytes(s.raw) != s.files[rel] {
				return fmt.Errorf("journal changed while reading; preview again")
			}
		} else {
			s.input.Journals = append(s.input.Journals, j)
		}
		return nil
	}
	err = filepathWalkMD(filepath.Join(root, book.DirJournals), func(path string) error {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		return visit(filepath.ToSlash(rel))
	})
	if err != nil {
		return s, err
	}
	if s.doc == nil && candidate != nil {
		if err := visit(target); err != nil {
			return s, err
		}
	}
	if s.doc == nil {
		return s, fmt.Errorf("journal %s not found", target)
	}
	dependencies, err := overlayDependencyHashes(root)
	if err != nil {
		return s, err
	}
	for path, hash := range dependencies {
		s.files[path] = hash
	}
	var issues []book.Issue
	s.ov, issues = resolveBookOverlay(root, s.input.Config, nil)
	if len(issues) > 0 {
		return s, fmt.Errorf("resolve autocomplete overlays: %s", issues[0].Message)
	}
	return s, nil
}

func (s autocompleteSnapshot) preview() (autocompletePreview, error) {
	completion, err := s.ov.AutocompleteJournal(s.input)
	if err != nil {
		return autocompletePreview{}, err
	}
	return s.previewOf(completion)
}

// previewOf writes one completion into the journal's source and checks the
// result, so each side of a conflict can be shown as the proposal it would be.
func (s autocompleteSnapshot) previewOf(completion overlay.JournalCompletion) (autocompletePreview, error) {
	out := autocompletePreview{Path: s.doc.Path, View: s.view, PrimitiveVersion: autocomplete.Version, Allocations: []map[string]any{}}
	var err error
	prepared := s.doc
	if len(completion.Preparation.Edits) > 0 {
		prepared, err = s.doc.PrepareJournalFields(s.view, completion.Preparation.Edits, s.doc.Hash())
		if err != nil {
			return out, err
		}
	}
	updated, err := prepared.CompleteJournalLines(s.view, completion.Result.Journal.Lines, s.input.Config.Scale, s.input.Config.UnitTable(), prepared.Hash())
	if err != nil {
		return out, err
	}
	raw, err := updated.Serialize()
	if err != nil {
		return out, err
	}
	resolved, err := updated.ResolveViews(s.set, []string{s.view}, book.ViewConflictsError)
	if err != nil {
		return out, err
	}
	parsed, err := book.ParseJournalBytes(s.doc.Path, resolved, s.input.Config.Scale, s.input.Config.UnitTable())
	if err != nil {
		return out, err
	}
	parsedLines, err := jsonx.Marshal(parsed.Lines)
	if err != nil {
		return out, err
	}
	proposedLines, err := jsonx.Marshal(completion.Result.Journal.Lines)
	if err != nil {
		return out, err
	}
	if string(parsedLines) != string(proposedLines) {
		return out, fmt.Errorf("serialized completion differs from the checked proposal")
	}
	out.Changed = !reflect.DeepEqual(s.input.Journal.Lines, completion.Result.Journal.Lines)
	if !out.Changed {
		raw = s.raw
	}
	out.Proposal = string(raw)
	out.Completion, out.Overlay, out.Primitive, out.Params = completion.ID, completion.Source, completion.Primitive, completion.Params
	out.Name, out.Description, out.OverlayName = completion.Name, completion.Description, completion.SourceName
	if completion.Policy != "" {
		out.Policy = &previewPolicy{ID: completion.Policy, Description: completion.PolicyDescription}
	}
	out.allocated, out.Balanced, out.Reasons = completion.Result.Allocations, completion.Result.Balanced, completion.Result.Reasons
	out.PreparationPlan, out.PreparationTrace = completion.Preparation.Plan, completion.Preparation.Trace
	// Cost in the book currency and quantity at the unit's scale, as the
	// journal writes them, never the engine's minor units.
	scale, units := s.input.Config.Scale, s.input.Config.UnitTable()
	for _, a := range completion.Result.Allocations {
		unit, ok := units.Lookup(a.Unit)
		if !ok {
			return out, fmt.Errorf("unit %q is not in the book's unit table", a.Unit)
		}
		lots := []map[string]any{}
		for _, l := range a.Lots {
			lots = append(lots, map[string]any{"lot": l.Lot, "quantity": book.FormatDecimalAmount(l.Quantity, unit.Scale), "cost": book.FormatDecimalAmount(l.Cost, scale)})
		}
		out.Allocations = append(out.Allocations, map[string]any{"line": a.Line, "account": a.Account, "unit": a.Unit, "method": a.Method, "quantity": book.FormatDecimalAmount(a.Quantity, unit.Scale), "cost": book.FormatDecimalAmount(a.Cost, scale), "lots": lots})
	}
	paths := make([]string, 0, len(s.files))
	for path := range s.files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, path := range paths {
		fmt.Fprintf(h, "%s\x00%s\x00", path, s.files[path])
	}
	context, _ := jsonx.Marshal([]any{out.View, out.Overlay, out.Completion, out.Primitive, out.PrimitiveVersion, overlay.BindingsVersion, out.Params, book.HashBytes(raw)})
	h.Write(context)
	out.Revision = hex.EncodeToString(h.Sum(nil))
	return out, nil
}

func applyAutocomplete(root, rel, view string, expected autocompletePreview) error {
	unlock, err := book.LockSync(root)
	if err != nil {
		return err
	}
	defer unlock()
	// Re-read membership, all accounting inputs and policy immediately before
	// writing. Never apply a previously calculated result to a new snapshot.
	if err := checkBookSymlinks(root); err != nil {
		return err
	}
	fresh, err := loadAutocompleteSnapshot(root, rel, view)
	if err != nil {
		return err
	}
	if fresh.archived {
		return book.ErrArchiveReadOnly
	}
	if closedFYsForLockedBook(root)[fresh.input.Config.FiscalYear] {
		return fmt.Errorf("the fiscal year is sealed; reopen it before applying completion")
	}
	// The same refusal the local page gives: the server would refuse it at sync.
	if fresh.input.Journal.Status == book.StatusPosted && postApprovalForLockedBook(root) {
		return errors.New(viewPostRefusals["en"]["approvalEdit"])
	}
	checked, refusal, err := fresh.complete(expected.Completion)
	if err != nil {
		return err
	}
	if refusal != nil {
		return errors.New(refusal.Refusal.Message)
	}
	if checked.Revision != expected.Revision {
		return fmt.Errorf("autocomplete inputs or proposal changed; preview again")
	}
	if !checked.Changed {
		return nil
	}
	// Detect edits during calculation as well as between preview and apply.
	for path, hash := range fresh.files {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		actual := book.HashBytes(raw)
		if book.IsBinaryPath(path) {
			actual = book.HashRawBytes(raw)
		}
		if err != nil || actual != hash {
			return fmt.Errorf("autocomplete inputs changed while calculating; preview again")
		}
	}
	for _, dir := range []string{book.DirJournals, book.DirOverlays, book.DirOverlayPackages} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, err error) error {
			if os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if entry.IsDir() || dir == book.DirJournals && (strings.HasPrefix(entry.Name(), ".") || !strings.HasSuffix(path, ".md")) {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			if _, ok := fresh.files[filepath.ToSlash(rel)]; !ok {
				return fmt.Errorf("autocomplete inputs changed while calculating; preview again")
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	if err := retainReferencedLocalOverlay(root, []byte(checked.Proposal)); err != nil {
		return err
	}
	// Source retention only adds immutable files. Recheck the captured inputs
	// after those writes before publishing a journal that references them.
	for path, hash := range fresh.files {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		actual := book.HashBytes(raw)
		if book.IsBinaryPath(path) {
			actual = book.HashRawBytes(raw)
		}
		if err != nil || actual != hash {
			return fmt.Errorf("autocomplete inputs changed while retaining sources; preview again")
		}
	}
	return book.WriteTextFile(filepath.Join(root, filepath.FromSlash(rel)), []byte(checked.Proposal))
}
