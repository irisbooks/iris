package book

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/irisbooks/iris/book/booktext"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, text := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func recordPaths(s *Snapshot, dir string) string {
	var out []string
	for _, r := range s.Records(dir) {
		out = append(out, r.Path)
	}
	return strings.Join(out, " ")
}

func TestSnapshotTakesTheFilesThatSync(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		FileBook: "x", "journals/a.md": "a", "journals/2026-01/b.md": "b", "assets/c.md": "",
		"journals/._a.md": "noise", "journals/.trash/old.md": "noise", "journals/__MACOSX/a.md": "noise",
		"journals/AGENTS.md": "noise", "journals/a.md.conflicted": "noise", "journals/a.txt": "noise", "notes/n.md": "not asked for",
	})
	s, err := ReadSnapshot(root, DirJournals, DirAssets, DirFilings)
	if err != nil || s.Err() != nil {
		t.Fatal(err, s.Err())
	}
	if got := recordPaths(s, DirJournals) + "|" + recordPaths(s, DirAssets); got != "journals/2026-01/b.md journals/a.md|assets/c.md" {
		t.Fatal(got)
	}
	if err := s.Verify(); err != nil {
		t.Fatal(err)
	}
}

func TestSnapshotNamesWhatIsNotABook(t *testing.T) {
	empty := t.TempDir()
	for _, root := range []string{empty, filepath.Join(empty, "gone")} {
		_, err := ReadSnapshot(root, DirJournals)
		var notBook *NotBookError
		if !errors.As(err, &notBook) || notBook.Path != root {
			t.Errorf("%s: %v", root, err)
		}
	}
}

func TestSnapshotKeepsGoingPastAnUnreadableRecord(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{FileBook: "x", "journals/big.md": strings.Repeat("x", booktext.MaxJournalBytes+1), "journals/z.md": "z"})
	s, err := ReadSnapshot(root, DirJournals)
	if err != nil {
		t.Fatal(err)
	}
	r := s.Records(DirJournals)
	if len(r) != 2 || !errors.Is(r[0].Err, ErrJournalTooLarge) || string(r[1].Raw) != "z" || !errors.Is(s.Err(), ErrJournalTooLarge) {
		t.Fatalf("%v", s.Err())
	}
}

func TestSnapshotDoesNotFollowLinks(t *testing.T) {
	outside := t.TempDir()
	writeFiles(t, outside, map[string]string{"x.md": "x"})
	for link, target := range map[string]string{
		"journals": outside, "journals/2026-01": outside, "journals/x.md": filepath.Join(outside, "x.md"), "journals/broken.md": filepath.Join(outside, "gone"),
	} {
		root := t.TempDir()
		writeFiles(t, root, map[string]string{FileBook: "x"})
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, link)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Skip("symlinks unavailable:", err)
		}
		s, err := ReadSnapshot(root, DirJournals)
		if err != nil || s.Err() == nil || !strings.Contains(s.Err().Error(), link+": ") {
			t.Errorf("%s: %v, %v", link, err, s.Err())
		}
	}
}

func TestSnapshotVerifySeesEveryChange(t *testing.T) {
	path := func(root, rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }
	for rel, change := range map[string]func(root string) error{
		"journals/a.md":    func(root string) error { return os.WriteFile(path(root, "journals/a.md"), []byte("b"), 0o644) },
		"journals/gone.md": func(root string) error { return os.Remove(path(root, "journals/gone.md")) },
		"journals/new.md":  func(root string) error { return os.WriteFile(path(root, "journals/new.md"), nil, 0o644) },
		FileChart:          func(root string) error { return os.WriteFile(path(root, FileChart), nil, 0o644) },
		FileBook:           func(root string) error { return os.WriteFile(path(root, FileBook), []byte("y"), 0o644) },
	} {
		root := t.TempDir()
		writeFiles(t, root, map[string]string{FileBook: "x", "journals/a.md": "a", "journals/gone.md": "g"})
		s, err := ReadSnapshot(root, DirJournals)
		if err != nil {
			t.Fatal(err)
		}
		// The chart isn't there, and appearing later is a change too.
		if _, err := s.Read(FileChart); !errors.Is(err, fs.ErrNotExist) || err.Error() != FileChart+" is missing" {
			t.Fatal(err)
		}
		if err := s.Verify(); err != nil {
			t.Fatal(err)
		}
		if err := change(root); err != nil {
			t.Fatal(err)
		}
		var changed *ChangedError
		if err := s.Verify(); !errors.As(err, &changed) || changed.Path != rel {
			t.Errorf("%s: %v", rel, err)
		}
	}
}
