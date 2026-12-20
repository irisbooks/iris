package pricestore

import (
	"context"
	"os"
	"sync"
	"time"
)

// On js/wasm everything runs in one worker, which is one process, so an
// in-process set of held paths excludes the way flock does elsewhere.
var (
	heldLocksMu sync.Mutex
	heldLocks   = map[string]bool{}
)

func lockFile(ctx context.Context, path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, fileMode)
	if err != nil {
		return nil, err
	}
	for {
		heldLocksMu.Lock()
		if !heldLocks[path] {
			heldLocks[path] = true
			heldLocksMu.Unlock()
			return func() {
				heldLocksMu.Lock()
				delete(heldLocks, path)
				heldLocksMu.Unlock()
				_ = f.Close()
			}, nil
		}
		heldLocksMu.Unlock()
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}
