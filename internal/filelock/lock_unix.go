//go:build !windows && !js

package filelock

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// try takes the lock on f, or says someone else holds it.
func try(f *os.File, exclusive bool) (unlock func(), busy bool, err error) {
	how := unix.LOCK_SH
	if exclusive {
		how = unix.LOCK_EX
	}
	err = unix.Flock(int(f.Fd()), how|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
		return nil, true, nil
	}
	return func() { _ = unix.Flock(int(f.Fd()), unix.LOCK_UN) }, false, err
}
