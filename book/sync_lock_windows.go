package book

import (
	"fmt"

	"golang.org/x/sys/windows"
)

func LockSync(root string) (func(), error) {
	f, err := openSyncLock(root)
	if err != nil {
		return nil, err
	}
	o := new(windows.Overlapped)
	if err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, o); err != nil {
		f.Close()
		return nil, fmt.Errorf("another sync or cloud attachment is active for %s: %w", root, err)
	}
	return func() { _ = windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, o); _ = f.Close() }, nil
}
