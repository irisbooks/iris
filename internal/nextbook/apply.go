package nextbook

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookedit"
	"github.com/irisbooks/iris/book/booktext"
	"github.com/irisbooks/iris/clock"
	"github.com/irisbooks/iris/internal/atomicfile"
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
		body, err := book.ReadFileUpTo(filepath.Join(target, book.FileBook), booktext.MaxConfigBytes)
		if err != nil {
			return res, err
		}
		if body, err = bookedit.WithOpeningInventory(body, p.OpeningInventory); err != nil {
			return res, err
		}
		if err = book.WriteRecord(target, book.FileBook, body); err != nil {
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
			err = book.WriteRecord(target, book.FilePriorYear, body)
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
	existing, err := book.ReadFileUpTo(filepath.Join(p.Target, filepath.FromSlash(p.OpeningPath)), booktext.MaxJournalBytes)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return OpeningNone, err
	}
	exists := err == nil
	if exists && bytes.Equal(existing, p.OpeningContent) {
		return OpeningUnchanged, nil
	}
	if p.Host.Sealed(p.Target)[p.FiscalYear+1] {
		return OpeningNone, &Refusal{Reason: sealedOpeningRefusal(exists, p.OpeningPath, p.FiscalYear)}
	}
	if err := book.WriteRecord(p.Target, p.OpeningPath, p.OpeningContent); err != nil {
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
	body, err := book.ReadFileUpTo(filepath.Join(source, book.FileBook), booktext.MaxConfigBytes)
	if err != nil {
		return err
	}
	config, err := bookedit.NextYearConfig(body, localID, p.FiscalYear+1, clock.Now())
	if err != nil {
		return err
	}
	if err := book.WriteRecord(target, book.FileBook, config); err != nil {
		return err
	}
	carried, err := p.carriedFiles()
	if err != nil {
		return err
	}
	for _, rel := range carried {
		if err := copyIfExists(source, target, rel); err != nil {
			return err
		}
	}
	// config/overlays/ was copied unchanged, so the same layer hashes this
	// user trusted for the current folder are trusted for the next one.
	if err := p.Host.CopyTrust(source, target); err != nil {
		return err
	}
	_, err = book.InstallGuides(target, p.Config.Language)
	return err
}

// moveJournals moves every journal dated in the new year into the next book,
// under the canonical folder for its date, copying the raw files it cites. An
// opening entry the generated one replaces is removed instead (replaced). A
// destination that already holds different bytes is left alone; the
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
		if p.replaced(j) {
			if err := remove(src); err != nil {
				return out, err
			}
			out = append(out, Entry{From: rel, Outcome: EntryRemoved})
			continue
		}
		body, err := readSource(p.Source, rel)
		if err != nil {
			return out, err
		}
		destRel := movedPath(j)
		existing, err := book.ReadFileUpTo(filepath.Join(p.Target, filepath.FromSlash(destRel)), booktext.MaxJournalBytes)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return out, err
		}
		if err == nil && !bytes.Equal(existing, body) {
			out = append(out, Entry{From: rel, To: destRel, Outcome: EntryKept})
			continue
		}
		for _, cited := range citedRaw(j) {
			if err := copyAttachment(p.Source, p.Target, cited); err != nil {
				return out, err
			}
		}
		if err := book.WriteRecord(p.Target, destRel, body); err != nil {
			return out, err
		}
		if err := remove(src); err != nil {
			return out, err
		}
		out = append(out, Entry{From: rel, To: destRel, Outcome: EntryMoved})
	}
	return out, nil
}

// replaced reports whether the generated opening entry takes the place of j,
// an opening-balance entry dated in the new year: with both, the next book
// would count every balance twice. When there is nothing to carry no entry is
// generated, so j is the only record of those balances and moves as any other.
func (p *Plan) replaced(j *book.Journal) bool {
	return p.HasOpening && !j.Date.Before(p.OpenStart) && j.HasTag(book.TagOpeningBalance)
}

// movedPath is where a journal dated in the new year goes in the next book.
func movedPath(j *book.Journal) string {
	return book.CanonicalJournalDir(j.Date.Time) + "/" + journalTail(j.FilePath)
}

// citedRaw are the raw/ files a journal cites. "raw/../x" is not one.
func citedRaw(j *book.Journal) []string {
	var out []string
	for _, a := range j.Attachments {
		if rel := path.Clean(a.Path); strings.HasPrefix(rel, book.DirRaw+"/") {
			out = append(out, rel)
		}
	}
	return out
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
		body, err := readSource(p.Source, filepath.ToSlash(rel))
		if err != nil {
			return n, err
		}
		if err := book.WriteRecord(p.Target, filepath.ToSlash(rel), dropFrontmatterKey(body, "acquisition_journal")); err != nil {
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

// copyBody writes a copy of a file this book keeps, which the next book
// doesn't have. Like book.WriteRecord it goes through no link.
func copyBody(root, rel string, body []byte) error {
	dir, name, err := atomicfile.OpenParent(root, rel, true)
	if err != nil {
		return err
	}
	defer dir.Close()
	f, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(body)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// readSource reads a file of this year's book. The book may be someone
// else's, and what is read goes into the next one, so a link that leaves the
// book is refused; one to another of its files is read.
func readSource(root, rel string) ([]byte, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	name := filepath.FromSlash(rel)
	info, err := dir.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", rel)
	}
	return dir.ReadFile(name)
}

func copyIfExists(srcRoot, dstRoot, rel string) error {
	if fileExists(filepath.Join(dstRoot, filepath.FromSlash(rel))) {
		return nil
	}
	body, err := readSource(srcRoot, rel)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return copyBody(dstRoot, rel, body)
}

// copyAttachment copies a cited raw/ file into the next book under the
// citation's spelling (composed, as parsed), reading whichever spelling this
// book stores it under: a Mac or an older client may have stored it
// decomposed. A missing file is skipped, as copyIfExists skips it.
func copyAttachment(srcRoot, dstRoot, rel string) error {
	for _, spelling := range book.PathSpellings(rel) {
		body, err := readSource(srcRoot, spelling)
		if errors.Is(err, fs.ErrNotExist) {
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
