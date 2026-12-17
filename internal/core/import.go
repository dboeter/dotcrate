package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/dboeter/dotcrate/internal/flock"
)

// Import is one component to copy into a config. It is the only write
// core does inside a config directory, and it only ever adds.
type Import struct {
	RepoRoot string
	// Dest is the component's path in the config, slash-separated:
	// skills/<name>, or agents/<name>.md for a single file.
	Dest string
	// Directory: Dest is a directory and Files lie below it. Otherwise
	// Dest is itself the one file.
	Directory bool
	Files     []ImportFile
	// Unchanged is asked under the machine lock, once everything is
	// copied and before any of it is visible at Dest. Its error stops the
	// import.
	Unchanged func() error
}

// ImportFile is one file of an Import. Its content must be exactly Size
// bytes with the hash SHA256, or the import fails.
type ImportFile struct {
	Path       string // slash-separated, relative to Dest; unused for a single file
	Size       int64
	SHA256     string
	Executable bool
	Open       func() (io.ReadCloser, error)
}

// importStage is where ApplyImport collects a component before it moves
// it to its place in one step. It lies in the config so that the move
// stays on one file system. Only one import runs at a time, so what a
// killed one left there is removed by the next.
const importStage = ".dotcrate-import"

// ApplyImport validates im, copies its files beside their destination,
// and moves them there whole. Until that move nothing changes that
// DotCrate or a runtime reads, and a failure leaves the config as it was.
// It never overwrites, never writes below upstream/ or through a link,
// and holds the machine lock, so no install moves ownership meanwhile.
func ApplyImport(ctx context.Context, home string, im Import) (err error) {
	repo := filepath.Clean(im.RepoRoot)
	if err := validateImport(repo, im); err != nil {
		return fmt.Errorf("import %s: %w", im.Dest, err)
	}
	release, err := flock.Acquire(machineLockPath(home))
	if err != nil {
		return err
	}
	defer release()
	dest := filepath.Join(repo, filepath.FromSlash(im.Dest))
	if err := importRoom(repo, dest); err != nil {
		return err
	}
	stage := filepath.Join(repo, importStage)
	if err := clearStage(stage); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, clearStage(stage)) }()
	staged := filepath.Join(stage, "new")
	if err := os.Mkdir(stage, 0o700); err != nil {
		return err
	}
	if err := stageFiles(ctx, staged, im); err != nil {
		return err
	}
	if im.Unchanged != nil {
		if err := im.Unchanged(); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := importRoom(repo, dest); err != nil { // again: the copy took time
		return err
	}
	return publish(staged, dest, im.Directory)
}

// StageImport runs every check of ApplyImport and copies im's files
// below dir, an empty directory outside the config, to the path they
// would have in it. A preview plans and checks that copy. It writes
// nothing in the config and takes no lock.
func StageImport(ctx context.Context, dir string, im Import) (string, error) {
	repo := filepath.Clean(im.RepoRoot)
	if err := validateImport(repo, im); err != nil {
		return "", err
	}
	if err := importRoom(repo, filepath.Join(repo, filepath.FromSlash(im.Dest))); err != nil {
		return "", err
	}
	staged := filepath.Join(dir, filepath.FromSlash(im.Dest))
	parent := staged
	if !im.Directory {
		parent = filepath.Dir(staged)
	}
	if err := os.MkdirAll(filepath.Dir(parent), 0o700); err != nil {
		return "", err
	}
	return staged, stageFiles(ctx, parent, im)
}

// ClearImport removes what a killed import left in the config.
func ClearImport(home, repoRoot string) error {
	stage := filepath.Join(filepath.Clean(repoRoot), importStage)
	if _, err := os.Lstat(stage); errors.Is(err, fs.ErrNotExist) {
		return nil // no lock when there is nothing to do
	}
	release, err := flock.Acquire(machineLockPath(home))
	if err != nil {
		return err
	}
	defer release()
	return clearStage(stage)
}

// stageFiles makes dir and copies im's files into it: a component's
// tree, or the one file under its name.
func stageFiles(ctx context.Context, dir string, im Import) error {
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	for _, f := range im.Files {
		to := filepath.Join(dir, path.Base(im.Dest))
		if im.Directory {
			to = filepath.Join(dir, filepath.FromSlash(f.Path))
		}
		if err := copyImport(ctx, to, f); err != nil {
			return fmt.Errorf("import %s: %w", im.Dest, err)
		}
	}
	return nil
}

// validateImport checks im by its text alone, before anything is read.
func validateImport(repo string, im Import) error {
	if !filepath.IsAbs(repo) {
		return fmt.Errorf("config %q not absolute", im.RepoRoot)
	}
	if len(im.Files) == 0 || !im.Directory && len(im.Files) != 1 {
		return fmt.Errorf("%d files do not make this component", len(im.Files))
	}
	local := func(p string) error {
		if strings.ContainsAny(p, "|\n\x00") {
			return fmt.Errorf("the name %q holds a character that a plan cannot hold (|, a line break or NUL); rename it first", p)
		}
		if !filepath.IsLocal(filepath.FromSlash(p)) || filepath.ToSlash(filepath.Clean(filepath.FromSlash(p))) != p {
			return fmt.Errorf("%q is not a plain relative path", p)
		}
		return nil
	}
	if err := local(im.Dest); err != nil {
		return err
	}
	top, _, below := strings.Cut(im.Dest, "/")
	if !below || strings.EqualFold(top, "upstream") || strings.HasPrefix(top, ".") {
		return errors.New("an import writes only below the config's own component directories")
	}
	seen := map[string]bool{}
	for _, f := range im.Files {
		p := im.Dest
		if im.Directory {
			if err := local(f.Path); err != nil {
				return err
			}
			p += "/" + f.Path
		}
		if seen[p] {
			return fmt.Errorf("%q is listed twice", p)
		}
		seen[p] = true
		why := secretShaped(repo, filepath.Join(repo, filepath.FromSlash(p)))
		if why == "" {
			why = sharedSecret(p)
		}
		if why != "" {
			return fmt.Errorf("%q is secret-shaped: %s", p, why)
		}
	}
	return nil
}

// importRoom checks the disk: nothing stands at dest, and every directory
// from repo down to it that exists is a real one. repo itself may be
// reached through a link, as for every other verb.
func importRoom(repo, dest string) error {
	for dir := filepath.Dir(dest); dir != repo; dir = filepath.Dir(dir) {
		fi, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		// the exact type: a Windows junction is a directory with another bit
		if fi.Mode().Type() != fs.ModeDir {
			return fmt.Errorf("%s is not a real directory; an import does not write through a link", dir)
		}
	}
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("%s exists already; an import never overwrites", dest)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// clearStage removes the stage. Anything but a directory of that name is
// not an import's, so it stays and stops the run.
func clearStage(stage string) error {
	fi, err := os.Lstat(stage)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if fi.Mode().Type() != fs.ModeDir {
		return fmt.Errorf("%s is in the way of an import and is not a directory DotCrate made; move it away", stage)
	}
	return os.RemoveAll(stage)
}

// copyImport streams f to a new file at to and fails unless it holds
// exactly the promised bytes.
func copyImport(ctx context.Context, to string, f ImportFile) (err error) {
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	mode := fs.FileMode(0o644)
	if f.Executable {
		mode = 0o755
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	sum := sha256.New()
	// one byte over the size is enough to see that the file grew
	n, err := io.Copy(io.MultiWriter(out, sum), &ctxReader{ctx, io.LimitReader(in, f.Size+1)})
	if err != nil {
		return err
	}
	if n != f.Size || hex.EncodeToString(sum.Sum(nil)) != f.SHA256 {
		return fmt.Errorf("%s changed since it was read", f.Path)
	}
	return nil
}

// ctxReader ends a copy between two reads once ctx ends.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// publish moves what is staged to dest in one step that never replaces a
// file or a directory with content.
func publish(staged, dest string, directory bool) error {
	parent := filepath.Dir(dest)
	made := os.Mkdir(parent, 0o755) == nil
	err := func() error {
		if directory {
			return os.Rename(staged, dest)
		}
		staged := filepath.Join(staged, filepath.Base(dest))
		// a link fails when dest exists, where a rename replaces it
		if err := os.Link(staged, dest); err == nil || errors.Is(err, fs.ErrExist) {
			return err
		}
		// a file system without hard links
		if _, err := os.Lstat(dest); !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%s exists already; an import never overwrites", dest)
		}
		return os.Rename(staged, dest)
	}()
	if err != nil && made {
		_ = os.Remove(parent) // only when still empty
	}
	return err
}
