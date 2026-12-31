// Package fetch is the thin vendir wrapper: vendir owns the fetch/lock
// contract, dotcrate only carries DotCrate's file names.
package fetch

import (
	"bytes"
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
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/textfmt"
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

func (e *SyncError) Error() string { return fmt.Sprintf("vendir sync: %v%s", e.Err, quoted(e.Output)) }

func (e *SyncError) Unwrap() error { return e.Err }

// step is what vendir says it was doing to a source: "Filtering paths in
// directory 'acme':". The line before it names the directory of all sources.
var step = regexp.MustCompile(`\n +[A-Z][^'\n]* '([^']*)'(?:| with .*):\n`)

// Said is the end of what vendir printed, without the configuration before it:
// the source that it was at, when it says so, and what went wrong.
func (e *SyncError) Said() (source string, lines []string) {
	_, out, ok := strings.Cut(string(e.Output), "vendir: Error:")
	if !ok {
		out = string(e.Output)
	}
	if !ok && strings.Contains(out, "apiVersion: vendir.k14s.io/") { // something stopped it, and it said nothing of that
		return "", nil
	}
	if m := step.FindStringSubmatch(out); m != nil {
		source = m[1]
	}
	out, git, _ := strings.Cut(out, " (stderr: ")
	if lines, _ = Reasons(strings.TrimSuffix(strings.TrimSpace(git), ")")); len(lines) > 0 {
		return source, lines // else git said nothing, as when it is not there
	}
	var own strings.Builder
	for l := range strings.Lines(out) {
		if !strings.HasSuffix(strings.TrimSpace(l), ":") { // that is a step it was in
			own.WriteString(l)
		}
	}
	lines, _ = Reasons(own.String())
	return source, lines
}

// usual is what git and ssh also print when all goes well, and what git adds to
// whatever went wrong.
var usual = regexp.MustCompile(`^(@+$|Cloning into |From |[^!]* -> |hint: |remote: (Enumerating|Counting|Compressing|Total) |remote:( =+)?$|` +
	`Warning: Permanently added |warning: filtering not recognized |` +
	`fatal: Could not read from remote repository|Please make sure you have the correct access rights|and the repository exists)`)

// Reasons are the lines of what git or ssh printed that say what went wrong,
// each one once. all tells that there are no others. When none says it, they
// are all lines.
func Reasons(out string) (lines []string, all bool) {
	var every []string
	for l := range strings.Lines(out) {
		if l = strings.TrimSpace(l); l == "" || slices.Contains(every, l) {
			continue
		}
		every = append(every, l)
		if !usual.MatchString(l) {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		lines = every
	}
	return lines, len(lines) == len(every)
}

// quoted is what a tool printed, below the error that it belongs to. Each
// line has a mark: the text can name a borrowed file, and after a line break
// in that name the rest would read as a line of dotcrate.
func quoted(out []byte) string {
	if out = bytes.TrimSpace(out); len(out) == 0 {
		return ""
	}
	return "\n  | " + strings.ReplaceAll(string(out), "\n", "\n  | ")
}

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
	args := []string{"sync", "-f", "sources.yml", "--lock-file", manifest.LockName}
	if locked {
		args = append(args, "--locked")
	}
	if len(only) > 0 {
		names = only
		for _, src := range sources {
			if slices.Contains(only, src.Name) {
				// as vendir spells it: cleaned, with the system's separator
				args = append(args, "-d", filepath.Join("upstream", src.ContentPath))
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
	given := before
	if setPins != nil {
		if before == nil {
			return nil, ErrNoLock
		}
		if given, err = manifest.SetLockPins(before, setPins); err != nil {
			return nil, err
		}
	}
	if given != nil {
		// with the separator of this system, or vendir finds no nested path
		if given, err = manifest.NativeLock(given, filepath.Separator); err != nil {
			return nil, err
		}
	}
	defer func() {
		if err != nil {
			if rerr := putBackLock(lockPath, before, given, setPins != nil); rerr != nil {
				err = fmt.Errorf("%w; putting back the old %s also failed: %w", err, manifest.LockName, rerr)
			}
		}
	}()
	if !bytes.Equal(given, before) {
		if err := os.WriteFile(lockPath, given, 0o644); err != nil {
			return nil, err
		}
	}
	cmd := exec.CommandContext(ctx, "vendir", args...)
	// a git child of a killed vendir keeps its output pipes open; stop
	// waiting for them so a cancel returns
	cmd.WaitDelay = 2 * time.Second
	cmd.Dir = repoRoot
	cmd.Env = withGitConfig(childEnv(ctx),
		// Fetch commits only: vendir fetches every branch and tag of each
		// source, and for large repos (thousands of refs) the trees and
		// files behind them are gigabytes. Git fetches the trees and files
		// of the one commit checked out on demand.
		[2]string{"remote.origin.promisor", "true"},
		[2]string{"remote.origin.partialclonefilter", "tree:0"})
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
	// vendir rewrites the lock even when no commit moved: its git describe
	// labels change abbreviation length with how much history was fetched.
	// Unchanged pins keep the committed bytes, so the lock only shows a
	// diff when a pin really moved, or an entry without one came or went.
	var keep []byte
	if maps.Equal(pinsBefore, pinsAfter) && !keepLock {
		keep = before
	}
	return report, settleLock(lockPath, keep)
}

// settleLock leaves the lock with slashes in its paths, whatever vendir
// on this system wrote: keep, or the file as it is when keep is nil or has
// other entries.
func settleLock(path string, keep []byte) error {
	cur, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) && keep == nil {
		return nil
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if keep != nil && cur != nil {
		had, err := manifest.LockEntries(keep)
		if err != nil {
			return err
		}
		has, err := manifest.LockEntries(cur)
		if err != nil {
			return err
		}
		if !maps.Equal(had, has) {
			keep = nil
		}
	}
	if keep == nil {
		keep = cur
	}
	next, err := manifest.PortableLock(keep)
	if err != nil || bytes.Equal(next, cur) {
		return err
	}
	return os.WriteFile(path, next, 0o644)
}

// putBackLock undoes what a failed sync did to the lock: before comes
// back when the lock still holds the bytes given to vendir, or when
// those moved pins. Otherwise vendir wrote a lock of its own before the
// sync failed, which stays.
func putBackLock(path string, before, given []byte, moved bool) error {
	cur, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if before != nil && (moved || bytes.Equal(cur, given)) {
		if bytes.Equal(cur, before) {
			return nil
		}
		return os.WriteFile(path, before, 0o644)
	}
	return settleLock(path, nil)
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
	return fmt.Errorf("vendir's temporary clone could not be removed and can hold the source's password: delete %s (%s)", strings.Join(left, ", "), textfmt.EscapeError(err))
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
