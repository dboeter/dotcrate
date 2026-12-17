package fetch

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dboeter/dotcrate/internal/manifest"
)

// SnapshotsKept is how many snapshots each source keeps, as for backups.
const SnapshotsKept = 5

// stagingPrefix marks a snapshot being written; prune and LatestSnapshot
// skip it, and the next sync removes one a crash left behind.
const stagingPrefix = ".staging-"

// stageSnapshots copies upstream/<source>/ for each named source that
// exists, except those in skip, into a staging dir under root/<source>/,
// streaming file by file, and returns the staging dir and its final name
// per source. Nothing is staged when root is empty. Callers hold the
// repo lock exclusively, so no other sync of this config stages beside
// them.
//
// The copy is written before vendir runs: once vendir has rewritten a
// source, a snapshot that cannot be written means the old tree is gone
// (failure matrix: block before vendir). skip is how a no-op fetch
// avoids the copy instead (see unchangedSince).
func stageSnapshots(repoRoot, root string, names []string, pins map[string]string, skip map[string]bool) (_ map[string][2]string, err error) {
	if root == "" {
		return nil, nil
	}
	staged := map[string][2]string{}
	defer func() {
		if err != nil {
			for _, s := range staged {
				_ = os.RemoveAll(s[0])
			}
		}
	}()
	stamp := time.Now().UTC().Format("20060102T150405.000000000")
	for _, name := range slices.Compact(slices.Sorted(slices.Values(names))) {
		if skip[name] {
			continue
		}
		src := filepath.Join(repoRoot, "upstream", name)
		if fi, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) || (err == nil && !fi.IsDir()) {
			continue
		} else if err != nil {
			return nil, err
		}
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		if err := removeStaging(dir); err != nil {
			return nil, err
		}
		tmp, err := os.MkdirTemp(dir, stagingPrefix)
		if err != nil {
			return nil, err
		}
		staged[name] = [2]string{tmp, filepath.Join(dir, stamp+"_"+shortPin(pins, name))}
		if err := copyTree(src, tmp); err != nil {
			return nil, err
		}
	}
	return staged, nil
}

// copyTree copies the files walkTree visits under src into dst, one at
// a time, so no tree is held in memory. A symlink is written as a file
// holding "symlink:<target>", as ReadTree reads it.
func copyTree(src, dst string) error {
	return walkTree(src, func(rel, path string, d fs.DirEntry) error {
		p := filepath.Join(dst, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.WriteFile(p, []byte(symlinkPrefix+target), 0o644)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }()
		out, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		_, cerr := io.Copy(out, in)
		return errors.Join(cerr, out.Close())
	})
}

// syncedFile records, per source, the fingerprint of its last successful
// sync; snapshotNames skips it (dot name).
const syncedFile = ".synced"

// fingerprint is what a source's last sync recorded: one hash each over
// its sources.yml entry, its lock pins, and its files, on three lines.
// Kept apart so install can tell a pulled bump (pins and files moved
// together) from a tree that went stale here (fetch.Stale).
func fingerprint(name string, sources []manifest.Source, pins, files map[string]string) string {
	entry, pin, tree := sha256.New(), sha256.New(), sha256.New()
	for _, src := range sources {
		if src.Name == name {
			_, _ = fmt.Fprintf(entry, "source %q %q %q %q %q %q\n", src.ContentPath, src.URL, src.Ref, src.NewRootPath, src.IncludePaths, src.Name)
			// only when set, so a record written before this field counted
			// still matches and does not force a fetch
			if len(src.ExcludePaths) > 0 {
				_, _ = fmt.Fprintf(entry, "exclude %q\n", src.ExcludePaths)
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(pins)) {
		if rel, _ := strings.CutPrefix(k, "upstream/"); rel == name || strings.HasPrefix(rel, name+"/") {
			_, _ = fmt.Fprintf(pin, "pin %q %q\n", k, pins[k])
		}
	}
	prefix := "upstream/" + name + "/"
	for _, k := range slices.Sorted(maps.Keys(files)) {
		if strings.HasPrefix(k, prefix) {
			_, _ = fmt.Fprintf(tree, "file %q %s\n", k, files[k])
		}
	}
	return hex.EncodeToString(entry.Sum(nil)) + "\n" + hex.EncodeToString(pin.Sum(nil)) + "\n" + hex.EncodeToString(tree.Sum(nil))
}

// unchangedSince returns the sources whose fingerprint matches the one
// recorded after the last successful sync. vendir --locked reproduces
// such a source exactly (same pin, same entry, same files), so fetch
// skips its snapshot copy. Update never skips: it may move a ref.
func unchangedSince(root string, names []string, sources []manifest.Source, pins, files map[string]string) map[string]bool {
	if root == "" {
		return nil
	}
	out := map[string]bool{}
	for _, name := range names {
		rec, err := os.ReadFile(filepath.Join(root, name, syncedFile))
		if err == nil && string(rec) == fingerprint(name, sources, pins, files) {
			out[name] = true
		}
	}
	return out
}

// recordSynced writes each source's fingerprint after a successful sync,
// leaving one that already matches untouched.
func recordSynced(root string, names []string, sources []manifest.Source, pins, files map[string]string) error {
	if root == "" {
		return nil
	}
	var errs []error
	for _, name := range names {
		fp := fingerprint(name, sources, pins, files)
		p := filepath.Join(root, name, syncedFile)
		if rec, err := os.ReadFile(p); err == nil && string(rec) == fp {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, os.WriteFile(p, []byte(fp), 0o644))
	}
	return errors.Join(errs...)
}

// commitSnapshots keeps the staged snapshot of every source the report
// touched, drops the rest, and prunes each source to the newest
// SnapshotsKept.
func commitSnapshots(root string, staged map[string][2]string, report []Change) error {
	touched := map[string]bool{}
	for _, c := range report {
		touched[sourceOf(c.Path)] = true
	}
	var errs []error
	for name, s := range staged {
		if !touched[name] {
			errs = append(errs, os.RemoveAll(s[0]))
			continue
		}
		if err := os.Rename(s[0], s[1]); err != nil {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, prune(filepath.Join(root, name)))
	}
	return errors.Join(errs...)
}

// sourceOf is the source a report path (upstream/<source>/...) is under.
func sourceOf(path string) string {
	rel, _ := strings.CutPrefix(path, "upstream/")
	name, _, _ := strings.Cut(rel, "/")
	return name
}

// unsnapshotted warns, in source order, for each source the no-op check
// skipped that the sync touched anyway: its previous tree was not kept.
func unsnapshotted(skip map[string]bool, touched []Change) []Change {
	var out []Change
	for _, name := range slices.Sorted(maps.Keys(skip)) {
		if slices.ContainsFunc(touched, func(c Change) bool { return sourceOf(c.Path) == name }) {
			out = append(out, Change{Kind: ChangeNoSnapshot, Path: "upstream/" + name})
		}
	}
	return out
}

// shortPin names a snapshot after the pin it was taken at: the source's
// content path pin (the first, sorted, when it has several), cut to 12
// characters, or "unpinned".
func shortPin(pins map[string]string, name string) string {
	var keys []string
	for k := range pins {
		rel, _ := strings.CutPrefix(k, "upstream/")
		if first, _, _ := strings.Cut(rel, "/"); first == name {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return "unpinned"
	}
	slices.Sort(keys)
	sha := pins[keys[0]]
	if len(sha) > 12 {
		sha = sha[:12]
	}
	return sha
}

func snapshotNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	slices.Sort(out) // names lead with a UTC timestamp: oldest first
	return out, nil
}

func prune(dir string) error {
	names, err := snapshotNames(dir)
	if err != nil {
		return err
	}
	for len(names) > SnapshotsKept {
		if err := os.RemoveAll(filepath.Join(dir, names[0])); err != nil {
			return err
		}
		names = names[1:]
	}
	return nil
}

func removeStaging(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), stagingPrefix) {
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// LatestSnapshot returns the newest snapshot dir of source under root,
// or ok false when the source has none.
func LatestSnapshot(root, source string) (dir string, ok bool, err error) {
	names, err := snapshotNames(filepath.Join(root, source))
	if err != nil || len(names) == 0 {
		return "", false, err
	}
	return filepath.Join(root, source, names[len(names)-1]), true, nil
}

// Snapshots returns every kept snapshot dir of source under root,
// oldest first; a source with none has an empty list.
func Snapshots(root, source string) ([]string, error) {
	names, err := snapshotNames(filepath.Join(root, source))
	if err != nil {
		return nil, err
	}
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = filepath.Join(root, source, n)
	}
	return out, nil
}

// ReadSnapshotFile reads one file of a snapshot as ReadTree does: a
// symlink reads as "symlink:<target>". ok is false when it is absent.
func ReadSnapshotFile(path string) (data []byte, ok bool, err error) {
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		return []byte(symlinkPrefix + target), err == nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, false, nil
	}
	data, err = os.ReadFile(path)
	return data, err == nil, err
}

const symlinkPrefix = "symlink:"

// walkTree calls fn for each regular file and symlink under dir, by
// slash-separated relative path, skipping .git dirs as the change report
// does. A missing dir has no files.
func walkTree(dir string, fn func(rel, path string, d fs.DirEntry) error) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && path == dir {
			return fs.SkipAll
		}
		if err != nil {
			return err
		}
		switch {
		case d.IsDir() && d.Name() == ".git":
			return fs.SkipDir
		case d.Type()&fs.ModeSymlink == 0 && !d.Type().IsRegular():
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		return fn(filepath.ToSlash(rel), path, d)
	})
}

// ReadTree returns each file under dir by slash-separated relative path,
// skipping .git dirs as the change report does. A symlink reads as
// "symlink:<target>", so it is compared by target and a snapshot never
// holds a live link.
func ReadTree(dir string) (map[string][]byte, error) {
	out := map[string][]byte{}
	err := walkTree(dir, func(rel, path string, d fs.DirEntry) error {
		if d.Type()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			out[rel] = []byte(symlinkPrefix + target)
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out[rel] = data
		return nil
	})
	return out, err
}
