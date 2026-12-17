//go:build !unix

package core

import "os"

// OpenRead opens p for reading. Only unix has FIFOs in the file system,
// whose open could wait for a writer.
func OpenRead(p string) (*os.File, error) { return os.Open(p) }
