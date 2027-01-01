package manifest

import "path/filepath"

// The files the tool writes into a config: the pins and the approval
// ledger.
const (
	LockName   = "dotcrate.lock"
	LedgerName = "dotcrate.vetted"
)

// LockPath is the path of repoRoot's lock file, present or not.
func LockPath(repoRoot string) string { return filepath.Join(repoRoot, LockName) }
