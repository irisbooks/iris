package book

import (
	"fmt"
	"os"
)

// Pin the real runtime directory before opening the OS lock. A Book supplied
// by another writer must not redirect lock creation through a symbolic link.
func openSyncLock(root string) (*os.File, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	runtime, err := openRuntimeDir(dir)
	if err != nil {
		return nil, err
	}
	defer runtime.Close()
	if info, err := runtime.Lstat("sync.lock"); err == nil {
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("Book sync lock must be a regular file")
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return runtime.OpenFile("sync.lock", os.O_CREATE|os.O_RDWR, 0o600)
}
