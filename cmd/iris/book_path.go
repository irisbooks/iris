package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/idgen"
)

// resolveBookPath maps the optional positional path argument of a
// file-mode command to a concrete book path.
//
//   - arg == ""  → walk up from cwd to find the nearest book root.
//     On success the resolved absolute path is printed to announce so
//     the user can confirm which book the command is operating on.
//   - arg != ""  → return as-is, no walk-up. Explicit beats inferred:
//     a user who typed a path means *that* path, even if it isn't a
//     book (caller validates with book.IsBook and prints its own
//     error).
//
// Returns the path to use and the exit code to return on failure. On
// success the exit code is 0 and callers should ignore it.
func resolveBookPath(cmdName, arg string, announce io.Writer) (string, int) {
	if arg != "" {
		return arg, 0
	}
	root, err := book.FindBookRoot("")
	if err != nil {
		var nib *book.NotInBookError
		if errors.As(err, &nib) {
			fmt.Fprintf(announce, "%s: %s\n", cmdName, err)
			fmt.Fprintf(announce, "       run inside a book directory, or pass the book path as an argument.\n")
			return "", 1
		}
		fmt.Fprintf(announce, "%s: %v\n", cmdName, err)
		return "", 1
	}
	fmt.Fprintf(announce, "Book: %s\n", root)
	return root, 0
}

// bookFiscalYear is the fiscal year a lifecycle command (yearend, seal,
// reopen) acts on: the book's own, since a book covers one.
func bookFiscalYear(cfg book.Config) (int, error) {
	if cfg.FiscalYear == 0 {
		return 0, errors.New("this book has no fiscal_year in book.yaml. A book covers one fiscal year; books made before that are no longer supported — create a new one with `iris init --fiscal-year YYYY`")
	}
	return cfg.FiscalYear, nil
}

// lifecycleBookArg returns a lifecycle command's one optional positional,
// the book path. These commands take no fiscal year (a book covers one), so
// a year that names no folder, as older notes write `iris seal 2026`, gets
// a one-line hint naming the form to use instead of reading as a missing
// book. ok is false when the caller should exit 2: hint is printed, or is
// empty for a plain usage error.
func lifecycleBookArg(cmd string, pos []string) (bookArg, hint string, ok bool) {
	if len(pos) > 0 && isYearArg(pos[0]) {
		if _, err := os.Stat(pos[0]); err != nil {
			return "", fmt.Sprintf("%s: a book covers one fiscal year, so `%s` takes none; run it in the book's folder or pass the folder.", cmd, cmd), false
		}
	}
	switch len(pos) {
	case 0:
		return "", "", true
	case 1:
		return pos[0], "", true
	}
	return "", "", false
}

func isYearArg(s string) bool {
	_, err := strconv.Atoi(s)
	return len(s) == 4 && err == nil
}

// lifecycleUsageError reports a lifecycle command's bad positionals: the
// hint alone when there is one, otherwise the usage page. Exit 2 either way.
func lifecycleUsageError(fs *flag.FlagSet, hint string) int {
	if hint != "" {
		fmt.Fprintln(fs.Output(), hint)
		return 2
	}
	fs.Usage()
	return 2
}

// isLinkedID reports whether the id refers to a cloud-linked book — accepts
// bk_<crockford32> and bare UUIDs (legacy linked books), rejects
// lb_ (local-only) and the empty string.
func isLinkedID(id string) bool {
	if id == "" {
		return false
	}
	if idgen.IsBookID(id) {
		return true
	}
	// UUIDs are 36 chars with hyphens at fixed positions.
	if len(id) != 36 {
		return false
	}
	for i, r := range id {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
				return false
			}
		}
	}
	return true
}

func resolveBooksDir(path string) (string, error) {
	root, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("books parent folder: %w", err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("books parent %q is not a directory", root)
	}
	if book.IsBook(root) {
		return "", fmt.Errorf("%q is a book, not a parent folder; use --book-path for a single book", root)
	}
	return root, nil
}

func checkBookSymlinks(root string) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink == 0 {
			return nil
		}
		target, err := filepath.EvalSymlinks(path)
		if err != nil {
			return fmt.Errorf("book symlink %q: %w", path, err)
		}
		rel, err := filepath.Rel(root, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("symlink %q escapes the book directory", path)
		}
		return nil
	})
}
