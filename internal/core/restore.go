package core

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/dboeter/dotcrate/internal/flock"
)

// ErrNoGeneration is Restore's refusal of a generation name that is not
// one of the destination's backups.
var ErrNoGeneration = errors.New("no such backup generation")

// Restore writes backup generation (a name Backups returns, never a
// path) over dest, which install must have placed and which is not
// seeded. Under the machine lock it reads the generation, backs up the
// current file when it differs, and writes through a temp file and
// rename. It leaves the install state alone, so the restored file reads
// DRIFTED until the next install replaces it or an adopt makes it
// source. It reports whether dest changed: restoring the bytes dest
// already holds writes nothing and takes no backup.
func Restore(repoRoot, home, dest, generation string) (bool, error) {
	dest = filepath.Clean(dest)
	if !filepath.IsAbs(dest) || hasDotDot(dest) {
		return false, fmt.Errorf("destination %q is not an absolute clean path", dest)
	}
	// dest arrives in no validated record, so check it as Validate would
	if err := validateManagedDest(filepath.Clean(repoRoot), filepath.Clean(home), dest); err != nil {
		return false, err
	}
	if err := checkSecret(filepath.Clean(home), dest); err != nil {
		return false, err
	}
	release, err := flock.Acquire(machineLockPath(home))
	if err != nil {
		return false, err
	}
	defer release()
	if err := linkedDir(home, dest); err != nil {
		return false, err
	}
	st, err := loadState(home)
	if err != nil {
		return false, err
	}
	e, ok := st.Entries[dest]
	if !ok || e.Seeded {
		return false, fmt.Errorf("%s: %w", dest, ErrNotPlaced)
	}
	mode := fs.FileMode(0o644)
	if fi, err := os.Lstat(dest); e.keyed() && err == nil {
		// a merge destination keeps its mode, and its link is never cut
		if fi.Mode()&fs.ModeSymlink != 0 {
			return false, fmt.Errorf("%s is a symlink; restore writes only a regular file", dest)
		}
		mode = fi.Mode().Perm()
	}
	gens, err := Backups(home, dest)
	if err != nil {
		return false, err
	}
	i := slices.IndexFunc(gens, func(p string) bool { return filepath.Base(p) == generation })
	if i < 0 {
		return false, fmt.Errorf("%s has no backup generation %q: %w", dest, generation, ErrNoGeneration)
	}
	// read before backing up: the backup prunes to five generations and
	// may evict the very one being restored
	want, err := os.ReadFile(gens[i])
	if err != nil {
		return false, err
	}
	cur, err := ReadInstalled(dest)
	switch {
	case err == nil && bytes.Equal(cur, want):
		return false, nil
	case err == nil:
		if err := backup(home, dest, cur); err != nil {
			return false, err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return false, err
	}
	return true, writeAtomicMode(dest, want, mode)
}
