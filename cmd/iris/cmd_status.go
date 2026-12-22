package main

import (
	"errors"
	"flag"
	"fmt"
	"time"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/overlay"
)

// statusSourcesHelp says where what `iris status` shows comes from. The
// online edition sets its own, which also names the cloud's seal state.
var statusSourcesHelp = "Offline: it reads this folder and what this computer already has. The\n" +
	"package index is the one built into iris or last fetched; the command that\n" +
	"refreshes it is marked (network)."

// cmdStatus answers what this book is and what can be done in it, in one
// screen: its identity, cached cloud state, packages (including what the
// package index on this computer offers beyond them), every task, the recipe
// and guide IDs, and any problem reading them. --task, --record and
// --packages go deeper. --json alone prints everything as one object; with
// one of those flags, that part as JSON.
//
// It never connects. What came from the network — the seal state from the
// last sync, the package index built into iris or fetched — says where it
// came from and when, and the commands that refresh it are marked (network).
func cmdStatus(e *env, args []string) int {
	fs := flag.NewFlagSet("iris status", flag.ContinueOnError)
	jsonOut := addJSONFlag(fs)
	task := fs.String("task", "", "One task's steps and what it needs, by its ID from the task list")
	record := fs.String("record", "", "One book-relative journal or asset record's context")
	packages := fs.Bool("packages", false, "The selected packages in full: fields, parameters, rules, recipes, derivations, completions and guides")
	var views multiFlag
	fs.Var(&views, "view", "Accounting view; repeat for explicit composition")
	unlistFlags(fs, "view")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: iris status [--task ID] [--record PATH] [--packages] [--json] [book-path]")
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "What this book is and what can be done in it, in one screen: its identity,")
		fmt.Fprintln(fs.Output(), "packages, tasks, recipes and guides, and any problem reading them. --task,")
		fmt.Fprintln(fs.Output(), "--record and --packages go deeper. --json alone prints everything as one")
		fmt.Fprintln(fs.Output(), "object; with --task, --record or --packages, that part as JSON.")
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), statusSourcesHelp)
		fmt.Fprintln(fs.Output(), "")
		fmt.Fprintln(fs.Output(), "Flags:")
		fs.PrintDefaults()
	}
	if err := parseBookFlags(e, fs, args, 0); err != nil {
		return flagExitCode(err)
	}
	if fs.NArg() > 1 {
		fs.Usage()
		return 2
	}
	if *packages && (*task != "" || *record != "") {
		fmt.Fprintln(e.Err, "iris status: --packages shows every package; use it without --task or --record")
		return 2
	}
	path, rc := resolveBookPath("iris status", firstArg(fs), e.Err)
	if rc != 0 {
		return rc
	}

	cfg, archived, err := book.LoadConfigForCommand(path)
	if err != nil {
		if errors.Is(err, book.ErrNotABook) {
			fmt.Fprintf(e.Err, "iris status: %v\n", &book.NotBookError{Path: path})
			return 1
		}
		fmt.Fprintf(e.Err, "iris status: %v\n", err)
		return 1
	}

	// One task or record: the context for it, in the same shape as before
	// the commands merged (iris view's Packages screen reads that shape).
	if *task != "" || *record != "" {
		result, err := loadBookContext(path, *task, *record, views)
		if err != nil {
			fmt.Fprintf(e.Err, "iris status: %v\n", err)
			return 1
		}
		return emitOutput(e, result, nil, *jsonOut, textOptions{})
	}

	// Draft count — the "why is my report missing an entry?" nudge, and
	// the session-start signal for agents on auto-post books. Best-effort:
	// a scan failure never breaks status (validate owns diagnosis).
	drafts := -1
	if !archived {
		if units, uerr := book.LoadUnits(path); uerr == nil {
			if working, _, lerr := listDraftJournals(path, cfg.Scale, units); lerr == nil {
				drafts = len(working)
			}
		}
	}

	// Remote-deleted marker: the last sync saw the server's 410
	// BOOK_DELETED verdict for this exact book id (persisted mirror;
	// no network here). Cleared automatically by any clean sync or by
	// relinking to a new cloud book.
	remoteDeleted := !archived && isLinkedID(cfg.BookID) && remoteDeletedForBook(path, cfg.BookID)
	seal := bookSealStatus(path, cfg, archived)

	// The packages: what the book selects and keeps, their tasks, recipes
	// and guides, and what the package index on this computer offers.
	var view *statusPackages
	if !archived {
		v := loadStatusPackages(path, cfg, views, e.asking(!*jsonOut))
		view = &v
	}

	// --packages reports a package setting that can't be read as `iris
	// validate` would, and fails, rather than list what is left.
	if *packages && view != nil {
		failed := false
		for _, w := range view.warnings {
			fmt.Fprintf(e.Err, "%s: %s: %s\n", w.Severity, w.FilePath, w.Localize(cfg.Language))
			failed = failed || w.Severity == "error"
		}
		if failed {
			return 1
		}
		if *jsonOut {
			return emitJSON(e, overlayListing(view.overlay))
		}
	}
	if *jsonOut {
		body := statusJSON(cfg, archived, drafts, remoteDeleted)
		body.SealStatus = seal
		if view != nil {
			hints := setupHintsFrom(cfg, view.context, view.contextErr)
			body.PackageContext = &hints
			if view.contextErr == nil {
				body.Context = &view.context
			} else {
				body.ContextError = view.contextErr.Error()
			}
			body.Packages = overlayListing(view.overlay)
			body.PackageIndex = view.index
		}
		return emitJSON(e, body)
	}

	if *packages {
		if view != nil {
			printPackageListing(e, cfg, view.overlay)
		} else {
			fmt.Fprintln(e.Out, "This book is an archive (read-only); its packages are not read.")
		}
		return 0
	}

	if archived {
		fmt.Fprintln(e.Out, book.ArchiveBannerLine(cfg))
		fmt.Fprintln(e.Out)
		fmt.Fprintf(e.Out, "  Source book: %s\n", cfg.Archive.SourceBookID)
		fmt.Fprintln(e.Out)
	}

	fmt.Fprintf(e.Out, "Name:           %s\n", cfg.Name)
	if isLinkedID(cfg.BookID) {
		fmt.Fprintf(e.Out, "  Book ID:      %s\n", cfg.BookID)
	} else {
		fmt.Fprintf(e.Out, "  Local ID:     %s (not online)\n", cfg.BookID)
	}
	fmt.Fprintf(e.Out, "  Region:       %s\n", cfg.Region)
	fmt.Fprintf(e.Out, "  Language:     %s\n", cfg.Language)
	fmt.Fprintf(e.Out, "  Currency:     %s\n", cfg.Currency)
	if cfg.FiscalYear != 0 {
		start, end := book.FiscalYearRange(cfg.FiscalYear, cfg.FiscalStartMonth)
		fmt.Fprintf(e.Out, "  Fiscal year:  FY%d (%s .. %s)\n", cfg.FiscalYear, start.Format("2006-01-02"), end.AddDate(0, 0, -1).Format("2006-01-02"))
	}
	printBookSealStatus(e, seal)
	switch {
	case drafts == 0:
		fmt.Fprintf(e.Out, "  Drafts:       none\n")
	case drafts > 0:
		fmt.Fprintf(e.Out, "  Drafts:       %d draft journal(s)\n", drafts)
	}
	if view != nil {
		printStatusPackages(e, *view, cfg)
	}
	if remoteDeleted {
		fmt.Fprintf(e.Out, "  Remote:       deleted on the server — local files intact\n")
		fmt.Fprintln(e.Out)
		fmt.Fprintln(e.Out, "The owner deleted this book's cloud copy. Nothing was removed locally.")
		if localID, lerr := book.EnsureLocalID(path); lerr == nil {
			fmt.Fprintf(e.Out, "To keep working locally, set book_id in config/book.yaml to your local id: %s\n", localID)
		} else {
			fmt.Fprintln(e.Out, "To keep working locally, set book_id in config/book.yaml to the id in .iris/local-id.")
		}
		fmt.Fprintln(e.Out, "To put it online again: run `iris api books new` in this folder.")
	}
	if archived {
		fmt.Fprintln(e.Out)
		fmt.Fprintln(e.Out, "This book is read-only. Sync, edits, and login are disabled.")
		fmt.Fprintln(e.Out, "Run `iris reopen "+fmt.Sprintf("%d", cfg.Archive.FiscalYear)+"` from the live book to re-open this year for amendment.")
		return 0
	}
	fmt.Fprintln(e.Out)
	fmt.Fprintln(e.Out, "Next:")
	fmt.Fprintln(e.Out, "  iris status --task <ID>          a task's steps and what it needs")
	fmt.Fprintln(e.Out, "  iris status --packages           the packages' fields, parameters, rules, recipes and guides")
	fmt.Fprintln(e.Out, "  iris overlay upgrade --dry-run   (network) fetch the newest package index and list updates")
	if isLinkedID(cfg.BookID) {
		fmt.Fprintln(e.Out, "  iris sync                        (network) refresh the seal state")
	}
	return 0
}

// statusBody is the machine-readable shape of `iris status --json`: the
// book's identity plus, for an archived FY snapshot, the archive marker.
type statusBody struct {
	Name             string         `json:"name"`
	BookID           string         `json:"bookId"`
	Region           string         `json:"region"`
	Language         string         `json:"language"`
	Currency         string         `json:"currency"`
	FiscalYear       int            `json:"fiscalYear"`
	FiscalStartMonth int            `json:"fiscalStartMonth"`
	Archived         bool           `json:"archived"`
	Archive          *archiveBodyJS `json:"archive,omitempty"`
	// DraftCount is the number of status=draft journals (excluded from
	// reports). Omitted when the scan was skipped (archive) or failed.
	DraftCount *int `json:"draftCount,omitempty"`
	// RemoteDeleted is true when the last sync recorded the server's
	// 410 BOOK_DELETED verdict for this book id — the owner deleted the
	// cloud copy; local files are intact.
	RemoteDeleted  bool           `json:"remoteDeleted,omitzero"`
	PackageContext *setupHints    `json:"packageContext,omitempty"`
	SealStatus     yearSealStatus `json:"sealStatus"`
	// Context is the book's package context (tasks, enabled and available
	// packages, diagnostics, the revisions read); ContextError says why it
	// could not be read.
	Context      *overlay.Context `json:"context,omitempty"`
	ContextError string           `json:"contextError,omitempty"`
	// Packages is the selected packages in full, as --packages prints them.
	Packages map[string]any `json:"packages,omitempty"`
	// PackageIndex is what the package index on this computer offers beyond
	// the book, with where that index came from.
	PackageIndex *statusPackageIndex `json:"packageIndex,omitempty"`
}

func bookSealStatus(root string, cfg book.Config, archived bool) yearSealStatus {
	if archived {
		return yearSealStatus{FiscalYear: cfg.Archive.FiscalYear, State: "archive", Source: "archive-marker"}
	}
	if !isLinkedID(cfg.BookID) {
		return yearSealStatus{FiscalYear: cfg.FiscalYear, State: "local-only", Source: "local"}
	}
	return cloudSealStatus(root, cfg.FiscalYear)
}

func printBookSealStatus(e *env, status yearSealStatus) {
	switch status.State {
	case "archive":
		fmt.Fprintln(e.Out, "  Seal state:   archived snapshot (live cloud state not checked)")
	case "local-only":
		fmt.Fprintln(e.Out, "  Seal state:   not online (no cloud seal)")
	case "unknown":
		fmt.Fprintf(e.Out, "  Seal state:   unknown — %s\n", status.Reason)
	default:
		fmt.Fprintf(e.Out, "  Seal state:   %s (the cloud's, as of the last sync)\n", status.State)
		if status.SealID != "" {
			fmt.Fprintf(e.Out, "  Seal ID:      %s\n", status.SealID)
		}
		if status.SealedAt != nil {
			fmt.Fprintf(e.Out, "  Sealed at:    %s\n", status.SealedAt.Format(time.RFC3339))
		}
		if status.SupersedesSealID != "" {
			fmt.Fprintf(e.Out, "  Supersedes:   %s\n", status.SupersedesSealID)
		}
		if status.CheckedAt != nil {
			fmt.Fprintf(e.Out, "  Checked at:   %s (last sync; `iris sync` refreshes it, network)\n", status.CheckedAt.Format(time.RFC3339))
		} else {
			fmt.Fprintln(e.Out, "  Checked at:   unknown; `iris sync` refreshes it (network)")
		}
		fmt.Fprintln(e.Out, "  Local unsynced files may differ from the sealed sources.")
	}
}

type archiveBodyJS struct {
	SourceBookID string `json:"sourceBookId"`
	FiscalYear   int    `json:"fiscalYear"`
}

func statusJSON(cfg book.Config, archived bool, drafts int, remoteDeleted bool) statusBody {
	b := statusBody{
		Name:             cfg.Name,
		BookID:           cfg.BookID,
		Region:           cfg.Region,
		Language:         cfg.Language,
		Currency:         cfg.Currency,
		FiscalYear:       cfg.FiscalYear,
		FiscalStartMonth: cfg.FiscalStartMonth,
		Archived:         archived,
		RemoteDeleted:    remoteDeleted,
	}
	if drafts >= 0 {
		b.DraftCount = &drafts
	}
	if archived {
		b.Archive = &archiveBodyJS{
			SourceBookID: cfg.Archive.SourceBookID,
			FiscalYear:   cfg.Archive.FiscalYear,
		}
	}
	return b
}
