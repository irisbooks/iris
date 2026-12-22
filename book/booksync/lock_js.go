package booksync

import (
	"fmt"
	"sync"
)

// On js/wasm the books live in one worker's memory, which is one process, so
// an in-process set of held locks excludes the way flock does elsewhere.
var (
	heldLocksMu sync.Mutex
	heldLocks   = map[string]bool{}
)

func Lock(root string) (func(), error) {
	f, err := openLock(root)
	if err != nil {
		return nil, err
	}
	name := f.Name()
	heldLocksMu.Lock()
	defer heldLocksMu.Unlock()
	if heldLocks[name] {
		f.Close()
		return nil, fmt.Errorf("another sync or cloud attachment is active for %s", root)
	}
	heldLocks[name] = true
	return func() {
		heldLocksMu.Lock()
		delete(heldLocks, name)
		heldLocksMu.Unlock()
		_ = f.Close()
	}, nil
}
