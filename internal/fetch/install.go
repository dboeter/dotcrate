package fetch

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/dboeter/dotcrate/internal/manifest"
)

// ErrNoLock: sources.yml declares a source and dotcrate.lock is absent.
// Install never resolves a ref, so it refuses and leaves pinning to update.
var ErrNoLock = errors.New("sources.yml declares sources but the config has no dotcrate.lock (or downhaul.lock, from rig): run dotcrate update to pin them")

// ForInstall brings upstream/ in line with dotcrate.lock before an
// install, and reports whether it ran vendir. It fetches only the
// sources Stale names, with vendir's -d, so every other tree and pin
// stays as committed. A committed tree is otherwise trusted as it is:
// the approval gate hashes the live tree, so a fresh clone or a pulled
// bump installs without network. onFetch, when set, is called with the
// stale sources just before vendir runs, so a caller can show the phase
// and record the fetch.
func ForInstall(ctx context.Context, repoRoot, snapshots string, onFetch func(stale []string)) ([]Change, bool, error) {
	names, err := manifest.LoadSourceNames(repoRoot)
	if err != nil || len(names) == 0 {
		return nil, false, err
	}
	if _, err := os.Stat(manifest.LockPath(repoRoot)); errors.Is(err, fs.ErrNotExist) {
		return nil, false, ErrNoLock
	} else if err != nil {
		return nil, false, err
	}
	stale, err := Stale(repoRoot, snapshots)
	if err != nil || len(stale) == 0 {
		return nil, false, err
	}
	if onFetch != nil {
		onFetch(stale)
	}
	// only the stale sources: a trusted tree is not refetched, and an
	// unreachable remote of one does not fail the install
	changes, err := sync(ctx, repoRoot, syncOpts{snapshots: snapshots, locked: true, only: stale})
	return changes, true, err
}

// Stale names the declared sources ForInstall would fetch: those with
// no directory under upstream/, and those this machine synced before
// whose entry or files changed while the pin stayed (a hand edit, an
// edited includePaths). A moved pin is a bump that arrived with its
// tree (a git pull), and a source never synced here, or recorded in an
// older format, is trusted as committed.
func Stale(repoRoot, snapshots string) ([]string, error) {
	names, err := manifest.LoadSourceNames(repoRoot)
	if err != nil {
		return nil, err
	}
	sources, err := manifest.LoadSources(repoRoot)
	if err != nil {
		return nil, err
	}
	pins, err := manifest.LoadLockPins(repoRoot)
	if err != nil {
		return nil, err
	}
	files, err := hashTree(repoRoot, "upstream")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, name := range names {
		fi, err := os.Stat(filepath.Join(repoRoot, "upstream", name))
		switch {
		case errors.Is(err, fs.ErrNotExist) || (err == nil && !fi.IsDir()):
			out = append(out, name)
			continue
		case err != nil:
			return nil, err
		}
		if snapshots == "" {
			continue
		}
		rec, err := os.ReadFile(filepath.Join(snapshots, name, syncedFile))
		if errors.Is(err, fs.ErrNotExist) {
			continue // never synced here: trust the committed tree
		} else if err != nil {
			return nil, err
		}
		was := strings.Split(string(rec), "\n")
		now := strings.Split(fingerprint(name, sources, pins, files), "\n")
		// lines: entry, pins, files (fingerprint)
		if len(was) == 3 && was[1] == now[1] && (was[0] != now[0] || was[2] != now[2]) {
			out = append(out, name)
		}
	}
	return out, nil
}
