// Package atomicfile replaces a file so that a reader, or the computer after
// a power cut, finds the old content or the new and never a part of either.
package atomicfile

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
)

// Write replaces the file at path, creating it and its folders as needed. A
// file that exists keeps its mode; a new one gets mode less the umask, like
// os.WriteFile. A symbolic link at path is replaced, not followed.
func Write(path string, content []byte, mode fs.FileMode) error {
	info, err := os.Stat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil {
		return write(path, content, info.Mode().Perm(), true)
	}
	return write(path, content, mode, false)
}

// WriteMode is Write for a file that must have exactly this mode, whatever
// the umask or the file it replaces: a program, or a private file.
func WriteMode(path string, content []byte, mode fs.FileMode) error {
	return write(path, content, mode, true)
}

func write(path string, content []byte, mode fs.FileMode, exact bool) error {
	folder, name := filepath.Split(path)
	if folder == "" {
		folder = "."
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	dir, err := os.OpenRoot(folder)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := replace(dir, name, content, mode, exact); err != nil {
		// Within a folder the system names only the hidden temporary file.
		var sys *fs.PathError
		if errors.As(err, &sys) {
			err = sys.Err
		}
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// WriteIn replaces the file name in the open folder dir, which must exist and
// keeps its mode. The folder can't be swapped for a link on the way.
func WriteIn(dir *os.Root, name string, content []byte) error {
	info, err := dir.Lstat(name)
	if err != nil {
		return err
	}
	return replace(dir, name, content, info.Mode().Perm(), true)
}

func replace(dir *os.Root, name string, content []byte, mode fs.FileMode, exact bool) error {
	f, err := createSibling(dir, name, mode)
	if err != nil {
		return err
	}
	tmp := filepath.Base(f.Name())
	defer dir.Remove(tmp) // gone once renamed
	_, err = f.Write(content)
	if err == nil && exact {
		err = f.Chmod(mode)
	}
	// Before the rename: some filesystems record a rename ahead of the
	// content, and a power cut in between would leave an empty file.
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := dir.Rename(tmp, name); err != nil {
		return err
	}
	syncFolder(dir)
	return nil
}

// createSibling opens a new hidden file beside name. Its name starts with a
// dot, so sync and the record walks pass over one that a crash left behind.
func createSibling(dir *os.Root, name string, mode fs.FileMode) (*os.File, error) {
	for range 10000 {
		f, err := dir.OpenFile("."+name+".tmp."+strconv.FormatUint(rand.Uint64(), 36), os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return f, err
	}
	return nil, &fs.PathError{Op: "createtemp", Path: "." + name + ".tmp.*", Err: fs.ErrExist}
}

// syncFolder makes the rename itself last through a power cut. The new content
// is in place by now, and at worst the old comes back whole, so a system that
// can't sync a folder (Windows, some network drives) is not an error.
func syncFolder(dir *os.Root) {
	if f, err := dir.Open("."); err == nil {
		_ = f.Sync()
		f.Close()
	}
}
