package lifecycle

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/irisbooks/iris/internal/filelock"
)

// TrustFile is a TrustStore kept in one file, Path, outside every book: a
// line "<sha>\t<book folder>" per record. A record is keyed by the folder's
// real absolute path, so it never follows a copy, clone or symlink to another
// folder, and a moved folder asks again.
type TrustFile struct {
	Path string
}

// trustKey is the book folder's real absolute path.
func trustKey(root string) (string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	if strings.ContainsAny(abs, "\t\r\n") {
		return "", fmt.Errorf("book path %q contains a tab or line break; trust cannot be recorded for it", abs)
	}
	return abs, nil
}

// Trusted lists the layer hashes recorded for root. A store it can't read
// trusts none.
func (t TrustFile) Trusted(root string) []string {
	key, err := trustKey(root)
	if err != nil {
		return nil
	}
	b, err := os.ReadFile(t.Path)
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		if sha, p, ok := strings.Cut(line, "\t"); ok && sha != "" && p == key {
			out = append(out, sha)
		}
	}
	return out
}

// Record appends a record under the store's lock, which other iris processes
// recording trust for other books meanwhile also take.
func (t TrustFile) Record(root, sha string) error {
	if sha == "" || strings.ContainsAny(sha, " \t\r\n") {
		return fmt.Errorf("invalid layer hash %q", sha)
	}
	key, err := trustKey(root)
	if err != nil {
		return err
	}
	unlock, err := t.lock()
	if err != nil {
		return err
	}
	defer unlock()
	f, err := os.OpenFile(t.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "%s\t%s\n", sha, key)
	return err
}

// Forget removes one record. It rewrites the store under its lock, through a
// temporary file of its own, so a record another process adds is never lost.
func (t TrustFile) Forget(root, sha string) error {
	key, err := trustKey(root)
	if err != nil {
		return err
	}
	unlock, err := t.lock()
	if err != nil {
		return err
	}
	defer unlock()
	b, err := os.ReadFile(t.Path)
	if err != nil {
		return err
	}
	var keep strings.Builder
	for _, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		if line != "" && line != sha+"\t"+key {
			keep.WriteString(line + "\n")
		}
	}
	f, err := os.CreateTemp(filepath.Dir(t.Path), ".trust-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(keep.String()); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), t.Path)
}

// lock holds the store against other iris processes.
func (t TrustFile) lock() (func(), error) {
	if t.Path == "" {
		return nil, fmt.Errorf("no trust store")
	}
	if err := os.MkdirAll(filepath.Dir(t.Path), 0o700); err != nil {
		return nil, err
	}
	return filelock.Lock(context.Background(), t.Path+".lock")
}
