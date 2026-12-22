package book

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/irisbooks/iris/book/booktext"
)

var errFileTooLarge = errors.New("the file is too large to read")

// ReadFileUpTo is os.ReadFile for a file a book's author may have chosen. The
// name can be a link to a device that never ends or a pipe nobody writes to,
// so only a regular file is opened, and no more than limit bytes are read.
func ReadFileUpTo(path string, limit int64) ([]byte, error) {
	return readFileUpTo(path, path, limit, errFileTooLarge)
}

// readConfigFile reads a config file for its parser, which names it by its
// base name in errors.
func readConfigFile(path string) ([]byte, error) {
	return readFileUpTo(path, filepath.Base(path), booktext.MaxConfigBytes, ErrConfigTooLarge)
}

func readFileUpTo(path, name string, limit int64, tooLarge error) ([]byte, error) {
	// Checked before opening: opening a named pipe would wait for a writer.
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, &booktext.ParseError{Path: name, Err: errors.New("must be a regular file")}
	}
	if info.Size() > limit {
		return nil, &booktext.ParseError{Path: name, Err: fmt.Errorf("%w (%d bytes, limit %d)", tooLarge, info.Size(), limit)}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(raw)) > limit {
		err = &booktext.ParseError{Path: name, Err: fmt.Errorf("%w (limit %d)", tooLarge, limit)}
	}
	if err != nil {
		return nil, err
	}
	return raw, nil
}
