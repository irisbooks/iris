//go:build !windows && !js

package book

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// LockSync excludes another sync or identity change for this working tree.
// The OS releases the lock if the process exits, including after a crash.
func LockSync(root string) (func(), error) {
	f, err := openSyncLock(root)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("another sync or cloud attachment is active for %s: %w", root, err)
	}
	return func() { _ = unix.Flock(int(f.Fd()), unix.LOCK_UN); _ = f.Close() }, nil
}
