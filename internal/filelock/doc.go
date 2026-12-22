// Package filelock locks a file between processes: flock where it exists,
// LockFileEx on Windows, and on js/wasm, where everything runs in one process,
// a table of held paths.
package filelock

import (
	"context"
	"os"
	"time"
)

// Lock waits until it holds the only lock on path, creating the file, or until
// ctx ends. It returns the call that releases it.
func Lock(ctx context.Context, path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	return wait(ctx, f, true)
}

// RLock is Lock for reading: any number of readers hold it at once, and none
// while a Lock is held. It creates nothing: without the file there is no
// writer, and it returns fs.ErrNotExist.
func RLock(ctx context.Context, path string) (func(), error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	return wait(ctx, f, false)
}

// wait tries until it has the lock on f, and closes f when it fails.
func wait(ctx context.Context, f *os.File, exclusive bool) (func(), error) {
	for {
		unlock, busy, err := try(f, exclusive)
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		if !busy {
			return func() { unlock(); _ = f.Close() }, nil
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}
