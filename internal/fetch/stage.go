package fetch

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/dboeter/dotcrate/internal/manifest"
)

// Staged is one source's proposed revision, fetched by vendir into a
// directory of its own that is laid out as a config directory
// (sources.yml, dotcrate.lock, upstream/<source>/), so discovery, the
// digest and the content gates read it as they read the config. Nothing
// under the real config directory changes. Close removes it.
type Staged struct {
	Dir     string            // the staging root, outside the config directory
	Pins    map[string]string // proposed commit per content path (relative to upstream/)
	Current map[string]string // the config's commit per content path when staged
}

// Close removes the staging root. It is safe on a nil Staged.
func (st *Staged) Close() {
	if st != nil && st.Dir != "" {
		_ = os.RemoveAll(st.Dir)
	}
}

// Stage fetches what `dotcrate update <source>` would bring in, without
// touching the config: it copies the given sources.yml and dotcrate.lock
// bytes into a new temp directory and runs the same one-source vendir
// sync there (UpdateSource), so the staged tree is what vendir writes for
// the source's includePaths, newRootPath and excludePaths. The other
// sources are neither fetched nor pinned anew. A git URL that is a
// relative local path is rewritten in the copy to the absolute path it
// reaches when vendir syncs in repoRoot (gitBase), so it names the same
// repository as a sync of the config does.
func Stage(ctx context.Context, repoRoot string, sourcesYML, lock []byte, source string) (*Staged, error) {
	return stage(ctx, repoRoot, sourcesYML, lock, source, func(dir string) error {
		_, err := UpdateSource(ctx, dir, "", source, "")
		return err
	})
}

// StageAt is Stage for exact commits instead of what the ref names: pins
// is the commit of each content path of source, every one a full id. It
// runs the sync ApplyPins will run in the config, so a commit the remote
// no longer has fails here, before anyone reviews it.
func StageAt(ctx context.Context, repoRoot string, sourcesYML, lock []byte, source string, pins map[string]string) (*Staged, error) {
	return stage(ctx, repoRoot, sourcesYML, lock, source, func(dir string) error {
		_, err := ApplyPins(ctx, dir, "", source, pins)
		return err
	})
}

// stage prepares the staging root and lets sync fetch source into it.
func stage(ctx context.Context, repoRoot string, sourcesYML, lock []byte, source string, sync func(dir string) error) (_ *Staged, err error) {
	if lock == nil {
		return nil, ErrNoLock
	}
	if sourcesYML, err = absoluteGitURLs(repoRoot, sourcesYML); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "dotcrate-update-")
	if err != nil {
		return nil, err
	}
	st := &Staged{Dir: dir}
	defer func() {
		if err != nil {
			st.Close()
		}
	}()
	if err := os.WriteFile(filepath.Join(dir, "sources.yml"), sourcesYML, 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(manifest.LockPath(dir), lock, 0o644); err != nil {
		return nil, err
	}
	sources, err := manifest.ParseSources(sourcesYML)
	if err != nil {
		return nil, err
	}
	before, err := manifest.LoadLockPins(dir)
	if err != nil {
		return nil, err
	}
	if err := sync(dir); err != nil {
		return nil, err
	}
	after, err := manifest.LoadLockPins(dir)
	if err != nil {
		return nil, err
	}
	st.Pins, st.Current = map[string]string{}, map[string]string{}
	for _, src := range sources {
		if src.Name != source {
			continue
		}
		k := "upstream/" + src.ContentPath
		if after[k] == "" {
			return nil, fmt.Errorf("vendir pinned no commit for upstream/%s", src.ContentPath)
		}
		st.Pins[src.ContentPath], st.Current[src.ContentPath] = after[k], before[k]
	}
	return st, nil
}

// gitBase is where git runs, below the directory vendir syncs in, when
// vendir fetches a git content: vendir clones in
// <dir>/.vendir-tmp-<n>/incoming/git, and git resolves a relative local
// URL from its working directory. The <n> never matters: a URL that
// resolves inside that directory names nothing either way.
var gitBase = []string{".vendir-tmp", "incoming", "git"}

// absoluteGitURLs rewrites every git URL in sourcesYML that git reads as
// a relative local path into the absolute path it reaches from gitBase
// under repoRoot, symlinks in repoRoot resolved as git walks "..".
func absoluteGitURLs(repoRoot string, sourcesYML []byte) ([]byte, error) {
	root, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, err
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	return manifest.MapGitURLs(sourcesYML, func(url string) string {
		if !relativeLocalURL(url) {
			return url
		}
		return filepath.Join(append(append([]string{root}, gitBase...), filepath.FromSlash(url))...)
	})
}

// relativeLocalURL is git's rule for a URL that names a local path
// (no scheme, and no colon before the first slash, which would make it
// scp-like host:path), narrowed to relative paths.
func relativeLocalURL(url string) bool {
	if url == "" || strings.Contains(url, "://") || filepath.IsAbs(url) || strings.HasPrefix(url, "/") {
		return false
	}
	colon := strings.Index(url, ":")
	return colon < 0 || strings.Contains(url[:colon], "/")
}

// ApplyPins moves source's pins in dotcrate.lock to the given commits
// (content path → sha, every one already pinned) and fetches exactly
// those with vendir --locked, for that source alone: the ref is never
// resolved again, so a remote that moved since the pins were staged
// cannot bring in other bytes. As UpdateSource, every other pin and tree
// stays, the source's previous tree is snapshotted, and the report names
// the moved pins and changed files. A failed or cancelled sync puts the
// old dotcrate.lock bytes back; upstream/<source> may be half written
// then, and the next install's fetch restores it from the old pin.
func ApplyPins(ctx context.Context, repoRoot, snapshots, source string, pins map[string]string) ([]Change, error) {
	sources, err := manifest.LoadSources(repoRoot)
	if err != nil {
		return nil, err
	}
	paths := map[string]bool{}
	for _, src := range sources {
		if src.Name == source {
			paths[src.ContentPath] = true
		}
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("sources.yml declares no source %q", source)
	}
	if len(pins) != len(paths) {
		return nil, fmt.Errorf("source %q has %d content paths, got %d pins", source, len(paths), len(pins))
	}
	for p, sha := range pins {
		if !paths[p] {
			return nil, fmt.Errorf("upstream/%s is not a content path of source %q", p, source)
		}
		if !isSHA(sha) {
			return nil, fmt.Errorf("upstream/%s: %q is not a full commit id", p, sha)
		}
	}
	report, err := sync(ctx, repoRoot, syncOpts{snapshots: snapshots, locked: true, only: []string{source}, setPins: maps.Clone(pins)})
	if err != nil {
		return report, err
	}
	after, err := manifest.LoadLockPins(repoRoot)
	if err != nil {
		return report, err
	}
	for p, sha := range pins {
		if after["upstream/"+p] != sha {
			return report, fmt.Errorf("vendir pinned upstream/%s at %s, not the reviewed %s", p, after["upstream/"+p], sha)
		}
	}
	return report, nil
}

// SourceFingerprint is what a staged update of source is bound to: its
// sources.yml entries, its dotcrate.lock pins and the hash of every file
// under upstream/<source>/. Another source's pins or files do not enter
// it, so applying one source's update leaves another's staged update
// valid.
func SourceFingerprint(repoRoot, source string) (string, error) {
	sources, err := manifest.LoadSources(repoRoot)
	if err != nil {
		return "", err
	}
	pins, err := manifest.LoadLockPins(repoRoot)
	if err != nil {
		return "", err
	}
	files, err := hashTree(repoRoot, filepath.Join("upstream", source))
	if err != nil {
		return "", err
	}
	return fingerprint(source, sources, pins, files), nil
}

// TreeHashes maps each file under dir/upstream/<source>/ to a hash of
// its content (a symlink to its target), by path relative to that
// directory; a missing directory has none. Two calls compare whether a
// staged tree and the config's tree hold the same files.
func TreeHashes(dir, source string) (map[string]string, error) {
	prefix := filepath.ToSlash(filepath.Join("upstream", source)) + "/"
	all, err := hashTree(dir, filepath.Join("upstream", source))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	out := make(map[string]string, len(all))
	for k, v := range all {
		out[strings.TrimPrefix(k, prefix)] = v
	}
	return out, nil
}
