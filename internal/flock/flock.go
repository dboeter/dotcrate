// Package flock serializes cooperating dotcrate processes with an advisory
// lock file, held exclusively by writers or shared by readers. It does
// not stop non-dotcrate writers.
package flock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ErrHeld is wrapped by Acquire when another process holds the lock.
var ErrHeld = errors.New("lock held")

// Acquire takes the lock at path exclusively or fails fast, naming the
// holder's PID when a writer holds it.
func Acquire(path string) (release func(), err error) { return acquire(path, true) }

// AcquireShared takes the lock at path alongside other shared holders,
// failing fast while an exclusive holder has it.
func AcquireShared(path string) (release func(), err error) { return acquire(path, false) }

// acquire never deletes the file: removing a lock file races a process
// about to lock the old inode. A holder that dies releases the lock with
// it. Only exclusive holders write their PID, and they clear it on
// release, so the file names a PID only while a writer holds the lock.
func acquire(path string, exclusive bool) (release func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	held, err := tryLock(f, exclusive)
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	if held {
		data, _ := os.ReadFile(path)
		_ = f.Close()
		holder := "another dotcrate"
		if pid := strings.TrimSpace(string(data)); pid != "" {
			holder = "PID " + pid
		}
		return nil, fmt.Errorf("%w by %s (%s); wait for it to finish", ErrHeld, holder, path)
	}
	if !exclusive {
		return func() { _ = unlock(f); _ = f.Close() }, nil
	}
	// best effort: the PID only labels the error a waiting process sees
	if err := f.Truncate(0); err == nil {
		_, _ = f.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
	}
	return func() { _ = f.Truncate(0); _ = unlock(f); _ = f.Close() }, nil
}
