package filelock

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadersShareAndWritersDoNot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.lock")
	if _, err := RLock(t.Context(), path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a reader before any writer: %v; want fs.ErrNotExist", err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("a reader created the lock file")
	}
	held := func(lock func(context.Context, string) (func(), error)) bool {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
		defer cancel()
		unlock, err := lock(ctx, path)
		if err == nil {
			unlock()
			return false
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		return true
	}
	take := func(lock func(context.Context, string) (func(), error)) func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		unlock, err := lock(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		return unlock
	}

	write := take(Lock)
	if !held(Lock) || !held(RLock) {
		t.Error("a held Lock let someone in")
	}
	write()
	one, two := take(RLock), take(RLock)
	if held(RLock) || !held(Lock) {
		t.Error("readers must let readers in and keep a writer out")
	}
	one()
	if !held(Lock) {
		t.Error("a writer got in while one reader was left")
	}
	two()
	if held(Lock) {
		t.Error("the lock outlived its holders")
	}
}
