//go:build !unix && !windows

package flock

import (
	"fmt"
	"os"
	"runtime"
)

// Platforms with neither flock(2) nor LockFileEx. Failing is the honest answer:
// pretending to lock would void invariant 12 silently.
func tryLock(*os.File, bool) (bool, error) {
	return false, fmt.Errorf("no file locking on %s; dotcrate needs unix or windows", runtime.GOOS)
}

func unlock(*os.File) error { return nil }
