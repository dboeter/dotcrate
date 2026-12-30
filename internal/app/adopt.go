package app

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// Adopt copies the installed file at dest back over the own component
// file the staged plan renders it from, so an edit made inside a
// runtime becomes source. A renamed component's frontmatter name goes
// back to the shipped name. It refuses with ErrNotAdoptable unless dest
// is DRIFTED and comes from an own component (upstream/ is
// machine-managed), and unless the source still renders what the last
// install wrote, so only an edit made in the runtime is adopted. It holds the repo lock exclusively, writes through a
// temp file and rename, and returns the written path relative to the
// config directory.
func (s *Session) Adopt(dest string) (string, error) {
	var rel string
	err := s.withLock(flock.Acquire, func() error {
		r, planned, err := s.managed(dest)
		if err != nil {
			return err
		}
		switch {
		case !planned:
			return fmt.Errorf("%s is not in the plan any more: %w", dest, ErrNotAdoptable)
		case r.From.Origin == "":
			return fmt.Errorf("%s comes from no component: %w", dest, ErrNotAdoptable)
		case r.From.Origin != components.OriginOwn:
			return fmt.Errorf("%s comes from upstream/%s, which is machine-managed; install restores the vendored version: %w",
				dest, r.From.Origin, ErrNotAdoptable)
		case r.Kind != plan.KindRender:
			return fmt.Errorf("%s is a %s record: %w", dest, r.Kind, ErrNotAdoptable)
		}
		cur, err := core.ReadInstalled(dest)
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%s is missing: %w", dest, ErrNotAdoptable)
		} else if err != nil {
			return err
		}
		want, err := core.Render(s.cfg(), r)
		if err != nil {
			return err
		}
		if bytes.Equal(cur, want) {
			return fmt.Errorf("%s matches the plan: %w", dest, ErrNotAdoptable)
		}
		data := cur
		switch r.Renderer {
		case "identity":
		case "skill-name", "agent-name":
			if data, err = adapters.SetFrontmatterName(cur, r.From.Component); err != nil {
				return fmt.Errorf("%s: %w", dest, err)
			}
		default:
			return fmt.Errorf("%s: renderer %s cannot be reversed: %w", dest, r.Renderer, ErrNotAdoptable)
		}
		if rel, err = s.inside(r.Source); err != nil {
			return err
		}
		// skills/ or agents/ may be a symlink into upstream/, which only
		// vendir writes; discovery still calls those components own
		if under, err := s.resolvesUnder(r.Source, "upstream"); err != nil {
			return err
		} else if under {
			return fmt.Errorf("%s resolves into upstream/, which is machine-managed: %w", r.Source, ErrNotAdoptable)
		}
		// planning skips symlinks; one swapped in since could point
		// into upstream/, which only vendir writes
		if fi, err := os.Lstat(r.Source); err != nil {
			return err
		} else if !fi.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file: %w", r.Source, ErrNotAdoptable)
		}
		// DRIFTED only says installed differs from the render; core's
		// install state tells a runtime edit from a source that moved on,
		// and the source write happens under the same machine lock
		err = core.Adopt(s.home, dest, want, cur, func() error { return writeAtomic(r.Source, data) })
		switch {
		case errors.Is(err, core.ErrNotPlaced), errors.Is(err, core.ErrSourceMoved):
			return fmt.Errorf("%s: %w; install, or edit the source: %w", dest, err, ErrNotAdoptable)
		case err != nil:
			return err
		}
		return s.rescan()
	})
	return rel, err
}

// adoptable reports whether Adopt can write an edit of the file that r
// installs back into the config. What Adopt checks on disk on top of
// this stays its own refusal.
func adoptable(r plan.Record) bool {
	if r.Kind != plan.KindRender || r.From.Origin != components.OriginOwn {
		return false
	}
	switch r.Renderer {
	case "identity", "skill-name", "agent-name":
		return true
	}
	return false
}

// resolvesUnder reports whether path, symlinks resolved, lies under
// the config's dir (resolved too).
func (s *Session) resolvesUnder(path, dir string) (bool, error) {
	root, err := filepath.EvalSymlinks(filepath.Join(s.repo, dir))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false, err
	}
	rel, err := filepath.Rel(root, real)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)), nil
}

// File reads one file inside the config directory, given absolute or
// relative to it: a component's preview, a finding's path. Anything
// outside the config directory is refused, so an interface reads
// component files through the facade and nothing else.
func (s *Session) File(path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(s.repo, path)
	}
	var data []byte
	err := s.withLock(flock.AcquireShared, func() error {
		if _, err := s.inside(path); err != nil {
			return err
		}
		fi, err := os.Stat(path)
		if err != nil {
			return err
		}
		if fi.IsDir() {
			return fmt.Errorf("%s is a directory", textfmt.EscapeLine(path))
		}
		data, err = os.ReadFile(path)
		return err
	})
	return data, err
}

// inside returns path relative to the config directory, or an error
// when it lies outside it. Symlinks are resolved first: a link inside
// the config (vendored content included) may point anywhere.
func (s *Session) inside(path string) (string, error) {
	root, err := filepath.EvalSymlinks(s.repo)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(path)
	if errors.Is(err, fs.ErrNotExist) {
		real, err = filepath.EvalSymlinks(filepath.Dir(path))
		real = filepath.Join(real, filepath.Base(path))
	}
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s is outside the config directory %s", textfmt.EscapeLine(path), s.repo)
	}
	// relative to the config as the caller named it, not as resolved
	if lex, err := filepath.Rel(s.repo, filepath.Clean(path)); err == nil {
		return lex, nil
	}
	return rel, nil
}
