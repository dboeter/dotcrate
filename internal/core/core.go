// Package core validates plans and applies them: install, uninstall, and
// status all interpret operation kinds through this one implementation.
// Core owns all mutation policy and contains no runtime-specific path
// decisions — every runtime path arrives inside a validated record.
package core

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/plan"
)

// PolicyManaged is the only render policy (the record argument).
const PolicyManaged = "managed"

// Status verdict codes.
const (
	StatusOK      = "OK"
	StatusMissing = "MISSING"
	StatusDrifted = "DRIFTED"
	StatusStale   = "STALE"
	StatusInvalid = "INVALID"
)

// Verdict is one machine-readable status result. Owner is empty for
// STALE: the destination is stated but no longer planned by anyone.
// Destination is always a file path; Key is the owned path (a JSON
// Pointer) for a merge destination, and Reason says why it is INVALID.
// Link is then the linked directory on the way to it, when that is why.
// Action is set only for STALE: what install does with the file or the
// key, which is not always a removal, since an edited one stays.
// Edited and Moved are set only for a DRIFTED file or key that install
// wrote. They say what is no longer as install wrote it: what is installed,
// and what the plan has for it. Removed is set only for a MISSING key that
// install wrote: somebody took it out. Rendered is set only for a planned key
// that no file of the config holds, as one that registers hook components.
type Verdict struct {
	Code        string
	Owner       string
	Destination string
	Key         string
	Reason      string
	Link        string
	Action      Action
	Edited      bool
	Moved       bool
	Removed     bool
	Rendered    bool
}

// Discrepancies returns the verdicts that are not OK: what status
// prints and what fails an install.
func Discrepancies(vs []Verdict) []Verdict {
	var out []Verdict
	for _, v := range vs {
		if v.Code != StatusOK {
			out = append(out, v)
		}
	}
	return out
}

// String is the machine-readable line: code|owner|destination, with
// #<owned path> after a merge destination and |<reason> after INVALID.
func (v Verdict) String() string {
	s := v.Code + "|" + v.Owner + "|" + v.Destination
	if v.Key != "" {
		s += "#" + v.Key
	}
	if v.Reason != "" {
		s += "|" + v.Reason
	}
	return s
}

// stateEntry is a whole-file entry (Hash or Seeded) or, for a merge
// destination, the owned paths dotcrate wrote (Keys) and the parent objects
// it created to hold them (Created, JSON Pointers), which a delete that
// empties them removes again.
type stateEntry struct {
	Hash    string              `json:"hash,omitempty"`
	Seeded  bool                `json:"seeded,omitempty"`
	Keys    map[string]keyState `json:"keys,omitempty"`
	Created []string            `json:"created,omitempty"`
	Format  string              `json:"format,omitempty"` // merge format; empty is JSON
}

// keyed reports whether the entry owns keys of a merge destination
// rather than the whole file.
func (e stateEntry) keyed() bool { return e.Keys != nil }

// state is the machine-local install state: one entry per placed
// destination. It exists so removal is provable after the repo moves on.
type state struct {
	// Home is the home directory that the paths in the file start with. They
	// are not relative to it, because v0.3.0 would then look for them below
	// its working directory.
	Home    string                `json:"home,omitempty"`
	Entries map[string]stateEntry `json:"entries"`
}

// settle makes the entries those of home, which can be a copy of the home
// that they were recorded in, or the same one under another name. It fails
// when they name anything outside the home that they were recorded in.
func (st *state) settle(home string) error {
	from := st.Home
	if from == "" {
		from = st.oldHome(home)
	}
	entries := map[string]stateEntry{}
	for _, dest := range slices.Sorted(maps.Keys(st.Entries)) {
		if !within(from, dest) {
			return fmt.Errorf("%s is outside the home directory %s; move the state file away and run dotcrate install", dest, from)
		}
		rel, _ := filepath.Rel(from, dest) // within asked the same
		entries[filepath.Join(home, rel)] = st.Entries[dest]
	}
	st.Entries = entries
	return nil
}

// oldHome is the home that a state of v0.3.0 or older was recorded in. It
// does not say, but those versions placed the skill index before anything
// else, in the state directory, so the home is the directory above that. A
// skill can hold a directory of the same name, but only deeper.
func (st state) oldHome(home string) string {
	found := ""
	for _, dest := range slices.Sorted(maps.Keys(st.Entries)) {
		dir := filepath.Dir(dest)
		if dir == StateDir(filepath.Dir(dir)) && (found == "" || len(dir) < len(found)) {
			found = dir
		}
	}
	if found == "" {
		return home
	}
	return filepath.Dir(found)
}

// StateDir holds everything dotcrate keeps per machine: install state,
// backups, locks, and generated files. Nothing goes in the config dir.
func StateDir(home string) string { return filepath.Join(home, ".dotcrate") }

// configKey names a config's per-config state under StateDir. Symlinks
// are resolved so one config has one key however it is reached; init's
// target may not exist yet, so that falls back to Clean.
func configKey(repoRoot string) string {
	key, err := filepath.EvalSymlinks(repoRoot)
	if err != nil {
		key = filepath.Clean(repoRoot)
	}
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:8])
}

// RepoLockPath is the config's repo lock. It lives in the state dir,
// keyed by the config's path, so dotcrate writes nothing into the config and
// two configs never contend.
func RepoLockPath(home, repoRoot string) string {
	return filepath.Join(StateDir(home), "repos", configKey(repoRoot)+".lock")
}

// SnapshotDir is the config's upstream snapshot root: fetch and lock
// keep each source's tree from before a sync that changed it here.
func SnapshotDir(home, repoRoot string) string {
	return filepath.Join(StateDir(home), "upstream-snapshots", configKey(repoRoot))
}

// HistoryPath is the config's source history (internal/history): what
// each update did on this machine, and why. Losing it loses no record
// that install, status or an approval needs (ADR 0020).
func HistoryPath(home, repoRoot string) string {
	return filepath.Join(StateDir(home), "source-history", configKey(repoRoot)+".jsonl")
}

func statePath(home string) string { return filepath.Join(StateDir(home), "state.json") }

// BackupRoot is the directory of every backup on this machine.
func BackupRoot(home string) string { return filepath.Join(StateDir(home), "backups") }

// machineLockPath serializes every dotcrate process that writes install state
// on this machine.
func machineLockPath(home string) string { return filepath.Join(StateDir(home), "lock") }

// StateError is an install state that DotCrate cannot go by. The way out is to
// move the file away and install again.
type StateError struct {
	Path string
	Err  error
}

func (e *StateError) Error() string { return "state " + e.Path + ": " + e.Err.Error() }
func (e *StateError) Unwrap() error { return e.Err }

func loadState(home string) (state, error) {
	st := state{Entries: map[string]stateEntry{}}
	data, err := readState(statePath(home))
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err = json.Unmarshal(data, &st); err == nil {
		err = st.settle(filepath.Clean(home))
	}
	if err != nil {
		return st, &StateError{statePath(home), err}
	}
	return st, nil
}

// maxState bounds the install state read into memory. An entry takes
// about 200 bytes, so a real state stays far below it.
const maxState = 64 << 20

// readState reads the state file, which may be reached through a link.
// Anything but a regular file is refused: reading a FIFO would wait
// forever, and a device may never end.
func readState(p string) ([]byte, error) {
	fi, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, &StateError{p, errors.New("not a regular file")}
	}
	f, err := OpenRead(p)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	// again on the open file: p may have been replaced since
	if fi, err = f.Stat(); err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, &StateError{p, errors.New("not a regular file")}
	}
	if fi.Size() > maxState {
		return nil, &StateError{p, fmt.Errorf("%d bytes, over the limit of %d", fi.Size(), maxState)}
	}
	return io.ReadAll(io.LimitReader(f, maxState))
}

func saveState(home string, st state) error {
	st.Home = filepath.Clean(home)
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic(statePath(home), data); err != nil {
		return fmt.Errorf("cannot save what DotCrate manages now: %w", err)
	}
	return nil
}

// writeAtomic writes data via a temp file and atomic rename, so a failed
// write can never truncate an existing destination.
func writeAtomic(dest string, data []byte) error { return writeAtomicMode(dest, data, 0o644) }

func writeAtomicMode(dest string, data []byte, mode fs.FileMode) error {
	return stageAndRename(dest, data, mode, nil)
}

// stageAndRename writes data to a temp file beside dest with mode, runs
// beforeRename (when set) once the bytes are staged, and renames the temp
// file over dest unless beforeRename fails.
func stageAndRename(dest string, data []byte, mode fs.FileMode, beforeRename func() error) error {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".dotcrate-*")
	if err != nil {
		return writing(dest, err)
	}
	// best-effort cleanup; on success the rename already consumed the file
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, werr := tmp.Write(data)
	if err := cmp.Or(werr, tmp.Chmod(mode), tmp.Close()); err != nil {
		return writing(dest, err)
	}
	if beforeRename != nil {
		if err := beforeRename(); err != nil {
			return err
		}
	}
	return writing(dest, os.Rename(tmp.Name(), dest))
}

// writing is err about dest, since nobody knows the temp file.
func writing(dest string, err error) error {
	if err == nil {
		return nil
	}
	why := err
	if p := (*fs.PathError)(nil); errors.As(err, &p) {
		why = p.Err
	} else if l := (*os.LinkError)(nil); errors.As(err, &l) {
		why = l.Err
	}
	return &fs.PathError{Op: "write", Path: dest, Err: why}
}

// ErrNotPlaced and ErrSourceMoved are Adopt's refusals: install never
// placed dest, or what the plan renders there is no longer what install
// wrote, so the installed copy is not a runtime edit of the current
// source.
var (
	ErrNotPlaced   = errors.New("not placed by install")
	ErrSourceMoved = errors.New("its source or the plan changed since the last install")
)

// Adopt records that dest's runtime edit became source. Under the
// machine lock it checks that install placed rendered at dest, calls
// writeSource, then records installed as what install placed there, so
// uninstall and prune still own the file. It never writes dest. Lock
// contention or a refusal leaves both the source and the state as they
// were.
func Adopt(home, dest string, rendered, installed []byte, writeSource func() error) error {
	release, err := flock.Acquire(machineLockPath(home))
	if err != nil {
		return err
	}
	defer release()
	st, err := loadState(home)
	if err != nil {
		return err
	}
	dest = filepath.Clean(dest)
	e, ok := st.Entries[dest]
	switch {
	case !ok || e.Seeded:
		return ErrNotPlaced
	case e.Hash != hashOf(rendered):
		return ErrSourceMoved
	}
	if err := writeSource(); err != nil {
		return err
	}
	st.Entries[dest] = stateEntry{Hash: hashOf(installed)}
	return saveState(home, st)
}

// isLink reports whether dest is a symlink. A link at a render
// destination is another installer's: install replaces it with a regular
// file even when its target holds the planned bytes, and status reports
// it DRIFTED until then.
func isLink(dest string) bool {
	fi, err := os.Lstat(dest)
	return err == nil && fi.Mode()&fs.ModeSymlink != 0
}

func hashOf(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// RecordError is a failure on one record of the plan. An interface for people
// can show Err alone, which names the path.
type RecordError struct {
	Record plan.Record
	Err    error
}

func (e *RecordError) Error() string {
	return fmt.Sprintf("owner %s: record %q: %v", e.Record.Owner, e.Record.Line(), e.Err)
}

func (e *RecordError) Unwrap() error { return e.Err }

func recordErr(r plan.Record, err error) error { return &RecordError{r, err} }

// ErrClaimed: two records of the plan are for one destination, as when two
// components install under one name.
var ErrClaimed = errors.New("destination already claimed")

// OverlapError: two records of the plan set one key of a settings file, as
// when a hook and a settings file of the config register the same event.
type OverlapError struct{ Path, Other, Owner string }

func (e *OverlapError) Error() string {
	return fmt.Sprintf("owned path %s overlaps %s owned by %s", e.Path, e.Other, e.Owner)
}

// Validate checks the whole plan before any mutation and fails closed.
// Every error names the owner and the offending record. An include list
// that expands to zero records is rejected by the adapters, which own
// include lists, not here.
func Validate(cfg plan.Config, home string, records []plan.Record) error {
	repo := filepath.Clean(cfg.RepoRoot)
	if !filepath.IsAbs(repo) {
		return fmt.Errorf("repo root %q not absolute", cfg.RepoRoot)
	}
	home = filepath.Clean(home)
	if !filepath.IsAbs(home) {
		return fmt.Errorf("home %q not absolute", home)
	}
	claimed := map[string]plan.Record{}
	merged := map[string][]owned{}
	for _, r := range records {
		if err := validateRecord(cfg, repo, home, r); err != nil {
			return recordErr(r, err)
		}
		dest := filepath.Clean(r.Destination)
		prev, dup := claimed[dest]
		if dup && (prev.Kind != plan.KindMerge || r.Kind != plan.KindMerge) {
			return recordErr(r, fmt.Errorf("%w by owner %s record %q", ErrClaimed, prev.Owner, prev.Line()))
		}
		if dup && prev.Argument != r.Argument {
			return recordErr(r, fmt.Errorf("merge format %s differs from %s of owner %s record %q at the same destination", r.Argument, prev.Argument, prev.Owner, prev.Line()))
		}
		if !dup {
			claimed[dest] = r
		}
		if r.Kind != plan.KindMerge {
			continue
		}
		// merge records may share a destination while no owned path
		// equals or prefixes another
		paths, err := fragmentPaths(cfg, r)
		if err != nil {
			return recordErr(r, err)
		}
		for _, p := range paths {
			for _, q := range merged[dest] {
				if overlaps(p.segs, q.segs) {
					return recordErr(r, &OverlapError{p.ptr, q.ptr, q.owner})
				}
			}
		}
		merged[dest] = append(merged[dest], paths...)
	}
	return nil
}

// ValidateInstall is Validate plus the checks that only a write needs:
// no record may target a secret-shaped destination. Install, check and
// the dry run use it; uninstall and status use Validate, so a plan an
// older dotcrate installed can still be removed and inspected.
func ValidateInstall(cfg plan.Config, home string, records []plan.Record) error {
	if err := Validate(cfg, home, records); err != nil {
		return err
	}
	home = filepath.Clean(home)
	for _, r := range records {
		if err := checkSecret(home, filepath.Clean(r.Destination)); err != nil {
			return recordErr(r, err)
		}
	}
	return nil
}

func checkSecret(home, dest string) error {
	if why := secretShaped(home, dest); why != "" {
		return fmt.Errorf("destination %q is secret-shaped: %s, and dotcrate writes none. Remove the file, exclude the component for this runtime, or rename it with an override when its name is the reason", dest, why)
	}
	return nil
}

func validateRecord(cfg plan.Config, repo, home string, r plan.Record) error {
	for _, f := range []string{r.Kind, r.Owner, r.Source, r.Destination, r.Argument} {
		if strings.ContainsAny(f, "|\n\x00") {
			return fmt.Errorf("field %q contains a forbidden character", f)
		}
	}
	if r.Kind != plan.KindRender && r.Kind != plan.KindSeed && r.Kind != plan.KindMerge {
		return fmt.Errorf("unknown kind %q", r.Kind)
	}
	if !plan.OwnerRegistered(r.Owner) {
		return fmt.Errorf("unregistered owner %q", r.Owner)
	}
	for _, p := range []string{r.Source, r.Destination} {
		if p == "" {
			return errors.New("empty path")
		}
		if !filepath.IsAbs(p) {
			return fmt.Errorf("path %q not absolute", p)
		}
		if hasDotDot(p) {
			return fmt.Errorf("path %q contains an unresolved .. segment", p)
		}
	}
	if !within(repo, r.Source) && !slices.ContainsFunc(cfg.Added, func(c components.Component) bool { return within(c.Path, r.Source) }) {
		return fmt.Errorf("source %q resolves outside the repository", r.Source)
	}
	dest := filepath.Clean(r.Destination)
	if dest == home {
		return errors.New("destination is $HOME itself")
	}
	switch r.Kind {
	case plan.KindSeed:
		if r.Argument != "" {
			return fmt.Errorf("seed takes no argument, got %q", r.Argument)
		}
		if r.Renderer != "" {
			return fmt.Errorf("seed takes no renderer, got %q", r.Renderer)
		}
		return validateManagedDest(repo, home, dest)
	case plan.KindMerge:
		if _, ok := formats[r.Argument]; !ok {
			return fmt.Errorf("unknown merge format %q", r.Argument)
		}
		// a renderer builds a fragment dotcrate must not write into the config (ADR 0009)
		if _, ok := rendererFor(r.Renderer); r.Renderer != "" && !ok {
			return fmt.Errorf("unknown renderer %q", r.Renderer)
		}
		return validateManagedDest(repo, home, dest)
	default: // render
		if _, ok := rendererFor(r.Renderer); !ok {
			return fmt.Errorf("unknown renderer %q", r.Renderer)
		}
		if r.Argument != PolicyManaged {
			return fmt.Errorf("unknown renderer policy %q", r.Argument)
		}
		return validateManagedDest(repo, home, dest)
	}
}

// validateManagedDest: installs write nothing inside the repository
// and never escape $HOME.
func validateManagedDest(repo, home, dest string) error {
	if !within(home, dest) {
		return fmt.Errorf("destination %q escapes the allowed root %q", dest, home)
	}
	if within(repo, dest) {
		return fmt.Errorf("destination %q resolves inside the repository", dest)
	}
	return nil
}

func within(root, p string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(p))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

// hasDotDot splits on every separator the OS accepts: Windows takes
// both / and \, so C:\home/../x must count as an unresolved "..".
func hasDotDot(p string) bool {
	for _, seg := range strings.FieldsFunc(p, func(r rune) bool { return r < 128 && os.IsPathSeparator(uint8(r)) }) {
		if seg == ".." {
			return true
		}
	}
	return false
}

// saveStateOnReturn writes the state back when the surrounding apply
// returns; the apply error wins over a save error. st's map is shared
// with the caller, so mutations after the defer are saved.
func saveStateOnReturn(home string, st state, err *error) {
	if serr := saveState(home, st); serr != nil && *err == nil {
		*err = serr
	}
}

// ApplyInstall validates the whole plan, applies each record in order,
// then prunes stated destinations that are no longer planned. The
// install state is written after apply even when a record fails partway.
func ApplyInstall(cfg plan.Config, home string, records []plan.Record) (reports []string, err error) {
	if err := ValidateInstall(cfg, home, records); err != nil {
		return nil, err
	}
	release, err := flock.Acquire(machineLockPath(home))
	if err != nil {
		return nil, err
	}
	defer release()
	st, err := loadState(home)
	if err != nil {
		return nil, err
	}
	if err := gateDirs(home, st, records); err != nil {
		return nil, err
	}
	if err := gateFiles(home, st, records); err != nil {
		return nil, err
	}
	groups := groupMerges(records)
	if err := gateMerge(cfg, st, groups, true); err != nil {
		return nil, err
	}
	defer saveStateOnReturn(home, st, &err)
	planned := map[string]bool{}
	for _, r := range records {
		dest := filepath.Clean(r.Destination)
		planned[dest] = true
		if r.Kind == plan.KindMerge {
			if recs, first := groups.take(dest); first {
				rep, aerr := applyMerge(cfg, home, st, dest, recs)
				reports = append(reports, rep...)
				if aerr != nil {
					return reports, recordErr(r, aerr)
				}
			}
			continue
		}
		rep, aerr := applyRecord(cfg, home, st, r)
		reports = append(reports, rep...)
		if aerr != nil {
			return reports, recordErr(r, aerr)
		}
	}
	// prune: every stated destination absent from the new plan gets the
	// uninstall semantics; seeded destinations are never touched.
	rep, err := prune(cfg, home, st, planned, supersededDirs(records), false)
	reports = append(reports, rep...)
	if err != nil {
		return reports, err
	}
	// Surviving every write is not success; agreeing with the plan is.
	// This runs under the machine lock, against the in-memory state.
	vs, err := verdicts(cfg, home, st, records)
	if err != nil {
		return reports, fmt.Errorf("verify after install: %w", err)
	}
	if bad := Discrepancies(vs); len(bad) > 0 {
		return reports, &VerifyError{bad}
	}
	return reports, nil
}

// VerifyError is an install that wrote everything, after which Verdicts are not
// as planned. Another program can do that in between.
type VerifyError struct{ Verdicts []Verdict }

func (e *VerifyError) Error() string {
	out := "installed state disagrees with the plan after install:"
	for _, v := range e.Verdicts {
		out += "\n" + v.String()
	}
	return out
}

// applyRecord places one render or seed record, and reports what a render
// replaced that dotcrate did not write.
func applyRecord(cfg plan.Config, home string, st state, r plan.Record) ([]string, error) {
	dest := filepath.Clean(r.Destination)
	switch r.Kind {
	case plan.KindRender:
		render, _ := rendererFor(r.Renderer)
		data, err := render(cfg, r.Source, r.Destination)
		if err != nil {
			return nil, fmt.Errorf("renderer %s: %w", r.Renderer, err)
		}
		action, cur, err := renderAction(dest, data)
		if err != nil {
			return nil, err
		}
		var reports []string
		if overwrites(action, dest, cur, st.Entries[dest]) {
			reports = []string{overwroteLine(action, dest)} // before the write: it reads the link that the write replaces
		}
		if action == ActionReplace {
			if err := backup(home, dest, cur); err != nil {
				return nil, err
			}
		}
		if action != ActionNone { // none: already the desired bytes, so reapplying is byte-stable
			if err := writeAtomic(dest, data); err != nil {
				return nil, err
			}
		}
		st.Entries[dest] = stateEntry{Hash: hashOf(data)}
		return reports, nil
	case plan.KindSeed:
		if _, err := os.Lstat(dest); err == nil {
			// exists: user-owned, never compared or overwritten; flag it
			// seeded so prune never touches it.
			st.Entries[dest] = stateEntry{Seeded: true}
			return nil, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		data, err := os.ReadFile(r.Source)
		if err != nil {
			return nil, err
		}
		if err := writeAtomic(dest, data); err != nil {
			return nil, err
		}
		st.Entries[dest] = stateEntry{Seeded: true}
	}
	return nil, nil
}

// overwroteLine reports a render that overwrites. A link gets its target,
// which is what the user needs to put it back.
func overwroteLine(action Action, dest string) string {
	if !isLink(dest) {
		return fmt.Sprintf("OVERWROTE %s (backed up)", dest)
	}
	target, _ := os.Readlink(dest) // best effort: only the text of the report
	what := "is unchanged"
	if action == ActionReplaceLink {
		what = "does not exist"
	}
	return fmt.Sprintf("OVERWROTE %s (a link to %s, which %s)", dest, target, what)
}

// backupDir mirrors dest under the backup root. A drive or UNC volume
// becomes a plain leading directory (C:\x mirrors as C\x), since a colon
// cannot appear inside a Windows path; on unix the volume is empty.
func backupDir(home, dest string) string {
	vol := filepath.VolumeName(dest)
	prefix := strings.NewReplacer(":", "", `\`, "_", "/", "_").Replace(vol)
	return filepath.Join(BackupRoot(home), prefix, strings.TrimLeft(dest[len(vol):], `\/`))
}

var now = time.Now // replaced by a test

// createStamped creates a file in dir named after t. The Windows clock
// moves in steps, so a name can exist already: the next free one is later
// in order, and no earlier backup is overwritten.
func createStamped(dir string, t time.Time) (*os.File, error) {
	for {
		f, err := os.OpenFile(filepath.Join(dir, t.UTC().Format("20060102T150405.000000000")), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if !errors.Is(err, fs.ErrExist) {
			return f, err
		}
		t = t.Add(1)
	}
}

// backup snapshots data under the backup root, mirroring the destination
// path, keeping the five newest generations per destination.
func backup(home, dest string, data []byte) error {
	dir := backupDir(home, dest)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// 0600: a backed-up settings file may hold secrets (env tokens)
	f, err := createStamped(dir, now())
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	names, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		return err
	}
	sort.Strings(names)
	for len(names) > 5 {
		if err := os.Remove(names[0]); err != nil {
			return err
		}
		names = names[1:]
	}
	return nil
}

// Backups returns the backup generations of dest, oldest first, as file
// paths. A destination never backed up has none.
func Backups(home, dest string) ([]string, error) {
	entries, err := os.ReadDir(backupDir(home, filepath.Clean(dest)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.Type().IsRegular() {
			out = append(out, filepath.Join(backupDir(home, filepath.Clean(dest)), e.Name()))
		}
	}
	sort.Strings(out)
	return out, nil
}

// removeOwned applies uninstall semantics to one stated destination:
// ownership is proved from the recorded hash, never from the repo.
// Drifted files are backed up and reported, never silently destroyed;
// they stay in place unless a planned file superseded them.
func removeOwned(home string, st state, dest string, e stateEntry, superseded bool) ([]string, error) {
	action, cur, err := removeAction(dest, e, superseded)
	if err != nil {
		return nil, err
	}
	switch action {
	case ActionReleaseOther:
		// another installer's link, whatever its target holds: dotcrate placed a
		// regular file here, so the link is not dotcrate's to delete
		delete(st.Entries, dest)
		what := "special file"
		if isLink(dest) {
			what = "symlink"
		} else if fi, err := os.Stat(dest); err == nil && fi.IsDir() {
			what = "directory"
		}
		return []string{fmt.Sprintf("DRIFTED %s left in place (a %s dotcrate did not place)", dest, what)}, nil
	case ActionNone: // already gone
		delete(st.Entries, dest)
		return nil, nil
	case ActionDelete:
		if err := os.Remove(dest); err != nil {
			return nil, err
		}
		delete(st.Entries, dest)
		removeEmptyParents(home, dest)
		return nil, nil
	}
	if err := backup(home, dest, cur); err != nil {
		return nil, err
	}
	if action == ActionRetire {
		if err := os.Remove(dest); err != nil {
			return nil, err
		}
		delete(st.Entries, dest)
		return []string{fmt.Sprintf("DRIFTED %s removed (backed up); the installed file that replaces it has another name", dest)}, nil
	}
	delete(st.Entries, dest)
	return []string{fmt.Sprintf("DRIFTED %s left in place (backed up)", dest)}, nil
}

// removeEmptyParents removes the directories above dest that its removal
// left empty, up to but never including home. Core cannot name a runtime's
// component roots (skills, agents), so an emptied root goes too; it holds no data and the next
// install recreates it. Best effort: os.Remove refuses a non-empty
// directory, and any refusal (or a symlinked directory) ends the climb.
func removeEmptyParents(home, dest string) {
	home = filepath.Clean(home)
	for dir := filepath.Dir(dest); dir != home && within(home, dir); dir = filepath.Dir(dir) {
		fi, err := os.Lstat(dir)
		if err != nil || fi.Mode()&fs.ModeSymlink != 0 || os.Remove(dir) != nil {
			return
		}
	}
}

// prune removes the stated destinations planned does not name: first
// every merge destination's owned paths, then the files, so no
// interruption leaves a registration whose script is already gone. A
// seeded file is never touched; uninstall (dropSeeds) drops its entry,
// install's prune keeps it. An edited file in a superseded directory
// (supersededDirs) goes after its backup instead of staying.
func prune(cfg plan.Config, home string, st state, planned, superseded map[string]bool, dropSeeds bool) ([]string, error) {
	var reports []string
	dests := slices.Sorted(maps.Keys(st.Entries))
	for _, keyed := range []bool{true, false} {
		for _, dest := range dests {
			e, ok := st.Entries[dest]
			if !ok || planned[dest] || e.keyed() != keyed {
				continue
			}
			var rep []string
			var err error
			switch {
			case e.Seeded:
				if dropSeeds {
					delete(st.Entries, dest)
				}
			case keyed:
				rep, err = pruneMerge(cfg, home, st, dest)
			default:
				rep, err = removeOwned(home, st, dest, e, superseded[filepath.Dir(dest)])
			}
			reports = append(reports, rep...)
			if err != nil {
				return reports, fmt.Errorf("prune %s: %w", dest, err)
			}
		}
	}
	return reports, nil
}

// ApplyUninstall removes everything dotcrate placed, planned or not, in three
// steps: every merge destination's owned paths, then the planned files
// in reverse plan order, then the stated files the plan no longer names.
// Settings go first so no interruption leaves a registration whose
// script is already gone. Seeded files survive; their entries go.
func ApplyUninstall(cfg plan.Config, home string, records []plan.Record) (reports []string, err error) {
	if err := Validate(cfg, home, records); err != nil {
		return nil, err
	}
	release, err := flock.Acquire(machineLockPath(home))
	if err != nil {
		return nil, err
	}
	defer release()
	st, err := loadState(home)
	if err != nil {
		return nil, err
	}
	if err := gateDirs(home, st, records); err != nil {
		return nil, err
	}
	groups := groupMerges(records)
	if err := gateMerge(cfg, st, groups, false); err != nil {
		return nil, err
	}
	defer saveStateOnReturn(home, st, &err)
	planned := plannedDests(records)
	// 1. settings: the planned merge destinations, then (through prune's
	// first pass) the unplanned ones
	for _, dest := range slices.Sorted(maps.Keys(groups)) {
		rep, rerr := uninstallMerge(cfg, home, st, dest)
		reports = append(reports, rep...)
		if rerr != nil {
			return reports, recordErr(groups[dest][0], rerr)
		}
	}
	unplannedMerges := maps.Clone(planned)
	for dest, e := range st.Entries {
		if !e.keyed() {
			unplannedMerges[dest] = true // files wait for step 3
		}
	}
	rep, err := prune(cfg, home, st, unplannedMerges, nil, true)
	reports = append(reports, rep...)
	if err != nil {
		return reports, err
	}
	// 2. the planned files, in reverse plan order
	for i := len(records) - 1; i >= 0; i-- {
		r := records[i]
		dest := filepath.Clean(r.Destination)
		if r.Kind == plan.KindMerge {
			continue
		}
		if r.Kind == plan.KindSeed {
			// user-owned: the file survives; only the entry goes.
			delete(st.Entries, dest)
			continue
		}
		e, ok := st.Entries[dest]
		if !ok {
			continue // never stated: nothing proves ownership
		}
		rep, rerr := removeOwned(home, st, dest, e, false)
		reports = append(reports, rep...)
		if rerr != nil {
			return reports, recordErr(r, rerr)
		}
	}
	// 3. the stated files the plan no longer names
	rep, err = prune(cfg, home, st, planned, nil, true)
	return append(reports, rep...), err
}

// Status reports drift per record. Seeded destinations are never
// compared. STALE covers stated destinations no longer planned.
func Status(cfg plan.Config, home string, records []plan.Record) ([]Verdict, error) {
	if err := Validate(cfg, home, records); err != nil {
		return nil, err
	}
	st, err := loadState(home)
	if err != nil {
		return nil, err
	}
	return verdicts(cfg, home, st, records)
}

// plannedDests is the set of cleaned destinations records claim.
func plannedDests(records []plan.Record) map[string]bool {
	out := map[string]bool{}
	for _, r := range records {
		out[filepath.Clean(r.Destination)] = true
	}
	return out
}

// supersededDirs is the set of directories where a planned file takes the
// place of every file an earlier install placed (plan.Record.Supersedes).
func supersededDirs(records []plan.Record) map[string]bool {
	out := map[string]bool{}
	for _, r := range records {
		if r.Supersedes {
			out[filepath.Dir(filepath.Clean(r.Destination))] = true
		}
	}
	return out
}

func verdicts(cfg plan.Config, home string, st state, records []plan.Record) ([]Verdict, error) {
	var out []Verdict
	planned, superseded := plannedDests(records), supersededDirs(records)
	groups := groupMerges(records)
	for _, r := range records {
		dest := filepath.Clean(r.Destination)
		if lerr := linkedDir(home, dest); lerr != nil {
			// one INVALID per merge destination, as mergeVerdicts reports
			if _, first := groups.take(dest); r.Kind != plan.KindMerge || first {
				out = append(out, Verdict{Code: StatusInvalid, Owner: r.Owner, Destination: dest, Reason: lerr.Error(), Link: linkOf(lerr)})
			}
			continue
		}
		perr := placeFor(home, dest)
		if perr == nil && r.Kind == plan.KindRender {
			perr = readable(dest)
		}
		if perr != nil { // as install, which refuses it (gateFiles)
			if _, first := groups.take(dest); r.Kind != plan.KindMerge || first {
				out = append(out, Verdict{Code: StatusInvalid, Owner: r.Owner, Destination: dest, Reason: perr.Error()})
			}
			continue
		}
		if r.Kind == plan.KindMerge {
			if recs, first := groups.take(dest); first {
				vs, err := mergeVerdicts(cfg, st, dest, recs)
				if err != nil {
					return nil, err
				}
				out = append(out, vs...)
			}
			continue
		}
		if r.Kind == plan.KindSeed {
			continue
		}
		render, _ := rendererFor(r.Renderer)
		want, rerr := render(cfg, r.Source, r.Destination)
		if rerr != nil {
			return nil, recordErr(r, rerr)
		}
		cur, cerr := ReadInstalled(dest)
		switch {
		case errors.Is(cerr, fs.ErrNotExist):
			out = append(out, Verdict{Code: StatusMissing, Owner: r.Owner, Destination: dest})
		case cerr != nil:
			return nil, recordErr(r, cerr)
		case bytes.Equal(cur, want) && !isLink(dest):
			out = append(out, Verdict{Code: StatusOK, Owner: r.Owner, Destination: dest})
		default:
			v := Verdict{Code: StatusDrifted, Owner: r.Owner, Destination: dest}
			if e, ok := st.Entries[dest]; ok && !e.Seeded {
				v.Edited, v.Moved = e.Hash != hashOf(cur), e.Hash != hashOf(want)
			}
			out = append(out, v)
		}
	}
	for _, dest := range slices.Sorted(maps.Keys(st.Entries)) {
		e := st.Entries[dest]
		switch {
		case planned[dest] || e.Seeded:
		case linkedDir(home, dest) != nil:
			// install and uninstall refuse it (gateDirs), so it is not STALE
			lerr := linkedDir(home, dest)
			out = append(out, Verdict{Code: StatusInvalid, Destination: dest, Reason: lerr.Error(), Link: linkOf(lerr)})
		case e.keyed():
			out = append(out, staleKeys(cfg, st, dest, nil, nil)...)
		default:
			action, _, err := removeAction(dest, e, superseded[filepath.Dir(dest)])
			if err != nil {
				action = ActionRefuse // as install does (gateFiles)
			}
			out = append(out, Verdict{Code: StatusStale, Destination: dest, Action: action})
		}
	}
	return out, nil
}
