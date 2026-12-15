package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const lockFile = ".lock"

// lockTimeout is how long a save waits for another tuiagger to finish its
// own, which normally takes milliseconds.
var lockTimeout = 2 * time.Second

// lockDir keeps other tuiagger processes, and other callers in this one,
// from changing the files in dir until the returned function is called. It
// isn't reentrant. The operating system releases the lock if the process
// dies; the empty lock file stays, since removing it would let two
// processes lock different files.
func lockDir(dir string) (func(), error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, lockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(lockTimeout)
	for {
		locked, err := tryLock(f)
		// Some network file systems have no locks. Saving unprotected is
		// better there than not saving.
		if locked || errors.Is(err, errors.ErrUnsupported) {
			return func() { _ = f.Close() }, nil
		}
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("locking %s: %w", dir, err)
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, fmt.Errorf("not saved: another tuiagger is using %s", dir)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// update changes the file at path while holding its directory's lock: it
// loads the current content, applies change, and writes the result unless
// change returns false.
func update[T any](path string, load func() T, change func(*T) bool) error {
	unlock, err := lockDir(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer unlock()
	data := load()
	if !change(&data) {
		return nil
	}
	return atomicWriteJSON(path, data)
}
