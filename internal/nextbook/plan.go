// Package nextbook makes the next year's book from a year's closing: a
// standalone folder carrying the config, the guides and policy notes, the
// assets still held, and the opening-balances journal (accounting/yearend).
// Entries already dated in the new year move over.
//
// New works out a Plan and writes nothing, which is all a preview needs;
// Apply carries it out. Neither knows about the cloud: a linked book's cloud
// copy is the caller's.
package nextbook

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/irisbooks/iris/accounting/holdings"
	"github.com/irisbooks/iris/accounting/yearend"
	"github.com/irisbooks/iris/analytics"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
	"github.com/irisbooks/iris/clock"
)

// Request is the year being closed, as its book was read, and what the next
// year's book should be.
type Request struct {
	// Source is this year's book folder. Target is the next year's: one that
	// doesn't exist or is empty is created, the FY FiscalYear+1 book is
	// refreshed. Empty means beside Source, named after it and the new year.
	Source, Target string
	Config         book.Config
	// Chart is nil for a chartless book.
	Chart *book.ChartOfAccounts
	// Journals carry book-relative file paths; Assets carry paths under
	// Source.
	Journals []book.Journal
	Assets   []book.Asset
	// FiscalYear is the year being closed. Opening is the entry that opens
	// the next one (yearend.Close); HasOpening is false when there is
	// nothing to carry.
	FiscalYear int
	Opening    book.Journal
	HasOpening bool
	// CarryNotes and CarryRaw copy all of notes/ and raw/ into a new book.
	CarryNotes, CarryRaw bool
	Host                 Host
}

// Host is what a plan asks of the program it runs in: how the book's
// packages resolve, what the user trusts, and what the last sync recorded.
type Host struct {
	// PolicyOpenings are the positions the book's packages carry forward
	// by their own policy.
	PolicyOpenings func(root string, cfg book.Config, journals []book.Journal) ([]book.InventoryOpening, error)
	// Sealed are the fiscal years of the book at root that take no writes.
	Sealed func(root string) map[int]bool
	// CopyTrust trusts, in the book at to, the local package layers trusted
	// in the book at from.
	CopyTrust func(from, to string) error
}

// Plan is what Apply would do, worked out without changing either book.
type Plan struct {
	Request // Source and Target are absolute
	// Fresh is whether Target is created rather than refreshed. Next is the
	// existing book's config when it isn't.
	Fresh bool
	Next  book.Config
	// OpenStart is the new year's first day.
	OpenStart time.Time
	// OpeningPath is where the opening entry goes, book-relative, and
	// OpeningContent its bytes, nil when there is nothing to carry.
	OpeningPath    string
	OpeningContent []byte
	// OpeningInventory are the acquisition lots and pools the next book
	// starts from.
	OpeningInventory []book.InventoryOpening
	// JournalsToMove counts the entries dated in the new year that move to
	// the next book; UnpostedDrafts this year's drafts, which the opening
	// leaves out.
	JournalsToMove, UnpostedDrafts int
	// JournalsToRemove are the opening entries dated in the new year that the
	// generated one replaces, book-relative.
	JournalsToRemove []string
}

// Refusal is a reason the next year's book can't be made as asked. Usage
// marks one the request itself causes, such as a target that isn't the next
// year's book.
type Refusal struct {
	Usage  bool
	Reason string
}

func (r *Refusal) Error() string { return r.Reason }

func refuse(format string, a ...any) error { return &Refusal{Reason: fmt.Sprintf(format, a...)} }

func refuseRequest(format string, a ...any) error {
	return &Refusal{Usage: true, Reason: fmt.Sprintf(format, a...)}
}

// New works out the next year's book. It writes nothing, and every reason it
// stops for is a *Refusal.
func New(r Request) (*Plan, error) {
	cfg, journals, fy := r.Config, r.Journals, r.FiscalYear
	source, err := filepath.Abs(r.Source)
	if err != nil {
		return nil, refuse("%v", err)
	}
	target := r.Target
	if target == "" {
		target = defaultPath(source, fy, fy+1)
	}
	if target, err = filepath.Abs(target); err != nil {
		return nil, refuse("%v", err)
	}
	if target == source || strings.HasPrefix(target, source+string(filepath.Separator)) {
		return nil, refuseRequest("the next year's book must be its own folder, not %s.", target)
	}

	fresh := !book.IsBook(target)
	var next book.Config
	if fresh {
		if entries, err := os.ReadDir(target); err == nil && len(entries) > 0 {
			return nil, refuseRequest("%s exists and is not an IrisBooks book; choose another folder with --to.", target)
		}
	} else {
		next, err = book.ParseConfigFile(filepath.Join(target, book.FileBook))
		if err != nil {
			return nil, refuseRequest("parse %s: %v", filepath.Join(target, book.FileBook), err)
		}
		if next.IsArchive() || next.FiscalYear != fy+1 {
			return nil, refuseRequest("%s is not the FY %d book (its book.yaml says fiscal_year %d).", target, fy+1, next.FiscalYear)
		}
	}

	if !fresh && (next.Currency != cfg.Currency || next.Scale != cfg.Scale || next.StartMonth() != cfg.StartMonth()) {
		return nil, refuseRequest("target currency, scale and fiscal start month must match this book")
	}
	startMonth := cfg.StartMonth()
	openStart, openEnd := book.FiscalYearRange(fy+1, startMonth)
	openingRel := openingPath(openStart)

	// Entries dated past FY fy+1 are misdated for this book, and the FY
	// fy+1 book can't hold them either.
	if n := countDatedFrom(journals, openEnd); n > 0 {
		return nil, refuseRequest("this book has %d entr%s dated after FY %d, which the FY %d book can't hold. Fix their dates first.", n, plural(n, "y", "ies"), fy+1, fy+1)
	}
	var content []byte
	if r.HasOpening {
		if content, err = book.SerializeJournal(r.Opening, cfg.Scale, cfg.UnitTable()); err != nil {
			return nil, refuse("serialize: %v", err)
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
	var openings []book.InventoryOpening
	hasUnits = hasUnits || len(cfg.OpeningInventory) > 0
	if hasUnits && cfg.BookID != "" {
		if r.Chart == nil {
			return nil, refuse("acquisition opening: %s is missing", book.FileChart)
		}
		analyticsCfg := cfg
		analyticsCfg.FiscalYear = fy
		data, err := analytics.Compile(analytics.Input{Books: []analytics.Book{{Config: analyticsCfg, Chart: *r.Chart, Journals: closing}}, Currency: cfg.Currency, Scale: cfg.Scale, GeneratedAt: clock.Now()})
		if err != nil {
			return nil, refuse("acquisition opening: %v", err)
		}
		openings = data.Openings[cfg.BookID]
		policyOpenings, err := r.Host.PolicyOpenings(source, analyticsCfg, closing)
		if err != nil {
			return nil, refuse("%v", err)
		}
		// Policy openings preserve source carrying value and a separate rounded
		// allocation basis. Replace only their explicitly selected positions.
		for _, policy := range policyOpenings {
			kept := openings[:0]
			for _, existing := range openings {
				if existing.Account != policy.Account || existing.Unit != policy.Unit {
					kept = append(kept, existing)
				}
			}
			openings = append(kept, policy)
		}
		sort.Slice(openings, func(i, j int) bool {
			a, b := openings[i], openings[j]
			if a.Account != b.Account {
				return a.Account < b.Account
			}
			return a.Unit < b.Unit
		})
	}

	// A sealed next year takes no writes: its opening entry stays as filed
	// and nothing moves in (the cloud would refuse the entries while this
	// book's sync removed them). Checked before touching either book.
	if !fresh && r.Host.Sealed(target)[fy+1] {
		if !sameOpenings(next.OpeningInventory, openings) {
			return nil, refuse("sealed successor acquisition basis differs; reopen it before refreshing")
		}
		if r.HasOpening {
			if existing, err := book.ReadFileUpTo(filepath.Join(target, filepath.FromSlash(openingRel)), booktext.MaxJournalBytes); err != nil || !bytes.Equal(existing, content) {
				return nil, &Refusal{Reason: sealedOpeningRefusal(err == nil, openingRel, fy)}
			}
		}
		if n := countDatedFrom(journals, openStart); n > 0 {
			return nil, refuse("FY %d is sealed, so the %d entr%s dated in it stay%s here. Reopen FY %d in its book, or re-date them.", fy+1, n, plural(n, "y", "ies"), plural(n, "s", ""), fy+1)
		}
	}

	r.Source, r.Target = source, target
	p := &Plan{
		Request: r, Fresh: fresh, Next: next, OpenStart: openStart,
		OpeningPath: openingRel, OpeningContent: content, OpeningInventory: openings,
		UnpostedDrafts: yearend.UnpostedDrafts(journals, book.FiscalYearLastDay(fy, startMonth)),
	}
	for i := range journals {
		if p.replaced(&journals[i]) {
			p.JournalsToRemove = append(p.JournalsToRemove, journals[i].FilePath)
		}
	}
	p.JournalsToMove = countDatedFrom(journals, openStart) - len(p.JournalsToRemove)
	if err := p.checkFiles(); err != nil {
		return nil, err
	}
	return p, nil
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

// defaultPath names the next book beside this one: the folder name
// with its year replaced ("acme-2025" → "acme-2026"), or the year appended.
func defaultPath(source string, fy, next int) string {
	base := filepath.Base(source)
	old := fmt.Sprint(fy)
	if i := strings.LastIndex(base, old); i >= 0 {
		base = base[:i] + fmt.Sprint(next) + base[i+len(old):]
	} else {
		base = fmt.Sprintf("%s-%d", base, next)
	}
	return filepath.Join(filepath.Dir(source), base)
}

// openingPath is the deterministic path of a fiscal year's
// opening-balances entry: the canonical folder of the year's first day.
// The "0000-" prefix sorts it first within the month.
func openingPath(openStart time.Time) string {
	return book.CanonicalJournalDir(openStart) + "/0000-opening-balances.md"
}

// sealedOpeningRefusal says why a closed FY fy+1 keeps its opening entry as
// filed, and what to do about a difference.
func sealedOpeningRefusal(exists bool, rel string, fy int) string {
	if !exists {
		return fmt.Sprintf("FY %d is closed and has no opening-balances entry; run `iris reopen` in the FY %d book first if you really want to add one.", fy+1, fy+1)
	}
	return fmt.Sprintf("FY %d's closing balances no longer match FY %d's opening entry (%s).\n", fy, fy+1, rel) +
		fmt.Sprintf("FY %d is closed, so the entry stays as filed. Either:\n", fy+1) +
		"  - book the difference as a prior-period correction in the current period, or\n" +
		fmt.Sprintf("  - run `iris reopen` in the FY %d book, re-run `iris yearend` here, review, and re-seal.", fy+1)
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
