package nextbook

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/internal/atomicfile"
)

// carriedFiles are the files a new book starts with a copy of,
// book-relative. One this book lacks may be among them.
func (p *Plan) carriedFiles() ([]string, error) {
	files, err := filesUnder(p.Source, book.DirConfig)
	if err != nil {
		return nil, err
	}
	out := append([]string(nil), carriedRootFiles...)
	for _, rel := range files {
		if rel != book.FileBook && rel != book.FileBalanceAssertions && rel != book.FilePriorYear {
			out = append(out, rel)
		}
	}
	for _, dir := range []struct {
		name    string
		all     bool
		without []string
	}{{book.DirNotes, p.CarryNotes, carriedNotes}, {book.DirRaw, p.CarryRaw, nil}} {
		if !dir.all {
			out = append(out, dir.without...)
			continue
		}
		if files, err = filesUnder(p.Source, dir.name); err != nil {
			return nil, err
		}
		out = append(out, files...)
	}
	return out, nil
}

// filesUnder lists what is in the folder dir of the book at root that isn't
// a folder, book-relative.
func filesUnder(root, dir string) ([]string, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out []string
	err = fs.WalkDir(r.FS(), dir, func(rel string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err == nil && !d.IsDir() {
			out = append(out, rel)
		}
		return err
	})
	return out, err
}

// checkFiles refuses, before either book changes, what Apply would stop at
// halfway: a file to copy that is a link out of this book or no regular file,
// and a linked folder in the next book where something is to be written.
func (p *Plan) checkFiles() error {
	source, err := os.OpenRoot(p.Source)
	if err != nil {
		return refuse("%v", err)
	}
	defer source.Close()
	var copies []string
	writes := []string{book.FileBook, p.OpeningPath}
	if p.Fresh {
		if copies, err = p.carriedFiles(); err != nil {
			return refuse("%v", err)
		}
	}
	for i := range p.Journals {
		j := &p.Journals[i]
		if j.Date.Before(p.OpenStart) || j.HasTag(book.TagOpeningBalance) {
			continue
		}
		writes = append(writes, movedPath(j))
		for _, cited := range citedRaw(j) {
			copies = append(copies, book.PathSpellings(cited)...)
			writes = append(writes, cited)
		}
	}
	for _, a := range p.Assets {
		if rel, err := filepath.Rel(p.Source, a.FilePath); err == nil {
			writes = append(writes, filepath.ToSlash(rel))
		}
	}
	for _, rel := range copies {
		info, err := source.Stat(filepath.FromSlash(rel))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			var sys *fs.PathError
			if errors.As(err, &sys) {
				err = sys.Err
			}
			return refuse("%s can't be copied into the next year's book: %v. A link must stay inside this book; replace it with the file itself.", rel, err)
		}
		if !info.Mode().IsRegular() {
			return refuse("%s can't be copied into the next year's book: it is not a regular file.", rel)
		}
	}
	for _, rel := range writes {
		dir, _, err := atomicfile.OpenParent(p.Target, rel, false)
		if err == nil {
			dir.Close()
		} else if !errors.Is(err, fs.ErrNotExist) {
			return refuse("%s can't be written in %s: %v", rel, p.Target, err)
		}
	}
	return nil
}
