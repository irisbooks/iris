package nextbook

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookedit"
	"github.com/irisbooks/iris/clock"
	"github.com/irisbooks/iris/overlay/lifecycle"
	"github.com/irisbooks/iris/validate/verdict"
)

// Result is what Apply did. With an error it holds what was done before it.
type Result struct {
	// Created is whether the next book's folder was made in this run.
	Created bool
	// Entries are the entries dated in the new year, in reading order.
	Entries []Entry
	// Assets counts the assets copied.
	Assets  int
	Opening OpeningOutcome
}

// Count is how many entries met the outcome.
func (r Result) Count(o EntryOutcome) int {
	n := 0
	for _, e := range r.Entries {
		if e.Outcome == o {
			n++
		}
	}
	return n
}

// Entry is one entry dated in the new year: From is its path in this year's
// book, To in the next one's (empty when removed).
type Entry struct {
	From, To string
	Outcome  EntryOutcome
}

// EntryOutcome is what became of an entry dated in the new year.
type EntryOutcome int

const (
	// EntryMoved: the next book holds it, and this one no longer does.
	EntryMoved EntryOutcome = iota
	// EntryRemoved: an opening entry, which the generated one replaces.
	EntryRemoved
	// EntryKept: it stays here, because the next book already has a
	// different file at its path.
	EntryKept
)

// OpeningOutcome is what became of the next book's opening entry.
type OpeningOutcome int

const (
	// OpeningNone: there is nothing to carry.
	OpeningNone OpeningOutcome = iota
	OpeningWritten
	OpeningUpdated
	OpeningUnchanged
)

// carriedRootFiles are the book-level guides every book carries: the
// agent's contract and the README travel with the business, not the year.
var carriedRootFiles = []string{book.FileAgents, book.FileClaude, book.FileLLMGuide, "README.md", ".gitignore"}

// carriedNotes are the book-wide policy notes carried by default; the rest
// of notes/ (parse caches, working notes) is the old year's.
var carriedNotes = []string{book.FileDecisions, book.FileWorkflow, book.FileTodos, book.FileQuestions}

// Apply creates or refreshes the next year's book.
func (p *Plan) Apply() (Result, error) {
	var res Result
	cfg, fy, target := p.Config, p.FiscalYear, p.Target
	if p.Fresh {
		if err := p.scaffold(); err != nil {
			return res, fmt.Errorf("create %s: %w", target, err)
		}
		res.Created = true
	} else {
		if err := lifecycle.CopyStore(p.Source, target); err != nil {
			return res, err
		}
		if _, err := book.InstallGuides(target, p.Next.Language); err != nil {
			return res, fmt.Errorf("install book guides: %w", err)
		}
	}
	// A sealed next year keeps the figures it was sealed with.
	open := p.Fresh || !p.Host.Sealed(target)[fy+1]

	if cfg.BookID != "" && open {
		body, err := os.ReadFile(filepath.Join(target, book.FileBook))
		if err != nil {
			return res, err
		}
		if body, err = bookedit.WithOpeningInventory(body, p.OpeningInventory); err != nil {
			return res, err
		}
		if err = writeRecord(target, book.FileBook, body); err != nil {
			return res, err
		}
	}

	var err error
	if res.Entries, err = p.moveJournals(); err != nil {
		return res, err
	}
	if res.Assets, err = p.carryAssets(); err != nil {
		return res, err
	}

	// Last year's figures, for the new book's comparisons.
	if open {
		// FiscalYearRange's end is the next year's first day; the file
		// covers through the year's last day, as the opening entry does.
		start, end := book.FiscalYearRange(fy, cfg.StartMonth())
		var accounts []book.Account
		if p.Chart != nil {
			accounts = p.Chart.Accounts
		}
		prior := accounting.PriorYearFromJournals(p.Journals, accounts, fy, start, end.AddDate(0, 0, -1))
		body, err := book.MarshalPriorYear(prior, cfg.Scale)
		if err == nil {
			err = writeRecord(target, book.FilePriorYear, body)
		}
		if err != nil {
			return res, fmt.Errorf("write %s: %w", book.FilePriorYear, err)
		}
	}

	if p.HasOpening {
		res.Opening, err = p.writeOpening()
	}
	return res, err
}

// writeOpening writes or refreshes the opening entry. A sealed FY fy+1 keeps
// its entry exactly as filed: a difference is refused, never rewritten. New
// refuses it too; this asks again, just before the write.
func (p *Plan) writeOpening() (OpeningOutcome, error) {
	existing, err := os.ReadFile(filepath.Join(p.Target, filepath.FromSlash(p.OpeningPath)))
	exists := err == nil
	if exists && bytes.Equal(existing, p.OpeningContent) {
		return OpeningUnchanged, nil
	}
	if p.Host.Sealed(p.Target)[p.FiscalYear+1] {
		return OpeningNone, &Refusal{Reason: sealedOpeningRefusal(exists, p.OpeningPath, p.FiscalYear)}
	}
	if err := writeRecord(p.Target, p.OpeningPath, p.OpeningContent); err != nil {
		return OpeningNone, fmt.Errorf("write %s: %w", p.OpeningPath, err)
	}
	if exists {
		return OpeningUpdated, nil
	}
	return OpeningWritten, nil
}

// scaffold creates the next year's book folder: its own local id,
// book.yaml with the year advanced, the rest of config/, the book-level
// guides, and the policy notes (all of notes/ and raw/ with --carry).
func (p *Plan) scaffold() error {
	source, target := p.Source, p.Target
	if err := book.EnsureStandardDirs(target); err != nil {
		return err
	}
	localID, err := book.EnsureLocalID(target)
	if err != nil {
		return err
	}
	body, err := os.ReadFile(filepath.Join(source, book.FileBook))
	if err != nil {
		return err
	}
	config, err := bookedit.NextYearConfig(body, localID, p.FiscalYear+1, clock.Now())
	if err != nil {
		return err
	}
	if err := writeRecord(target, book.FileBook, config); err != nil {
		return err
	}
	if err := copyTree(source, target, book.DirConfig, func(rel string) bool {
		return rel != book.FileBook && rel != book.FileBalanceAssertions && rel != book.FilePriorYear
	}); err != nil {
		return err
	}
	for _, rel := range carriedRootFiles {
		if err := copyIfExists(source, target, rel); err != nil {
			return err
		}
	}
	// config/overlays/ was copied unchanged, so the same layer hashes this
	// user trusted for the current folder are trusted for the next one.
	if err := p.Host.CopyTrust(source, target); err != nil {
		return err
	}
	if p.CarryNotes {
		if err := copyTree(source, target, book.DirNotes, nil); err != nil {
			return err
		}
	} else {
		for _, rel := range carriedNotes {
			if err := copyIfExists(source, target, rel); err != nil {
				return err
			}
		}
	}
	if p.CarryRaw {
		if err := copyTree(source, target, book.DirRaw, nil); err != nil {
			return err
		}
	}
	_, err = book.InstallGuides(target, p.Config.Language)
	return err
}

// moveJournals moves every journal dated in the new year into the next book,
// under the canonical folder for its date, copying the raw files it cites. An
// opening-balance entry dated in the new year is removed rather than moved:
// the next book gets the generated one, and two would count every balance
// twice. A destination that already holds different bytes is left alone; the
// entry stays here.
func (p *Plan) moveJournals() ([]Entry, error) {
	var out []Entry
	remove := func(src string) error {
		if err := os.Remove(src); err != nil {
			return err
		}
		pruneEmptyDirs(filepath.Dir(src), filepath.Join(p.Source, book.DirJournals))
		return nil
	}
	for i := range p.Journals {
		j := &p.Journals[i]
		if j.Date.Before(p.OpenStart) {
			continue
		}
		rel := j.FilePath
		src := filepath.Join(p.Source, filepath.FromSlash(rel))
		if j.HasTag(book.TagOpeningBalance) {
			if err := remove(src); err != nil {
				return out, err
			}
			out = append(out, Entry{From: rel, Outcome: EntryRemoved})
			continue
		}
		body, err := os.ReadFile(src)
		if err != nil {
			return out, err
		}
		destRel := book.CanonicalJournalDir(j.Date.Time) + "/" + journalTail(rel)
		if existing, err := os.ReadFile(filepath.Join(p.Target, filepath.FromSlash(destRel))); err == nil && !bytes.Equal(existing, body) {
			out = append(out, Entry{From: rel, To: destRel, Outcome: EntryKept})
			continue
		}
		for _, a := range j.Attachments {
			if strings.HasPrefix(a.Path, book.DirRaw+"/") {
				if err := copyAttachment(p.Source, p.Target, a.Path); err != nil {
					return out, err
				}
			}
		}
		if err := writeRecord(p.Target, destRel, body); err != nil {
			return out, err
		}
		if err := remove(src); err != nil {
			return out, err
		}
		out = append(out, Entry{From: rel, To: destRel, Outcome: EntryMoved})
	}
	return out, nil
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

// carryAssets copies each asset still held on the new year's first day that
// the next book lacks. The copy drops acquisition_journal — the acquisition
// entry stays in this book, and nothing in the next book points back here.
func (p *Plan) carryAssets() (int, error) {
	n := 0
	for _, a := range p.Assets {
		if a.Disposal != nil && a.Disposal.Date.Before(p.OpenStart) {
			continue
		}
		rel, err := filepath.Rel(p.Source, a.FilePath)
		if err != nil {
			return n, err
		}
		if fileExists(filepath.Join(p.Target, rel)) {
			continue
		}
		body, err := os.ReadFile(a.FilePath)
		if err != nil {
			return n, err
		}
		if err := writeRecord(p.Target, filepath.ToSlash(rel), dropFrontmatterKey(body, "acquisition_journal")); err != nil {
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

// writeRecord writes one of the next book's records durably: a moved entry
// is removed from this book right after.
func writeRecord(root, rel string, body []byte) error {
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	return book.WriteFileAtomic(abs, body)
}

// copyBody writes a copy of a file this book keeps.
func copyBody(root, rel string, body []byte) error {
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	return os.WriteFile(abs, body, 0o644)
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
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
	return copyBody(dstRoot, rel, body)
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
		return copyBody(dstRoot, rel, body)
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
