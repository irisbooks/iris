package main

import (
	"bufio"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booksync"
	"github.com/irisbooks/iris/internal/nextbook"
)

type nextBookOptions struct {
	to         string
	carryNotes bool
	carryRaw   bool
	local      bool
	yes        bool
	dryRun     bool
	offline    bool // plan without asking the cloud anything (the page's preview)
	locked     bool // the caller holds the sync locks of both books
	json       bool // the plan as JSON: previewed, or carried out with status "done"
}

// yearendPreview is what --dry-run reports, in reading order for text.
type yearendPreview struct {
	Status          string `json:"status"`
	SourcePath      string `json:"sourcePath"`
	TargetPath      string `json:"targetPath"`
	FiscalYear      int    `json:"fiscalYear"`
	CreateLocalBook bool   `json:"createLocalBook"`
	SyncCloud       bool   `json:"syncCloud"`
	CreateCloudBook bool   `json:"createCloudBook"`
	CopyGrants      bool   `json:"copyGrants"`
	TransferInbox   bool   `json:"transferInbox"`
	JournalsToMove  int    `json:"journalsToMove"`
	// JournalsToRemove are this book's opening entries for the new year,
	// which the generated one replaces.
	JournalsToRemove       []string `json:"journalsToRemove,omitempty"`
	UnpostedDraftsExcluded int      `json:"unpostedDraftsExcluded"`
	CarryNotes             bool     `json:"carryNotes"`
	CarryRaw               bool     `json:"carryRaw"`
	OpeningPath            string   `json:"openingPath"`
	OpeningJournal         string   `json:"openingJournal"`
}

// yearendPlan is what a run of `iris yearend` would do, worked out without
// changing either book: the local books' plan, the cloud's part, and the
// preview of both.
type yearendPlan struct {
	*nextbook.Plan
	preview            yearendPreview
	startMonth         int
	openStart          time.Time
	cloud, createCloud bool
}

// yearendRefusal is a reason the next year's book can't be made as asked.
type yearendRefusal = nextbook.Refusal

// planYearend works out the FY fy+1 book a run would create or refresh. It
// writes nothing. With o.offline it asks the cloud nothing either, and says
// what a linked book's run would do there without checking it could.
func planYearend(bookPath string, cfg book.Config, journals []book.Journal, chart *book.ChartOfAccounts, fy int, entry book.Journal, hasEntry bool, o nextBookOptions) (*yearendPlan, error) {
	bookAbs, err := filepath.Abs(bookPath)
	if err != nil {
		return nil, err
	}
	assets, err := loadAllAssets(bookAbs)
	if err != nil {
		return nil, &yearendRefusal{Reason: err.Error()}
	}
	sealed := edition.closedFYs
	if o.locked {
		sealed = edition.closedFYsLocked
	}
	p, err := nextbook.New(nextbook.Request{
		Source: bookAbs, Target: o.to, Config: cfg, Chart: chart, Journals: journals, Assets: assets,
		FiscalYear: fy, Opening: entry, HasOpening: hasEntry, CarryNotes: o.carryNotes, CarryRaw: o.carryRaw,
		Host: nextbook.Host{PolicyOpenings: policyOpenings, Sealed: sealed, CopyTrust: copyOverlayTrust},
	})
	if err != nil {
		return nil, err
	}

	// Settle the cloud question before touching anything, so a refusal
	// or a "no" leaves both folders as they were.
	cloud := isLinkedID(cfg.BookID) && !o.local && edition.cloud
	createCloud := cloud && (p.Fresh || !isLinkedID(p.Next.BookID))
	if cloud && !createCloud && !o.offline {
		if err := edition.verifyNextCloudBook(p.Next.BookID, p.Next); err != nil {
			return nil, &yearendRefusal{Reason: err.Error()}
		}
	}
	return &yearendPlan{Plan: p, startMonth: cfg.StartMonth(), openStart: p.OpenStart, cloud: cloud, createCloud: createCloud,
		preview: yearendPreview{
			Status: "preview", SourcePath: p.Source, TargetPath: p.Target,
			FiscalYear: fy + 1, CreateLocalBook: p.Fresh, SyncCloud: cloud,
			CreateCloudBook: createCloud, CopyGrants: createCloud,
			TransferInbox: createCloud, OpeningPath: p.OpeningPath,
			OpeningJournal: string(p.OpeningContent), JournalsToMove: p.JournalsToMove,
			JournalsToRemove: p.JournalsToRemove,
			CarryNotes:       o.carryNotes, CarryRaw: o.carryRaw,
			UnpostedDraftsExcluded: p.UnpostedDrafts,
		}}, nil
}

// policyOpenings are the positions the book's packages carry into the next
// year by their own allocation policy.
func policyOpenings(root string, cfg book.Config, journals []book.Journal) ([]book.InventoryOpening, error) {
	ov, issues := resolveBookOverlay(root, cfg, nil)
	if overlayHasErrors(issues) {
		return nil, fmt.Errorf("inventory package could not be resolved: %v", issues)
	}
	openings, err := ov.InventoryOpenings(cfg, journals)
	if err != nil {
		return nil, fmt.Errorf("inventory allocation opening: %w", err)
	}
	return openings, nil
}

// copyOverlayTrust trusts in to the layer hashes this user trusts in from:
// the next year's book gets config/overlays/ unchanged.
func copyOverlayTrust(from, to string) error {
	for _, sha := range (cliTrust{}).Trusted(from) {
		if err := recordTrustedOverlay(to, sha); err != nil {
			return err
		}
	}
	return nil
}

// yearendNextBook creates or refreshes the FY fy+1 book and, for a linked
// book, its cloud copy. See cmdYearend.
func yearendNextBook(e *env, bookPath string, cfg book.Config, journals []book.Journal, chart *book.ChartOfAccounts, fy int, entry book.Journal, hasEntry bool, o nextBookOptions) (code int) {
	p, err := planYearend(bookPath, cfg, journals, chart, fy, entry, hasEntry, o)
	if err != nil {
		return failed(e, "iris yearend", err)
	}
	if o.dryRun {
		return emitOutput(e, p.preview, nil, o.json, textOptions{})
	}
	if o.json {
		// The run's progress lines go to stderr, leaving stdout for the one
		// JSON document: the plan, carried out, once the run succeeds.
		caller := e
		e = &env{In: e.In, Out: e.Err, Err: e.Err}
		defer func() {
			if code != 0 {
				return
			}
			result := yearendRunResult{yearendPreview: p.preview}
			result.Status = "done"
			if next, err := book.ParseConfigFile(filepath.Join(p.Target, book.FileBook)); err == nil && isLinkedID(next.BookID) {
				result.CloudBookID = next.BookID
			}
			code = emitJSON(caller, result)
		}()
	}
	if p.createCloud && !o.yes {
		// A JSON caller answers no prompt.
		if o.json || !e.interactive() {
			fmt.Fprintf(e.Err, "iris yearend: this book is linked to the cloud, so the FY %d book gets a cloud copy too — it takes this book's access and inbound email address.\n", fy+1)
			fmt.Fprintln(e.Err, "Re-run with --yes to go ahead, or --local to create the local book only.")
			return 2
		}
		fmt.Fprintf(e.Out, "This book is linked to the cloud. The FY %d book will get a cloud copy too:\n", fy+1)
		fmt.Fprintln(e.Out, "  • everyone with access to this book gets the same access to the new one")
		fmt.Fprintln(e.Out, "  • this book's inbound email address moves to the new book (this one gets a fresh address)")
		if !promptYesNo(e, bufio.NewReader(e.In), "Create the cloud book?", true) {
			fmt.Fprintln(e.Out, "Nothing changed. Re-run with --local to create the local book only.")
			return 0
		}
	}

	p, result, err := applyYearend(e, p, o)
	if err != nil {
		return failed(e, "iris yearend", err)
	}
	if result.Count(nextbook.EntryKept) > 0 {
		return 1
	}

	if !p.cloud {
		fmt.Fprintf(e.Out, "\nNext: work in %s from now on. Seal FY %d in this book when its filing is done.\n", p.Target, fy)
		switch {
		case isLinkedID(cfg.BookID) && !edition.cloud:
			fmt.Fprintln(e.Out, "Cloud skipped: the online edition of iris creates and syncs the cloud book.")
		case isLinkedID(cfg.BookID):
			fmt.Fprintln(e.Out, "Cloud skipped (--local): re-run without --local to create and sync the cloud book.")
		}
		return 0
	}
	return edition.syncNextBook(e, p.Source, p.Target, cfg, fy, p.createCloud)
}

// applyYearend carries out planned under the sync locks of both books, which it
// releases before the caller syncs them. The plan is worked out again there,
// so entries move and balances carry as the files are now; it returns that
// plan. One that differs in what the user agreed to for the cloud is refused.
func applyYearend(e *env, planned *yearendPlan, o nextBookOptions) (*yearendPlan, nextbook.Result, error) {
	fail := func(err error) (*yearendPlan, nextbook.Result, error) {
		return planned, nextbook.Result{}, err
	}
	source, target := planned.Source, planned.Target
	unlock, err := booksync.Lock(source)
	if err != nil {
		return fail(err)
	}
	defer unlock()
	// A book that doesn't exist yet has nothing to lock: this book's lock
	// keeps another year-end from creating it at the same time.
	if book.IsBook(target) {
		unlockTarget, err := booksync.Lock(target)
		if err != nil {
			return fail(err)
		}
		defer unlockTarget()
	}
	if err := book.EnsureWritable(source); err != nil {
		return fail(err)
	}
	cfg, err := book.ParseConfigFile(filepath.Join(source, book.FileBook))
	if err != nil {
		return fail(err)
	}
	fy, err := bookFiscalYear(cfg)
	if err != nil {
		return fail(err)
	}
	journals, chart, entry, hasEntry, err := yearendClosing(source, cfg, fy)
	if err != nil {
		return fail(err)
	}
	// The cloud was asked while planning.
	o.to, o.locked, o.offline = target, true, true
	p, err := planYearend(source, cfg, journals, chart, fy, entry, hasEntry, o)
	if err != nil {
		return fail(err)
	}
	if fy != planned.FiscalYear || p.Fresh != planned.Fresh || p.cloud != planned.cloud || p.createCloud != planned.createCloud || p.Next.BookID != planned.Next.BookID {
		return fail(errors.New("the books changed while the year-end was being prepared; nothing was written. Run it again"))
	}
	if !p.Fresh {
		fmt.Fprintf(e.Out, "Refreshing the FY %d book: %s\n", fy+1, target)
	}
	result, err := p.Apply()
	printNextBook(e, p, result)
	return p, result, err
}

// printNextBook says what the run did to the two books.
func printNextBook(e *env, p *yearendPlan, r nextbook.Result) {
	next := p.FiscalYear + 1
	if r.Created {
		fmt.Fprintf(e.Out, "Created the FY %d book: %s\n", next, p.Target)
	}
	for _, entry := range r.Entries {
		switch entry.Outcome {
		case nextbook.EntryMoved:
			fmt.Fprintf(e.Out, "  moved %s → %s\n", entry.From, entry.To)
		case nextbook.EntryRemoved:
			fmt.Fprintf(e.Out, "  removed %s (the next book carries its own opening entry)\n", entry.From)
		case nextbook.EntryKept:
			fmt.Fprintf(e.Err, "  not moved: %s — the next book already has a different %s\n", entry.From, entry.To)
		}
	}
	if r.Assets > 0 {
		fmt.Fprintf(e.Out, "Carried %d asset(s) still held.\n", r.Assets)
	}
	if moved := r.Count(nextbook.EntryMoved); moved == 1 {
		fmt.Fprintf(e.Out, "Moved 1 entry dated in FY %d from this book.\n", next)
	} else if moved > 1 {
		fmt.Fprintf(e.Out, "Moved %d entries dated in FY %d from this book.\n", moved, next)
	}
	switch r.Opening {
	case nextbook.OpeningUnchanged:
		fmt.Fprintf(e.Out, "FY %d opening balances already up to date: %s\n", next, p.OpeningPath)
	case nextbook.OpeningWritten:
		fmt.Fprintf(e.Out, "Wrote FY %d opening balances: %s (%d lines)\n", next, p.OpeningPath, len(p.Opening.Lines))
	case nextbook.OpeningUpdated:
		fmt.Fprintf(e.Out, "Updated FY %d opening balances: %s (%d lines)\n", next, p.OpeningPath, len(p.Opening.Lines))
	case nextbook.OpeningNone:
		if !p.HasOpening {
			fmt.Fprintf(e.Out, "Nothing to carry — FY %d has no posted balances.\n", p.FiscalYear)
		}
	}
}
