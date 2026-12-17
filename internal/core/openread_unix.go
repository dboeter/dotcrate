//go:build unix

package core

import (
	"os"
	"syscall"
)

// OpenRead opens p for reading and never waits for a writer, as a plain
// open of a FIFO does. The caller checks what it opened.
func OpenRead(p string) (*os.File, error) {
	return os.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
