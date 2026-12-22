package book

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// runtimeGitignore keeps everything under .iris/ out of git, this file
// included. The sync binding, queue, snapshot and local id describe this
// folder on this computer; a clone that inherited them would diff and sync
// against another machine's state.
const runtimeGitignore = "# Per-computer iris state. Never commit it.\n*\n"

// EnsureRuntimeDir creates the book's per-machine runtime directory
// (.iris/) when it is missing and makes sure it carries the .gitignore that
// keeps it out of git. Every writer under .iris/ calls this (or holds
// booksync.Lock, which does) before writing, so a .iris/ that lacks the ignore
// file gains it on the next write. An existing .gitignore there is left as
// it is.
func EnsureRuntimeDir(root string) error {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer dir.Close()
	runtime, err := OpenRuntimeDir(dir)
	if err != nil {
		return err
	}
	return runtime.Close()
}

// OpenRuntimeDir pins .iris/ inside the book, creating it (0700) when
// missing. A symbolic link or a file under that name is refused, so no
// writer can be redirected outside the book.
func OpenRuntimeDir(book *os.Root) (*os.Root, error) {
	info, err := book.Lstat(DirIris)
	if errors.Is(err, fs.ErrNotExist) {
		if err := book.Mkdir(DirIris, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		info, err = book.Lstat(DirIris)
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("Book runtime directory must be a real directory")
	}
	runtime, err := book.OpenRoot(DirIris)
	if err != nil {
		return nil, err
	}
	if err := ensureRuntimeGitignore(runtime); err != nil {
		runtime.Close()
		return nil, fmt.Errorf("write %s/.gitignore: %w", DirIris, err)
	}
	return runtime, nil
}

// ensureRuntimeGitignore creates .iris/.gitignore only when absent. A
// failed write removes the partial file so the next call writes it again.
func ensureRuntimeGitignore(runtime *os.Root) error {
	f, err := runtime.OpenFile(".gitignore", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString(runtimeGitignore)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = runtime.Remove(".gitignore")
	}
	return err
}
