package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/accounting/holdings"
	"github.com/irisbooks/iris/analytics"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/clock"
	"github.com/irisbooks/iris/validate/verdict"
)

type nextBookOptions struct {
	to         string
	carryNotes bool
	carryRaw   bool
	local      bool
	yes        bool
	dryRun     bool
	offline    bool // plan without asking the cloud anything (the page's preview)
	json       bool // the plan as JSON: previewed, or carried out with status "done"
}

// yearendPreview is what --dry-run reports, in reading order for text.
type yearendPreview struct {
	Status                 string `json:"status"`
	SourcePath             string `json:"sourcePath"`
	TargetPath             string `json:"targetPath"`
	FiscalYear             int    `json:"fiscalYear"`
	CreateLocalBook        bool   `json:"createLocalBook"`
	SyncCloud              bool   `json:"syncCloud"`
	CreateCloudBook        bool   `json:"createCloudBook"`
	CopyGrants             bool   `json:"copyGrants"`
	TransferInbox          bool   `json:"transferInbox"`
	JournalsToMove         int    `json:"journalsToMove"`
	UnpostedDraftsExcluded int    `json:"unpostedDraftsExcluded"`
	CarryNotes             bool   `json:"carryNotes"`
	CarryRaw               bool   `json:"carryRaw"`
	OpeningPath            string `json:"openingPath"`
	OpeningJournal         string `json:"openingJournal"`
}

// carriedRootFiles are the book-level guides every book carries: the
// agent's contract and the README travel with the business, not the year.
var carriedRootFiles = []string{book.FileAgents, book.FileClaude, book.FileLLMGuide, "README.md", ".gitignore"}

// carriedNotes are the book-wide policy notes carried by default; the rest
// of notes/ (parse caches, working notes) is the old year's.
var carriedNotes = []string{book.FileDecisions, book.FileWorkflow, book.FileTodos, book.FileQuestions}

// yearendPlan is what a run of `iris yearend` would do, worked out without
// changing either book: the preview, and what the run needs to carry it out.
type yearendPlan struct {
	preview            yearendPreview
	bookAbs, target    string
	fresh              bool
	tcfg               book.Config
	startMonth         int
	openStart          time.Time
	openingRel         string
	content            []byte
	acquisitionOpening []book.InventoryOpening
	cloud, createCloud bool
}

// yearendRefusal is a reason the next year's book can't be made as asked,
// with the exit code `iris yearend` gives for it.
type yearendRefusal struct {
	code int
	msg  string
}

func (e *yearendRefusal) Error() string { return e.msg }

func refuseYearend(code int, format string, a ...any) error {
	return &yearendRefusal{code: code, msg: fmt.Sprintf(format, a...)}
}

func refuseYearendln(code int, a ...any) error {
	return &yearendRefusal{code: code, msg: strings.TrimSuffix(fmt.Sprintln(a...), "\n")}
}

// planYearend works out the FY fy+1 book a run would create or refresh. It
// writes nothing. With o.offline it asks the cloud nothing either, and says
// what a linked book's run would do there without checking it could.
func planYearend(bookPath string, cfg book.Config, journals []book.Journal, chart *book.ChartOfAccounts, fy int, entry book.Journal, hasEntry bool, o nextBookOptions) (*yearendPlan, error) {
	bookAbs, err := filepath.Abs(bookPath)
	if err != nil {
		return nil, refuseYearend(1, "%v", err)
	}
	target := o.to
	if target == "" {
		target = defaultNextBookPath(bookAbs, fy, fy+1)
	}
	target, err = filepath.Abs(target)
	if err != nil {
		return nil, refuseYearend(1, "%v", err)
	}
	if target == bookAbs || strings.HasPrefix(target, bookAbs+string(filepath.Separator)) {
		return nil, refuseYearend(2, "the next year's book must be its own folder, not %s.", target)
	}

	fresh := !book.IsBook(target)
	var tcfg book.Config
	if fresh {
		if entries, err := os.ReadDir(target); err == nil && len(entries) > 0 {
			return nil, refuseYearend(2, "%s exists and is not an IrisBooks book; choose another folder with --to.", target)
		}
	} else {
		tcfg, err = book.ParseConfigFile(filepath.Join(target, book.FileBook))
		if err != nil {
			return nil, refuseYearend(2, "parse %s: %v", filepath.Join(target, book.FileBook), err)
		}
		if tcfg.IsArchive() || tcfg.FiscalYear != fy+1 {
			return nil, refuseYearend(2, "%s is not the FY %d book (its book.yaml says fiscal_year %d).", target, fy+1, tcfg.FiscalYear)
		}
	}

	if !fresh && (tcfg.Currency != cfg.Currency || tcfg.Scale != cfg.Scale || fiscalStartMonth(tcfg) != fiscalStartMonth(cfg)) {
		return nil, refuseYearendln(2, "target currency, scale and fiscal start month must match this book")
	}
	startMonth := fiscalStartMonth(cfg)
	openStart, openEnd := book.FiscalYearRange(fy+1, startMonth)
	openingRel := openingBalanceRel(openStart)

	// Entries dated past FY fy+1 are misdated for this book, and the FY
	// fy+1 book can't hold them either.
	if n := countDatedFrom(journals, openEnd); n > 0 {
		return nil, refuseYearend(2, "this book has %d entr%s dated after FY %d, which the FY %d book can't hold. Fix their dates first.", n, plural(n, "y", "ies"), fy+1, fy+1)
	}
	var content []byte
	if hasEntry {
		if content, err = book.SerializeJournal(entry, cfg.Scale, cfg.UnitTable()); err != nil {
			return nil, refuseYearend(1, "serialize: %v", err)
		}
	}
	// Preserve acquisition lots/pools independently of the monetary opening.
	// Include only the closing fiscal year's source entries (future entries
	// are not part of its close).
	var closing []book.Journal
	for _, j := range journals {
		if j.Date.Before(openStart) {
			closing = append(closing, j)
		}
	}
	hasUnits := false
	for _, j := range closing {
		for _, l := range j.Lines {
			hasUnits = hasUnits || l.Unit != ""
		}
	}
	var acquisitionOpening []book.InventoryOpening
	hasUnits = hasUnits || len(cfg.OpeningInventory) > 0
	if hasUnits && cfg.BookID != "" {
		if chart == nil {
			return nil, refuseYearend(1, "acquisition opening: %s is missing", book.FileChart)
		}
		analyticsCfg := cfg
		analyticsCfg.FiscalYear = fy
		data, err := analytics.Compile(analytics.Input{Books: []analytics.Book{{Config: analyticsCfg, Chart: *chart, Journals: closing}}, Currency: cfg.Currency, Scale: cfg.Scale, GeneratedAt: clock.Now()})
		if err != nil {
			return nil, refuseYearendln(1, "acquisition opening:", err)
		}
		acquisitionOpening = data.Openings[cfg.BookID]
		ov, issues := resolveBookOverlay(bookAbs, cfg, nil)
		if overlayHasErrors(issues) {
			return nil, refuseYearendln(1, "inventory package could not be resolved:", issues)
		}
		policyOpenings, err := ov.InventoryOpenings(analyticsCfg, closing)
		if err != nil {
			return nil, refuseYearendln(1, "inventory allocation opening:", err)
		}
		// Policy openings preserve source carrying value and a separate rounded
		// allocation basis. Replace only their explicitly selected positions.
		for _, next := range policyOpenings {
			kept := acquisitionOpening[:0]
			for _, existing := range acquisitionOpening {
				if existing.Account != next.Account || existing.Unit != next.Unit {
					kept = append(kept, existing)
				}
			}
			acquisitionOpening = append(kept, next)
		}
		sort.Slice(acquisitionOpening, func(i, j int) bool {
			a, b := acquisitionOpening[i], acquisitionOpening[j]
			if a.Account != b.Account {
				return a.Account < b.Account
			}
			return a.Unit < b.Unit
		})
	}

	// A sealed next year takes no writes: its opening entry stays as filed
	// and nothing moves in (the cloud would refuse the entries while this
	// book's sync removed them). Checked before touching either book.
	if !fresh && closedFYsForBook(target)[fy+1] {
		if !sameOpenings(tcfg.OpeningInventory, acquisitionOpening) {
			return nil, refuseYearendln(1, "sealed successor acquisition basis differs; reopen it before refreshing")
		}
		if hasEntry {
			if existing, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(openingRel))); err != nil || !bytes.Equal(existing, content) {
				return nil, refuseYearendln(1, sealedOpeningRefusal(err == nil, openingRel, fy))
			}
		}
		if n := countDatedFrom(journals, openStart); n > 0 {
			return nil, refuseYearend(1, "FY %d is sealed, so the %d entr%s dated in it stay%s here. Reopen FY %d in its book, or re-date them.", fy+1, n, plural(n, "y", "ies"), plural(n, "s", ""), fy+1)
		}
	}

	// Settle the cloud question before touching anything, so a refusal
	// or a "no" leaves both folders as they were.
	cloud := isLinkedID(cfg.BookID) && !o.local && yearendCloudCopy != nil
	createCloud := cloud && (fresh || !isLinkedID(tcfg.BookID))
	if o.offline {
		// The page's preview: nothing is asked of the cloud.
	} else if cloud && !createCloud {
		if err := yearendVerifyCloud(tcfg.BookID, tcfg); err != nil {
			return nil, refuseYearendln(1, err)
		}
	}
	plan := yearendPreview{
		Status: "preview", SourcePath: bookAbs, TargetPath: target,
		FiscalYear: fy + 1, CreateLocalBook: fresh, SyncCloud: cloud,
		CreateCloudBook: createCloud, CopyGrants: createCloud,
		TransferInbox: createCloud, OpeningPath: openingRel,
		OpeningJournal: string(content), JournalsToMove: countDatedFrom(journals, openStart),
		CarryNotes: o.carryNotes, CarryRaw: o.carryRaw,
		UnpostedDraftsExcluded: countUnpostedDrafts(journals, book.FiscalYearLastDay(fy, startMonth)),
	}
	return &yearendPlan{preview: plan, bookAbs: bookAbs, target: target, fresh: fresh, tcfg: tcfg,
		startMonth: startMonth, openStart: openStart, openingRel: openingRel, content: content,
		acquisitionOpening: acquisitionOpening, cloud: cloud, createCloud: createCloud}, nil
}

// yearendNextBook creates or refreshes the FY fy+1 book and, for a linked
// book, its cloud copy. See cmdYearend.
func yearendNextBook(e *env, bookPath string, cfg book.Config, journals []book.Journal, chart *book.ChartOfAccounts, fy int, entry book.Journal, hasEntry bool, o nextBookOptions) (code int) {
	p, err := planYearend(bookPath, cfg, journals, chart, fy, entry, hasEntry, o)
	if err != nil {
		fmt.Fprintln(e.Err, "iris yearend:", err)
		var refusal *yearendRefusal
		if errors.As(err, &refusal) {
			return refusal.code
		}
		return 1
	}
	plan, bookAbs, target, fresh, tcfg := p.preview, p.bookAbs, p.target, p.fresh, p.tcfg
	startMonth, openStart, openingRel, content := p.startMonth, p.openStart, p.openingRel, p.content
	acquisitionOpening, cloud, createCloud := p.acquisitionOpening, p.cloud, p.createCloud
	if o.dryRun {
		return emitOutput(e, plan, nil, o.json, textOptions{})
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
			result := yearendRunResult{yearendPreview: plan}
			result.Status = "done"
			if next, err := book.ParseConfigFile(filepath.Join(target, book.FileBook)); err == nil && isLinkedID(next.BookID) {
				result.CloudBookID = next.BookID
			}
			code = emitJSON(caller, result)
		}()
	}
	if createCloud && !o.yes {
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

	if fresh {
		if err := scaffoldNextBook(bookAbs, target, fy+1, o); err != nil {
			fmt.Fprintf(e.Err, "iris yearend: create %s: %v\n", target, err)
			return 1
		}
		fmt.Fprintf(e.Out, "Created the FY %d book: %s\n", fy+1, target)
	} else {
		fmt.Fprintf(e.Out, "Refreshing the FY %d book: %s\n", fy+1, target)
		if err := mergeOverlaySnapshots(bookAbs, target); err != nil {
			fmt.Fprintln(e.Err, "iris yearend:", err)
			return 1
		}
		if _, err := book.InstallGuides(target, tcfg.Language); err != nil {
			fmt.Fprintf(e.Err, "iris yearend: install book guides: %v\n", err)
			return 1
		}
	}

	if cfg.BookID != "" && (fresh || !closedFYsForBook(target)[fy+1]) {
		configPath := filepath.Join(target, book.FileBook)
		body, err := os.ReadFile(configPath)
		if err != nil {
			fmt.Fprintln(e.Err, "iris yearend:", err)
			return 1
		}
		body, err = book.WithOpeningInventory(body, acquisitionOpening)
		if err != nil {
			fmt.Fprintln(e.Err, "iris yearend:", err)
			return 1
		}
		if err = writeBookFile(target, book.FileBook, body); err != nil {
			fmt.Fprintln(e.Err, "iris yearend:", err)
			return 1
		}
	}

	moved, refused, err := moveNewYearJournals(e, bookAbs, target, journals, openStart)
	if err != nil {
		fmt.Fprintf(e.Err, "iris yearend: %v\n", err)
		return 1
	}
	assets, err := carryHeldAssets(bookAbs, target, openStart)
	if err != nil {
		fmt.Fprintf(e.Err, "iris yearend: %v\n", err)
		return 1
	}
	if assets > 0 {
		fmt.Fprintf(e.Out, "Carried %d asset(s) still held.\n", assets)
	}
	if moved > 0 {
		fmt.Fprintf(e.Out, "Moved %d entr%s dated in FY %d from this book.\n", moved, plural(moved, "y", "ies"), fy+1)
	}

	// Last year's figures, for the new book's comparisons. A sealed
	// next year keeps the copy it was sealed with.
	if fresh || !closedFYsForBook(target)[fy+1] {
		// FiscalYearRange's end is the next year's first day; the file
		// covers through the year's last day, as the opening entry does.
		yearStart, yearEnd := book.FiscalYearRange(fy, startMonth)
		prior := accounting.PriorYearFromJournals(journals, chartAccounts(chart), fy, yearStart, yearEnd.AddDate(0, 0, -1))
		body, err := book.MarshalPriorYear(prior, cfg.Scale)
		if err == nil {
			err = writeBookFile(target, book.FilePriorYear, body)
		}
		if err != nil {
			fmt.Fprintf(e.Err, "iris yearend: write %s: %v\n", book.FilePriorYear, err)
			return 1
		}
	}

	rc := 0
	if hasEntry {
		rc = writeOpeningEntry(e, target, openingRel, content, fy, len(entry.Lines))
	} else {
		fmt.Fprintf(e.Out, "Nothing to carry — FY %d has no posted balances.\n", fy)
	}
	if refused > 0 {
		rc = 1
	}
	if rc != 0 {
		return rc
	}

	if !cloud {
		fmt.Fprintf(e.Out, "\nNext: work in %s from now on. Seal FY %d in this book when its filing is done.\n", target, fy)
		switch {
		case isLinkedID(cfg.BookID) && yearendCloudCopy == nil:
			fmt.Fprintln(e.Out, "Cloud skipped: the online edition of iris creates and syncs the cloud book.")
		case isLinkedID(cfg.BookID):
			fmt.Fprintln(e.Out, "Cloud skipped (--local): re-run without --local to create and sync the cloud book.")
		}
		return 0
	}
	return yearendCloudCopy(e, bookAbs, target, cfg, fy, createCloud)
}

// sameOpenings compares carried openings by value. allocation_policy names
// the release that calculated a position; another release of the same package
// policy computes the same result, so its version alone is no difference.
func sameOpenings(a, b []book.InventoryOpening) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if !holdings.SameCalculation(x.AllocationPolicy, y.AllocationPolicy) {
			return false
		}
		x.AllocationPolicy, y.AllocationPolicy = "", ""
		if !reflect.DeepEqual(x, y) {
			return false
		}
	}
	return true
}

// Refresh adds missing replay dependencies without replacing the successor's
// active selection, settings, local layer, or any existing snapshot identity.
func mergeOverlaySnapshots(source, target string) error {
	var pending []book.SeedFile
	var total int64
	count := 0
	err := filepath.WalkDir(filepath.Join(source, book.DirOverlayPackages), func(p string, d fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("snapshot source %s is not a regular file", p)
		}
		rel, err := filepath.Rel(source, p)
		if err != nil {
			return err
		}
		count++
		if count > 1024 {
			return fmt.Errorf("retained snapshot store exceeds 1024 files")
		}
		raw, err := readSnapshotFile(source, filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		total += int64(len(raw))
		if total > 64<<20 {
			return fmt.Errorf("retained snapshot store exceeds 64 MiB")
		}
		old, err := readSnapshotFile(target, filepath.ToSlash(rel))
		if err == nil {
			if !bytes.Equal(old, raw) {
				return fmt.Errorf("retained snapshot conflicts at %s", rel)
			}
			return nil
		}
		if !os.IsNotExist(err) {
			return err
		}
		pending = append(pending, book.SeedFile{Path: filepath.ToSlash(rel), Content: raw})
		return nil
	})
	if err != nil {
		return err
	}
	if err := checkOverlaySnapshotAdditions(target, pending); err != nil {
		return err
	}
	// Published-package metadata is the last visible commit marker.
	sort.SliceStable(pending, func(i, j int) bool {
		return filepath.Ext(pending[i].Path) != ".json" && filepath.Ext(pending[j].Path) == ".json"
	})
	for _, file := range pending {
		if err := writeImmutableSnapshot(target, file.Path, file.Content); err != nil {
			return err
		}
	}
	return nil
}

// countDatedFrom counts the journals dated on or after from.
func countDatedFrom(journals []book.Journal, from time.Time) int {
	n := 0
	for i := range journals {
		if !journals[i].Date.Before(from) {
			n++
		}
	}
	return n
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// defaultNextBookPath names the next book beside this one: the folder name
// with its year replaced ("acme-2025" → "acme-2026"), or the year appended.
func defaultNextBookPath(bookAbs string, fy, next int) string {
	base := filepath.Base(bookAbs)
	old := fmt.Sprint(fy)
	if i := strings.LastIndex(base, old); i >= 0 {
		base = base[:i] + fmt.Sprint(next) + base[i+len(old):]
	} else {
		base = fmt.Sprintf("%s-%d", base, next)
	}
	return filepath.Join(filepath.Dir(bookAbs), base)
}

// scaffoldNextBook creates the next year's book folder: its own local id,
// book.yaml with the year advanced, the rest of config/, the book-level
// guides, and the policy notes (all of notes/ and raw/ with --carry).
func scaffoldNextBook(bookAbs, target string, fiscalYear int, o nextBookOptions) error {
	if err := book.EnsureStandardDirs(target); err != nil {
		return err
	}
	localID, err := book.EnsureLocalID(target)
	if err != nil {
		return err
	}
	body, err := os.ReadFile(filepath.Join(bookAbs, book.FileBook))
	if err != nil {
		return err
	}
	config, err := book.NextYearConfig(body, localID, fiscalYear, clock.Now())
	if err != nil {
		return err
	}
	if err := writeBookFile(target, book.FileBook, config); err != nil {
		return err
	}
	if err := copyTree(bookAbs, target, book.DirConfig, func(rel string) bool {
		return rel != book.FileBook && rel != book.FileBalanceAssertions && rel != book.FilePriorYear
	}); err != nil {
		return err
	}
	for _, rel := range carriedRootFiles {
		if err := copyIfExists(bookAbs, target, rel); err != nil {
			return err
		}
	}
	// config/overlays/ was copied unchanged, so the same layer hashes this
	// user trusted for the current folder are trusted for the next one.
	for _, sha := range strings.Fields(trustedOverlaySHAs(bookAbs)) {
		if err := recordTrustedOverlay(target, sha); err != nil {
			return err
		}
	}
	if o.carryNotes {
		if err := copyTree(bookAbs, target, book.DirNotes, nil); err != nil {
			return err
		}
	} else {
		for _, rel := range carriedNotes {
			if err := copyIfExists(bookAbs, target, rel); err != nil {
				return err
			}
		}
	}
	if o.carryRaw {
		if err := copyTree(bookAbs, target, book.DirRaw, nil); err != nil {
			return err
		}
	}
	cfg, err := book.ParseConfigFile(filepath.Join(target, book.FileBook))
	if err != nil {
		return err
	}
	if _, err := book.InstallGuides(target, cfg.Language); err != nil {
		return err
	}
	return nil
}

// moveNewYearJournals moves every journal dated on or after openStart
// into the next book, under the canonical folder for its date, copying the
// raw files it cites. An opening-balance entry dated in the new year is
// removed rather than moved: the next book gets the generated one, and two
// would count every balance twice. A destination that already holds different bytes is left
// alone and reported; the entry stays here.
func moveNewYearJournals(e *env, bookAbs, target string, journals []book.Journal, openStart time.Time) (moved, refused int, err error) {
	for i := range journals {
		j := &journals[i]
		if j.Date.Before(openStart) {
			continue
		}
		rel := j.FilePath
		src := filepath.Join(bookAbs, filepath.FromSlash(rel))
		if j.HasTag(book.TagOpeningBalance) {
			if err := os.Remove(src); err != nil {
				return moved, refused, err
			}
			pruneEmptyDirs(filepath.Dir(src), filepath.Join(bookAbs, book.DirJournals))
			fmt.Fprintf(e.Out, "  removed %s (the next book carries its own opening entry)\n", rel)
			continue
		}
		body, err := os.ReadFile(src)
		if err != nil {
			return moved, refused, err
		}
		destRel := book.CanonicalJournalDir(j.Date.Time) + "/" + journalTail(rel)
		dest := filepath.Join(target, filepath.FromSlash(destRel))
		if existing, err := os.ReadFile(dest); err == nil && !bytes.Equal(existing, body) {
			fmt.Fprintf(e.Err, "  not moved: %s — the next book already has a different %s\n", rel, destRel)
			refused++
			continue
		}
		for _, a := range j.Attachments {
			if strings.HasPrefix(a.Path, book.DirRaw+"/") {
				if err := copyAttachment(bookAbs, target, a.Path); err != nil {
					return moved, refused, err
				}
			}
		}
		if err := writeBookFile(target, destRel, body); err != nil {
			return moved, refused, err
		}
		if err := os.Remove(src); err != nil {
			return moved, refused, err
		}
		pruneEmptyDirs(filepath.Dir(src), filepath.Join(bookAbs, book.DirJournals))
		fmt.Fprintf(e.Out, "  moved %s → %s\n", rel, destRel)
		moved++
	}
	return moved, refused, nil
}

// journalTail is a journal's path below its journals/YYYY-MM/ folder,
// deeper folders (auto/, vendor folders) kept. A journal outside a month
// folder keeps its whole path below journals/.
func journalTail(rel string) string {
	if _, _, ok := verdict.FolderMonth(rel); ok {
		return strings.SplitN(rel, "/", 3)[2]
	}
	return strings.TrimPrefix(rel, book.DirJournals+"/")
}

// carryHeldAssets copies each asset still held at openStart that the next
// book lacks. The copy drops acquisition_journal — the acquisition entry
// stays in this book, and nothing in the next book points back here.
func carryHeldAssets(bookAbs, target string, openStart time.Time) (int, error) {
	assets, err := loadAllAssets(bookAbs)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, a := range assets {
		if a.Disposal != nil && a.Disposal.Date.Before(openStart) {
			continue
		}
		rel, err := filepath.Rel(bookAbs, a.FilePath)
		if err != nil {
			return n, err
		}
		if fileExists(filepath.Join(target, rel)) {
			continue
		}
		body, err := os.ReadFile(a.FilePath)
		if err != nil {
			return n, err
		}
		if err := writeBookFile(target, filepath.ToSlash(rel), dropFrontmatterKey(body, "acquisition_journal")); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// dropFrontmatterKey removes a top-level single-line key from a markdown
// file's YAML frontmatter, leaving every other byte as it was.
func dropFrontmatterKey(body []byte, key string) []byte {
	lines := strings.SplitAfter(string(body), "\n")
	inFront := false
	for i, l := range lines {
		trimmed := strings.TrimRight(l, "\r\n")
		if trimmed == "---" {
			if inFront {
				break
			}
			inFront = i == 0
			continue
		}
		if inFront && strings.HasPrefix(trimmed, key+":") {
			return []byte(strings.Join(append(lines[:i:i], lines[i+1:]...), ""))
		}
	}
	return body
}

func writeBookFile(root, rel string, body []byte) error {
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	return os.WriteFile(abs, body, 0o644)
}

func copyIfExists(srcRoot, dstRoot, rel string) error {
	body, err := os.ReadFile(filepath.Join(srcRoot, filepath.FromSlash(rel)))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if fileExists(filepath.Join(dstRoot, filepath.FromSlash(rel))) {
		return nil
	}
	return writeBookFile(dstRoot, rel, body)
}

// copyAttachment copies a cited raw/ file into the next book under the
// citation's spelling (composed, as parsed), reading whichever spelling this
// book stores it under: a Mac or an older client may have stored it
// decomposed. A missing file is skipped, as copyIfExists skips it.
func copyAttachment(srcRoot, dstRoot, rel string) error {
	for _, spelling := range book.PathSpellings(rel) {
		body, err := os.ReadFile(filepath.Join(srcRoot, filepath.FromSlash(spelling)))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if fileExists(filepath.Join(dstRoot, filepath.FromSlash(rel))) {
			return nil
		}
		return writeBookFile(dstRoot, rel, body)
	}
	return nil
}

// copyTree copies the files under dir (book-relative) for which keep
// returns true (every file when keep is nil), skipping files the
// destination already has.
func copyTree(srcRoot, dstRoot, dir string, keep func(rel string) bool) error {
	base := filepath.Join(srcRoot, filepath.FromSlash(dir))
	return filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(srcRoot, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if keep != nil && !keep(rel) {
			return nil
		}
		return copyIfExists(srcRoot, dstRoot, rel)
	})
}

// pruneEmptyDirs removes dir and its empty parents up to (not including)
// stop, so moving a month's entries out doesn't leave empty folders.
func pruneEmptyDirs(dir, stop string) {
	for dir != stop && strings.HasPrefix(dir, stop) {
		if err := os.Remove(dir); err != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}
