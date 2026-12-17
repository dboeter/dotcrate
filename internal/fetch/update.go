package fetch

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/dboeter/dotcrate/internal/manifest"
)

// UpdateSource is UpdateContext for one source: vendir re-resolves and
// syncs only that source's directories, so every other pin and tree
// stays as it was. A non-empty ref is first written into each of the
// source's sources.yml entries, and the old bytes go back when the sync
// fails or is cancelled. It refuses, before vendir runs, a source
// sources.yml does not declare, a ref git could read as an option, and
// a config without dotcrate.lock: vendir would write a lock that pins
// this source alone.
func UpdateSource(ctx context.Context, repoRoot, snapshots, source, ref string) ([]Change, error) {
	sources, err := manifest.LoadSources(repoRoot)
	if err != nil {
		return nil, err
	}
	declared := false
	for _, src := range sources {
		declared = declared || src.Name == source
	}
	if !declared {
		return nil, fmt.Errorf("sources.yml declares no source %q", source)
	}
	if strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, "\r\n\x00") {
		return nil, fmt.Errorf("refusing a ref that starts with '-' or holds a line break or NUL: %q", ref)
	}
	if _, err := os.Stat(manifest.LockPath(repoRoot)); errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoLock
	} else if err != nil {
		return nil, err
	}
	if ref == "" {
		return sync(ctx, repoRoot, syncOpts{snapshots: snapshots, only: []string{source}})
	}
	path := filepath.Join(repoRoot, "sources.yml")
	orig, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	next, err := manifest.SetSourceRefs(orig, map[string]string{source: ref})
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, next, 0o644); err != nil {
		return nil, err
	}
	report, err := sync(ctx, repoRoot, syncOpts{snapshots: snapshots, only: []string{source}})
	if err != nil {
		if rerr := os.WriteFile(path, orig, 0o644); rerr != nil {
			return report, fmt.Errorf("%w; putting back the old ref in sources.yml also failed: %w", err, rerr)
		}
	}
	return report, err
}
