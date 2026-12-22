// Package filelock takes an exclusive lock on a file between processes:
// flock where it exists, LockFileEx on Windows, and on js/wasm, where
// everything runs in one process, a set of held paths. Lock waits until it
// holds the lock on path, creating the file, or until its context ends, and
// returns the call that releases it.
package filelock
