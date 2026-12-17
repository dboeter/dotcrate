// Package fetch is the thin vendir wrapper: vendir owns the fetch/lock
// contract, dotcrate only carries DotCrate's file names.
package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dboeter/dotcrate/internal/manifest"
)

// Fetch reproduces exactly what dotcrate.lock pins (vendir --locked).
// Callers hold the repo lock exclusively. It returns the change report.
// snapshots is the config's snapshot root (empty: keep none).
func Fetch(repoRoot, snapshots string) ([]Change, error) {
	return FetchContext(context.Background(), repoRoot, snapshots)
}

// FetchContext is Fetch that stops vendir when ctx ends.
func FetchContext(ctx context.Context, repoRoot, snapshots string) ([]Change, error) {
	return sync(ctx, repoRoot, syncOpts{snapshots: snapshots, locked: true})
}

// FetchAddedContext is FetchContext after dotcrate add pinned new content
// paths in dotcrate.lock by hand: the pins dotcrate wrote did not move, but
// vendir's lock (with each new entry completed) is kept, as for any
// pin change.
func FetchAddedContext(ctx context.Context, repoRoot, snapshots string) ([]Change, error) {
	return sync(ctx, repoRoot, syncOpts{snapshots: snapshots, locked: true, keepLock: true})
}

// Update re-resolves refs and rewrites dotcrate.lock — the only CLI
// command that moves existing pins (dotcrate add only adds new ones; ApplyPins
// moves a source to commits a staged update fetched). It returns the change report. snapshots is as for
// Fetch.
func Update(repoRoot, snapshots string) ([]Change, error) {
	return UpdateContext(context.Background(), repoRoot, snapshots)
}

// UpdateContext is Update that stops vendir when ctx ends.
func UpdateContext(ctx context.Context, repoRoot, snapshots string) ([]Change, error) {
	return sync(ctx, repoRoot, syncOpts{snapshots: snapshots})
}

// SyncError is a vendir run that failed. Output is all it printed, which
// can hold the source's configuration with its URL and any credential in
// it: show it to the person who ran it, and store none of it as it is.
type SyncError struct {
	Err    error
	Output []byte
}

func (e *SyncError) Error() string { return fmt.Sprintf("vendir sync: %v\n%s", e.Err, e.Output) }

func (e *SyncError) Unwrap() error { return e.Err }

type syncOpts struct {
	snapshots string
	locked    bool
	keepLock  bool
	only      []string
	setPins   map[string]string
}

// sync runs vendir and reports what it changed: each moved pin and each
// file under upstream/ that was added, changed or removed. The report is the review gate for a
// config without git: it names every file to read before installing.
// Each source's tree is staged as a snapshot before vendir runs and kept
// only if the sync changed that source, so a no-op fetch never replaces
// the snapshot of the last real change. A non-empty only syncs that
// source's directories alone (vendir -d) and snapshots and records only
// it, so another source that went stale here stays stale. setPins,
// when not nil, rewrites those content paths' shas in dotcrate.lock
// after the snapshot is staged and before vendir runs, so the report
// and the snapshot name carry the old pin; a failed sync puts the old
// lock bytes back (ApplyPins).
func sync(ctx context.Context, repoRoot string, opts syncOpts) (report []Change, err error) {
	snapshots, locked, keepLock, only, setPins := opts.snapshots, opts.locked, opts.keepLock, opts.only, opts.setPins
	names, err := manifest.LoadSourceNames(repoRoot)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, nil // nothing vendored: fetch and update are no-ops
	}
	filesBefore, err := hashTree(repoRoot, "upstream")
	if err != nil {
		return nil, err
	}
	sources, err := manifest.LoadSources(repoRoot)
	if err != nil {
		return nil, err
	}
	args := []string{"sync", "-f", "sources.yml", "--lock-file", manifest.LockName(repoRoot)}
	if locked {
		args = append(args, "--locked")
	}
	if len(only) > 0 {
		names = only
		for _, src := range sources {
			if slices.Contains(only, src.Name) {
				args = append(args, "-d", "upstream/"+src.ContentPath)
			}
		}
	}
	lockPath := manifest.LockPath(repoRoot)
	before, err := os.ReadFile(lockPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	pinsBefore, err := manifest.LoadLockPins(repoRoot)
	if err != nil {
		return nil, err
	}
	var skip map[string]bool
	// a pin dotcrate moves here changes the tree: never skip its snapshot
	if locked && setPins == nil {
		skip = unchangedSince(snapshots, names, sources, pinsBefore, filesBefore)
	}
	staged, err := stageSnapshots(repoRoot, snapshots, names, pinsBefore, skip)
	if err != nil {
		return nil, fmt.Errorf("snapshot upstream/ before sync: %w", err)
	}
	defer func() {
		touched := report
		if err != nil {
			// A failed sync has no report; diff the tree it may have half
			// rewritten instead, so a failure that touched nothing (vendir
			// offline) never evicts the snapshot of the last real change.
			if after, herr := hashTree(repoRoot, "upstream"); herr == nil {
				touched = diffKeys(filesBefore, after)
			} else {
				touched = nil
				for _, name := range names { // unknown: assume every source
					touched = append(touched, Change{Path: "upstream/" + name})
				}
			}
		}
		if cerr := commitSnapshots(snapshots, staged, touched); cerr != nil && err == nil {
			err = fmt.Errorf("keep upstream snapshot: %w", cerr)
		}
		report = append(report, unsnapshotted(skip, touched)...)
	}()
	if setPins != nil {
		if before == nil {
			return nil, ErrNoLock
		}
		next, perr := manifest.SetLockPins(before, setPins)
		if perr != nil {
			return nil, perr
		}
		if werr := os.WriteFile(lockPath, next, 0o644); werr != nil {
			return nil, werr
		}
		defer func() {
			if err != nil {
				if rerr := os.WriteFile(lockPath, before, 0o644); rerr != nil {
					err = fmt.Errorf("%w; putting back the old %s also failed: %w", err, manifest.LockName(repoRoot), rerr)
				}
			}
		}()
	}
	cmd := exec.CommandContext(ctx, "vendir", args...)
	// a git child of a killed vendir keeps its output pipes open; stop
	// waiting for them so a cancel returns
	cmd.WaitDelay = 2 * time.Second
	cmd.Dir = repoRoot
	cmd.Env = treelessEnv(withoutRepo(os.Environ()))
	leftBefore := vendirTemps(repoRoot)
	// vendir echoes every git fetch, which lists each branch and tag of
	// every source; keep it for the error and stay silent on success.
	out, err := cmd.CombinedOutput()
	var left error
	if err != nil {
		left = removeVendirTemps(repoRoot, leftBefore)
	}
	// a cancel after vendir succeeded must not discard the report
	if cerr := ctx.Err(); err != nil && cerr != nil {
		return nil, fmt.Errorf("vendir sync: %w", errors.Join(cerr, left))
	}
	if err != nil {
		return nil, errors.Join(&SyncError{Err: err, Output: out}, left)
	}
	pinsAfter, err := manifest.LoadLockPins(repoRoot)
	if err != nil {
		return nil, err
	}
	filesAfter, err := hashTree(repoRoot, "upstream")
	if err != nil {
		return nil, err
	}
	// A record that cannot be written only costs the next fetch a copy.
	_ = recordSynced(snapshots, names, sources, pinsAfter, filesAfter)
	report = diffKeys(pinsBefore, pinsAfter)
	for i := range report {
		report[i].Kind = ChangePin
	}
	report = append(report, diffKeys(filesBefore, filesAfter)...)
	if before == nil {
		return report, nil
	}
	// vendir rewrites the lock even when no commit moved: its git describe
	// labels change abbreviation length with how much history was fetched.
	// Unchanged pins keep the committed bytes, so the lock only shows a
	// diff when a pin really moved.
	if maps.Equal(pinsBefore, pinsAfter) && !keepLock {
		return report, os.WriteFile(lockPath, before, 0o644)
	}
	return report, nil
}

// vendirTemps lists the directories vendir clones in, below the directory
// it runs in. It removes its own, but not when it is killed.
func vendirTemps(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), ".vendir-tmp-") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

// removeVendirTemps removes what a failed or cancelled vendir left in
// dir, but nothing that was there before it. A clone's .git/config holds
// the source's URL, with any password in it, and a config directory is
// often in git. A git child can outlive vendir for a moment and write
// again, so it looks more than once.
func removeVendirTemps(dir string, before []string) error {
	var left []string
	var err error
	for range 10 {
		left = slices.DeleteFunc(vendirTemps(dir), func(p string) bool { return slices.Contains(before, p) })
		if len(left) == 0 {
			return nil
		}
		err = nil
		for _, p := range left {
			err = errors.Join(err, os.RemoveAll(p))
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("vendir's temporary clone could not be removed and can hold the source's password: delete %s (%v)", strings.Join(left, ", "), err)
}

// hashTree maps each file and symlink under repoRoot/dir to a hash of
// its content or link target, keyed by its slash-separated repo-relative
// path, streaming each file through the hash. It skips .git dirs, which
// vendir leaves behind for sources without includePaths and which churn
// on every sync.
func hashTree(repoRoot, dir string) (map[string]string, error) {
	out := map[string]string{}
	err := walkTree(filepath.Join(repoRoot, dir), func(rel, path string, d fs.DirEntry) error {
		h := sha256.New()
		if d.Type()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			h.Write([]byte(symlinkPrefix + target))
		} else {
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			_, cerr := io.Copy(h, f)
			if err := errors.Join(cerr, f.Close()); err != nil {
				return err
			}
		}
		out[filepath.ToSlash(dir)+"/"+rel] = hex.EncodeToString(h.Sum(nil))
		return nil
	})
	return out, err
}

// Change is one line of the change report: a moved pin, or a file under
// upstream/ that was added, changed or removed.
type Change struct {
	Kind     string // ChangePin, ChangeAdded, ChangeChanged, ChangeRemoved or ChangeNoSnapshot
	Path     string // content path for a pin, repo-relative file otherwise
	Old, New string // the pin's SHAs, or the file's content hashes
}

const (
	ChangePin     = "pin"
	ChangeAdded   = "added"
	ChangeChanged = "changed"
	ChangeRemoved = "removed"
	// ChangeNoSnapshot warns that a source the no-op check skipped
	// changed anyway, so the tree before that change was not kept. Path
	// is upstream/<source>.
	ChangeNoSnapshot = "no-snapshot"
)

// String is the printed report line: pin|<path>|<old>|<new> for a pin,
// <kind>|<path> for a file, whose hashes mean nothing to a reader.
func (c Change) String() string {
	if c.Kind == ChangePin {
		return strings.Join([]string{c.Kind, c.Path, c.Old, c.New}, "|")
	}
	return c.Kind + "|" + c.Path
}

// diffKeys reports each key added, changed or removed between two maps,
// sorted by key.
func diffKeys(before, after map[string]string) []Change {
	keys := slices.Collect(maps.Keys(before))
	for k := range after {
		if _, ok := before[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	var out []Change
	for _, k := range keys {
		old, hadOld := before[k]
		cur, hasCur := after[k]
		kind := ChangeChanged
		switch {
		case hadOld && hasCur && old == cur:
			continue
		case !hadOld:
			kind = ChangeAdded
		case !hasCur:
			kind = ChangeRemoved
		}
		out = append(out, Change{Kind: kind, Path: k, Old: old, New: cur})
	}
	return out
}

// RepoEnv names the variables through which git inherits a repository
// from its parent: git exports them to hooks and to rebase --exec. Git
// run with them set works in that repository, whatever its directory.
// The list is `git rev-parse --local-env-vars` minus GIT_CONFIG*, which
// carry the user's settings and must survive.
var RepoEnv = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_COMMON_DIR",
	"GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
	"GIT_GRAFT_FILE", "GIT_SHALLOW_FILE", "GIT_NO_REPLACE_OBJECTS",
	"GIT_REPLACE_REF_BASE", "GIT_PREFIX",
}

// withoutRepo returns env minus RepoEnv, for git and vendir children
// that work in directories of their own.
func withoutRepo(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return slices.Contains(RepoEnv, k)
	})
}

// treelessEnv makes vendir's git fetch commits only: vendir fetches every
// branch and tag of each source, and for large repos (thousands of refs)
// the trees and files behind them are gigabytes. Git fetches the trees
// and files of the one commit checked out on demand. The settings ride
// GIT_CONFIG_* after any the user already set.
func treelessEnv(env []string) []string {
	n := 0
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "GIT_CONFIG_COUNT="); ok {
			n, _ = strconv.Atoi(v)
		}
	}
	extra := [][2]string{
		{"remote.origin.promisor", "true"},
		{"remote.origin.partialclonefilter", "tree:0"},
	}
	out := slices.DeleteFunc(slices.Clone(env), func(kv string) bool { return strings.HasPrefix(kv, "GIT_CONFIG_COUNT=") })
	for i, kv := range extra {
		out = append(out,
			fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", n+i, kv[0]),
			fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", n+i, kv[1]))
	}
	return append(out, fmt.Sprintf("GIT_CONFIG_COUNT=%d", n+len(extra)))
}
