package book

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/irisbooks/iris/book/booktext"
	"github.com/irisbooks/iris/internal/bykey"
)

// What one read of a book takes in at most. A book covers one year, so these
// only stop a folder that isn't one.
const (
	maxSnapshotFiles = 100_000
	maxSnapshotBytes = 512 << 20
	// maxDocumentBytes bounds a raw/ document, read to check its hash, and a
	// recorded result.
	maxDocumentBytes = 16 << 20
)

// NotBookError is a folder without config/book.yaml.
type NotBookError struct{ Path string }

func (e *NotBookError) Error() string {
	return fmt.Sprintf("%s is not an IrisBooks book (missing %s)", e.Path, FileBook)
}

// ChangedError is a file that changed while the book was being read.
type ChangedError struct{ Path string }

func (e *ChangedError) Error() string {
	return e.Path + " changed while the book was being read; run the command again"
}

type missingFileError struct{ path string }

func (e *missingFileError) Error() string { return e.path + " is missing" }
func (*missingFileError) Unwrap() error   { return fs.ErrNotExist }

// Record is one Markdown record of a book: its book-relative path and either
// its bytes or why they can't be read.
type Record struct {
	Path string
	Raw  []byte
	Err  error
}

// Snapshot is a book's files as one read found them. Every command that
// calculates from a book reads it through one, so they agree on which files
// are the book's: those that sync (IsSyncable), real files inside the folder.
type Snapshot struct {
	Root    string
	dirs    []string
	records []Record
	files   map[string][]byte // a nil value is a file that wasn't there
	size    int64
}

// ReadSnapshot reads config/book.yaml and the records under dirs
// (DirJournals, DirAssets, ...). A record that can't be read doesn't stop it:
// it is in Records with its error, and Err returns the first.
func ReadSnapshot(root string, dirs ...string) (*Snapshot, error) {
	s, err := readSnapshot(root, dirs)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, &NotBookError{root}
	}
	if err != nil {
		return nil, err
	}
	if _, err := s.Read(FileBook); errors.Is(err, fs.ErrNotExist) {
		return nil, &NotBookError{root}
	} else if err != nil {
		return nil, err
	}
	return s, nil
}

// readSnapshot is ReadSnapshot for a folder that may have no book.yaml.
func readSnapshot(root string, dirs []string) (*Snapshot, error) {
	s := &Snapshot{Root: root, dirs: dirs, files: map[string][]byte{}}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	err = walkRecords(dir, dirs, func(rel string, link bool) error {
		if len(s.records) >= maxSnapshotFiles {
			return fmt.Errorf("the book has more than %d records", maxSnapshotFiles)
		}
		if link {
			s.records = append(s.records, Record{Path: rel, Err: &booktext.ParseError{Path: rel, Err: errors.New("a book's records must be real files and folders, not links")}})
			return nil
		}
		raw, err := s.capture(dir, rel)
		if errors.Is(err, fs.ErrNotExist) {
			return nil // removed since it was listed, so no longer the book's
		}
		if errors.Is(err, errSnapshotSize) {
			return err
		}
		s.records = append(s.records, Record{Path: rel, Raw: raw, Err: err})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

var errSnapshotSize = fmt.Errorf("the book's files exceed %d MiB", maxSnapshotBytes>>20)

// Records returns the records under dir, in path order folder by folder.
func (s *Snapshot) Records(dir string) []Record {
	var out []Record
	for _, r := range s.records {
		if r.Path == dir || strings.HasPrefix(r.Path, dir+"/") {
			out = append(out, r)
		}
	}
	return out
}

// Err is the first record's that can't be read.
func (s *Snapshot) Err() error {
	for _, r := range s.records {
		if r.Err != nil {
			return r.Err
		}
	}
	return nil
}

// Read returns another of the book's files and adds it to the snapshot. The
// error is fs.ErrNotExist when the book has none, which Verify checks too.
func (s *Snapshot) Read(rel string) ([]byte, error) {
	if raw, ok := s.files[rel]; ok {
		if raw == nil {
			return nil, &missingFileError{rel}
		}
		return raw, nil
	}
	dir, err := os.OpenRoot(s.Root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	raw, err := s.capture(dir, rel)
	if errors.Is(err, fs.ErrNotExist) {
		s.files[rel] = nil
	}
	return raw, err
}

// Files are the bytes read so far by book-relative path. A file Read looked
// for and didn't find is nil.
func (s *Snapshot) Files() map[string][]byte { return s.files }

// Verify reads the book again and returns a ChangedError if a file was
// edited, added or removed since, so a result never mixes two states of it.
func (s *Snapshot) Verify() error {
	dir, err := os.OpenRoot(s.Root)
	if err != nil {
		return err
	}
	defer dir.Close()
	for rel, before := range bykey.All(s.files) {
		now, err := readBookFile(dir, rel)
		if before == nil && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || before == nil || !bytes.Equal(before, now) {
			return &ChangedError{rel}
		}
	}
	listed := map[string]bool{}
	for _, r := range s.records {
		listed[r.Path] = true
	}
	return walkRecords(dir, s.dirs, func(rel string, _ bool) error {
		if !listed[rel] {
			return &ChangedError{rel}
		}
		return nil
	})
}

func (s *Snapshot) capture(dir *os.Root, rel string) ([]byte, error) {
	raw, err := readBookFile(dir, rel)
	if err != nil {
		return nil, err
	}
	if s.size += int64(len(raw)); s.size > maxSnapshotBytes {
		return nil, errSnapshotSize
	}
	s.files[rel] = raw
	return raw, nil
}

// walkRecords visits the syncable Markdown files under dirs, and any link
// that stands where one or a folder of them would be.
func walkRecords(dir *os.Root, dirs []string, visit func(rel string, link bool) error) error {
	for _, base := range dirs {
		// A book with no entries yet has no folder: empty ones don't sync.
		info, err := dir.Lstat(base)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			if err := visit(base, true); err != nil {
				return err
			}
			continue
		}
		if !info.IsDir() {
			return fmt.Errorf("%s must be a folder", base)
		}
		err = fs.WalkDir(dir.FS(), base, func(rel string, entry fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if rel != base && IsLocalNoise(entry.Name()) {
					return fs.SkipDir
				}
				return nil
			}
			if entry.Type()&fs.ModeSymlink != 0 {
				if !IsLocalNoise(entry.Name()) {
					return visit(rel, true)
				}
				return nil
			}
			if !strings.HasSuffix(rel, ".md") || !IsSyncable(rel) {
				return nil
			}
			return visit(rel, false)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// readBookFile reads a regular file inside the book, up to the size its kind
// may have. The result is never nil without an error.
func readBookFile(dir *os.Root, rel string) ([]byte, error) {
	limit, tooLarge := int64(booktext.MaxConfigBytes), ErrConfigTooLarge
	switch {
	case strings.HasPrefix(rel, DirJournals+"/"):
		limit, tooLarge = booktext.MaxJournalBytes, ErrJournalTooLarge
	case strings.HasPrefix(rel, DirRaw+"/"), strings.HasPrefix(rel, DirFilings+"/"):
		limit, tooLarge = maxDocumentBytes, errDocumentTooLarge
	}
	name := filepath.FromSlash(rel)
	// Checked before opening: opening a named pipe would wait for a writer.
	info, err := dir.Stat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, &missingFileError{rel}
	}
	if err != nil {
		return nil, &booktext.ParseError{Path: rel, Err: err}
	}
	if !info.Mode().IsRegular() {
		return nil, &booktext.ParseError{Path: rel, Err: errors.New("must be a regular file")}
	}
	if info.Size() > limit {
		return nil, &booktext.ParseError{Path: rel, Err: fmt.Errorf("%w (%d bytes, limit %d)", tooLarge, info.Size(), limit)}
	}
	f, err := dir.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, &missingFileError{rel}
	}
	if err != nil {
		return nil, &booktext.ParseError{Path: rel, Err: err}
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, &booktext.ParseError{Path: rel, Err: err}
	}
	if int64(len(raw)) > limit {
		return nil, &booktext.ParseError{Path: rel, Err: fmt.Errorf("%w (limit %d)", tooLarge, limit)}
	}
	return raw, nil
}

var errDocumentTooLarge = errors.New("the file is too large to read")
