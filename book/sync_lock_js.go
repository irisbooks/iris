package book

import (
	"fmt"
	"sync"
)

// On js/wasm the books live in one worker's memory, which is one process, so
// an in-process set of held locks excludes the way flock does elsewhere.
var (
	heldSyncLocksMu sync.Mutex
	heldSyncLocks   = map[string]bool{}
)

func LockSync(root string) (func(), error) {
	f, err := openSyncLock(root)
	if err != nil {
		return nil, err
	}
	name := f.Name()
	heldSyncLocksMu.Lock()
	defer heldSyncLocksMu.Unlock()
	if heldSyncLocks[name] {
		f.Close()
		return nil, fmt.Errorf("another sync or cloud attachment is active for %s", root)
	}
	heldSyncLocks[name] = true
	return func() {
		heldSyncLocksMu.Lock()
		delete(heldSyncLocks, name)
		heldSyncLocksMu.Unlock()
		_ = f.Close()
	}, nil
}
