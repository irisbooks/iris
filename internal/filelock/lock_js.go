package filelock

import (
	"os"
	"sync"
)

// On js/wasm everything runs in one worker, which is one process, so an
// in-process table of held paths excludes the way flock does elsewhere: how
// many readers hold a path, or -1 for a writer.
var (
	heldMu sync.Mutex
	held   = map[string]int{}
)

// try takes the lock on f, or says someone else holds it.
func try(f *os.File, exclusive bool) (unlock func(), busy bool, err error) {
	path := f.Name()
	heldMu.Lock()
	defer heldMu.Unlock()
	if held[path] < 0 || exclusive && held[path] > 0 {
		return nil, true, nil
	}
	if exclusive {
		held[path] = -1
	} else {
		held[path]++
	}
	return func() {
		heldMu.Lock()
		defer heldMu.Unlock()
		if held[path] <= 1 {
			delete(held, path)
		} else {
			held[path]--
		}
	}, false, nil
}
