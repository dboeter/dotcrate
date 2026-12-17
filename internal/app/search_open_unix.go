//go:build unix

package app

import "syscall"

// openNonblock keeps an open from waiting for the other end of a FIFO.
// It changes nothing for a regular file or a directory.
const openNonblock = syscall.O_NONBLOCK
