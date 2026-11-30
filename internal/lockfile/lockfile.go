// Package lockfile is a cross-process lock built on O_CREATE|O_EXCL, the one
// primitive that is atomic on every platform we ship without cgo.
//
// It guards the token cache's read-refresh-write cycle (refresh tokens
// rotate, so two processes refreshing at once can log each other out) and the
// refs index.
package lockfile

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// ErrTimeout is returned when the lock is still held after the wait.
var ErrTimeout = errors.New("lock still held")

// Acquire takes the lock at path. A lock file older than stale is treated as
// abandoned by a crashed process and taken over. wait bounds how long to try;
// ctx cuts the wait short and its error is returned as-is, so Ctrl-C is not
// ignored during contention. sleep is the poll pause (nil = time.Sleep).
//
// stale must exceed the longest time a holder keeps the lock, or a waiter
// steals it mid-cycle.
func Acquire(ctx context.Context, path string, wait, stale time.Duration, sleep func(time.Duration)) (release func(), err error) {
	if sleep == nil {
		sleep = time.Sleep
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			fmt.Fprintf(f, "%d", os.Getpid())
			f.Close()
			return func() { os.Remove(path) }, nil
		}
		if !errors.Is(err, fs.ErrExist) && !errors.Is(err, fs.ErrPermission) {
			return nil, err
		}
		// Windows reports a file that is being deleted as access denied, so
		// ErrPermission is treated like contention.
		if fi, sErr := os.Stat(path); sErr == nil && time.Since(fi.ModTime()) > stale {
			os.Remove(path)
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("%w: %s", ErrTimeout, path)
		}
		sleep(50 * time.Millisecond)
	}
}
