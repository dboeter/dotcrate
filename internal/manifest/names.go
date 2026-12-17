package manifest

import (
	"fmt"
	"os"
	"path/filepath"
)

// The files the tool writes into a config: the pins and the approval
// ledger. A config that has either under its legacy name keeps both
// legacy names, so the rig binary it came from can still read it
// (docs/plans/dotcrate-upgrade.md).
const (
	lockName         = "dotcrate.lock"
	ledgerName       = "dotcrate.vetted"
	legacyLockName   = "downhaul.lock"
	legacyLedgerName = "downhaul.vetted"
)

// lockLabel names the lock file in errors about its bytes, which do not
// say which name they came from.
const lockLabel = "the lock file"

// MachineFiles are the names LockName and LedgerName can return.
var MachineFiles = []string{lockName, ledgerName, legacyLockName, legacyLedgerName}

// LockName is the name of repoRoot's lock file, present or not.
func LockName(repoRoot string) string {
	if hasAny(repoRoot, legacyLockName, legacyLedgerName) {
		return legacyLockName
	}
	return lockName
}

// LockPath is the path of repoRoot's lock file, present or not.
func LockPath(repoRoot string) string { return filepath.Join(repoRoot, LockName(repoRoot)) }

// LedgerName is the name of repoRoot's approval ledger, present or not.
func LedgerName(repoRoot string) string {
	if hasAny(repoRoot, legacyLockName, legacyLedgerName) {
		return legacyLedgerName
	}
	return ledgerName
}

// CheckNames refuses a config that holds files of both generations:
// which pins and approvals count is the user's to say.
func CheckNames(repoRoot string) error {
	if hasAny(repoRoot, lockName, ledgerName) && hasAny(repoRoot, legacyLockName, legacyLedgerName) {
		return fmt.Errorf("%s holds both %s or %s and %s or %s (from rig); keep the pair from the last update and move the other away",
			repoRoot, lockName, ledgerName, legacyLockName, legacyLedgerName)
	}
	return nil
}

// hasAny reports whether dir holds one of names. A name it cannot read
// counts: the reader of that file then reports why.
func hasAny(dir string, names ...string) bool {
	for _, n := range names {
		if _, err := os.Lstat(filepath.Join(dir, n)); err == nil || !os.IsNotExist(err) {
			return true
		}
	}
	return false
}
