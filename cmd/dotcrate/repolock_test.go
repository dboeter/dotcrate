package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/flock"
)

// matrix: block
func TestRepoLockHeldBlocksEveryWriter(t *testing.T) {
	cfg, home := minimalRepo(t)
	release, err := flock.Acquire(core.RepoLockPath(home, cfg.RepoRoot))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	for _, name := range []string{"init", "update", "install"} {
		if _, err := do(cfg, home, name); !errors.Is(err, flock.ErrHeld) {
			t.Fatalf("%s: err = %v, want flock.ErrHeld", name, err)
		}
	}
}

// matrix: block
func TestRepoWriterBlocksEveryReader(t *testing.T) {
	cfg, home := minimalRepo(t)
	release, err := flock.Acquire(core.RepoLockPath(home, cfg.RepoRoot))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	for _, name := range []string{"check", "uninstall", "status"} {
		if _, err := do(cfg, home, name); !errors.Is(err, flock.ErrHeld) {
			t.Fatalf("%s: err = %v, want flock.ErrHeld", name, err)
		}
	}
	if _, err := do(cfg, home, "install", "--dry-run"); !errors.Is(err, flock.ErrHeld) {
		t.Fatalf("install --dry-run: err = %v, want flock.ErrHeld", err)
	}
}

func TestReadersShareTheRepoLock(t *testing.T) {
	cfg, home := minimalRepo(t)
	release, err := flock.AcquireShared(core.RepoLockPath(home, cfg.RepoRoot))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := do(cfg, home, "install", "--dry-run"); err != nil {
		t.Fatalf("install --dry-run beside another reader: %v", err)
	}
	if _, err := do(cfg, home, "update"); !errors.Is(err, flock.ErrHeld) {
		t.Fatalf("update beside a reader: err = %v, want flock.ErrHeld", err)
	}
}

func TestRepoLocksAreSeparatePerConfig(t *testing.T) {
	cfg, home := minimalRepo(t)
	release, err := flock.Acquire(core.RepoLockPath(home, cfg.RepoRoot+"-other"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := do(cfg, home, "status"); err != nil {
		t.Fatalf("status while another config's fetch runs: %v", err)
	}
}

// A config reached through a symlink is the same config: two dotcrate
// processes on it must contend for one lock.
func TestRepoLockFollowsSymlinks(t *testing.T) {
	cfg, home := minimalRepo(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(cfg.RepoRoot, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if got, want := core.RepoLockPath(home, link), core.RepoLockPath(home, cfg.RepoRoot); got != want {
		t.Fatalf("lock via symlink %s, via real path %s", got, want)
	}
}
