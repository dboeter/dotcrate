package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/flock"
)

func installed(t *testing.T, s *Session) {
	t.Helper()
	if rep, err := s.Run("install"); err != nil || rep.Failed {
		t.Fatalf("install %+v, err %v", rep, err)
	}
}

func verdict(t *testing.T, s *Session, dest string) string {
	t.Helper()
	for _, v := range s.Status() {
		if v.Destination == dest {
			return v.Code
		}
	}
	t.Fatalf("no verdict for %s", dest)
	return ""
}

func TestAdoptCopiesDriftIntoOwnSkill(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	installed(t, s)
	dest := filepath.Join(home, ".claude", "skills", "alpha", "SKILL.md")
	edited := "---\nname: alpha\ndescription: alpha skill for tests\n---\n\n# alpha, edited\n"
	write(t, dest, edited)
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	src, err := s.Adopt(dest)
	if err != nil {
		t.Fatal(err)
	}
	if src != filepath.Join("skills", "alpha", "SKILL.md") {
		t.Fatalf("adopted into %q", src)
	}
	if got := read(t, filepath.Join(repo, src)); got != edited {
		t.Fatalf("source after adopt:\n%s", got)
	}
	if v := verdict(t, s, dest); v != "OK" {
		t.Fatalf("verdict after adopt %s", v)
	}
}

func TestAdoptRestoresShippedNameOfRenamedSkill(t *testing.T) {
	repo, home := fixture(t)
	write(t, filepath.Join(repo, "install.yml"), installYML+"overrides:\n  own/alpha: alpha2\n")
	s := load(t, repo, home)
	installed(t, s)
	dest := filepath.Join(home, ".claude", "skills", "alpha2", "SKILL.md")
	write(t, dest, "---\nname: alpha2\ndescription: alpha skill for tests\n---\n\n# alpha, edited\n")
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Adopt(dest); err != nil {
		t.Fatal(err)
	}
	got := read(t, filepath.Join(repo, "skills", "alpha", "SKILL.md"))
	if !strings.HasPrefix(got, "---\nname: alpha\n") || !strings.Contains(got, "# alpha, edited") {
		t.Fatalf("source after adopt:\n%s", got)
	}
	if v := verdict(t, s, dest); v != "OK" {
		t.Fatalf("verdict after adopt %s", v)
	}
}

// matrix: block
func TestAdoptRefusals(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	installed(t, s)
	clean := filepath.Join(home, ".claude", "skills", "beta", "SKILL.md")
	vendored := filepath.Join(home, ".claude", "skills", "gamma", "SKILL.md")
	write(t, vendored, "---\nname: gamma\ndescription: gamma skill for tests\n---\n\n# gamma, edited\n")
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	before := read(t, filepath.Join(repo, "upstream", "src-a", "skills", "gamma", "SKILL.md"))
	if _, err := s.Adopt(vendored); !errors.Is(err, ErrNotAdoptable) || !strings.Contains(err.Error(), "machine-managed") {
		t.Fatalf("adopting a vendored skill: %v", err)
	}
	if after := read(t, filepath.Join(repo, "upstream", "src-a", "skills", "gamma", "SKILL.md")); after != before {
		t.Fatal("a refused adopt wrote upstream/")
	}
	if _, err := s.Adopt(clean); !errors.Is(err, ErrNotAdoptable) {
		t.Fatalf("adopting an OK destination: %v", err)
	}
	if _, err := s.Adopt(filepath.Join(home, "elsewhere")); err == nil {
		t.Fatal("adopting an unmanaged path must fail")
	}
}

// A DRIFTED verdict only says installed differs from the render: when
// the source moved on since install, the installed copy is the old one
// and adopting it would overwrite the user's edit.
// matrix: block
func TestAdoptRefusesWhenSourceChangedSinceInstall(t *testing.T) {
	for _, runtimeEdited := range []bool{false, true} {
		repo, home := fixture(t)
		s := load(t, repo, home)
		installed(t, s)
		src := filepath.Join(repo, "skills", "alpha", "SKILL.md")
		dest := filepath.Join(home, ".claude", "skills", "alpha", "SKILL.md")
		edit := "---\nname: alpha\ndescription: alpha skill for tests\n---\n\n# alpha, source edit\n"
		write(t, src, edit)
		if runtimeEdited {
			write(t, dest, "---\nname: alpha\ndescription: alpha skill for tests\n---\n\n# alpha, runtime edit\n")
		}
		if err := s.Refresh(); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Adopt(dest); !errors.Is(err, ErrNotAdoptable) || !strings.Contains(err.Error(), "since the last install") {
			t.Fatalf("runtime edited %v: adopt err %v", runtimeEdited, err)
		}
		if got := read(t, src); got != edit {
			t.Fatalf("runtime edited %v: a refused adopt rewrote the source:\n%s", runtimeEdited, got)
		}
	}
}

// An interface offers Adopt by the verdict alone, so each verdict has to
// say what Adopt then does.
func TestStatusSaysWhatAdoptTakes(t *testing.T) {
	start := func(t *testing.T) (repo string, s *Session) {
		repo, home := fixture(t)
		write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: all\n    agents: all\n  codex:\n    skills: all\n    agents: all\n")
		s = load(t, repo, home)
		installed(t, s)
		return repo, s
	}
	_, s := start(t)
	taken, refused := 0, 0
	for i, v := range s.Status() {
		if v.ComponentID == "" {
			continue
		}
		_, s := start(t)
		dest := s.Status()[i].Destination
		write(t, dest, read(t, dest)+"\nedited in the runtime\n")
		if err := s.Refresh(); err != nil {
			t.Fatal(err)
		}
		got := s.Status()[i]
		if got.Code != "DRIFTED" || !got.Edited {
			t.Fatalf("%s: verdict %+v after an edit", v.ComponentID, got)
		}
		_, err := s.Adopt(dest)
		if got.Adoptable != (err == nil) {
			t.Errorf("%s on %s: Adoptable %v, but Adopt says %v", v.ComponentID, v.Runtime, got.Adoptable, err)
		}
		if err == nil {
			taken++
		} else {
			refused++
		}
	}
	if taken == 0 || refused == 0 {
		t.Fatalf("%d adopted and %d refused; the fixture has to give both", taken, refused)
	}

	// the config moved on: nothing in the runtime is worth keeping
	repo, s := start(t)
	write(t, filepath.Join(repo, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: alpha skill for tests\n---\n\n# alpha, source edit\n")
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	for _, v := range s.Status() {
		if v.Edited || v.Adoptable {
			t.Errorf("%s: Edited %v, Adoptable %v, but only its source changed", v.Destination, v.Edited, v.Adoptable)
		}
	}
}

// matrix: block
func TestAdoptRefusesStagedRename(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	installed(t, s)
	dest := filepath.Join(home, ".claude", "skills", "alpha", "SKILL.md")
	write(t, dest, "---\nname: alpha\ndescription: alpha skill for tests\n---\n\n# alpha, edited\n")
	if _, err := s.SetOverride("own/alpha", "alpha2"); err != nil {
		t.Fatal(err)
	}
	renamed := filepath.Join(home, ".claude", "skills", "alpha2", "SKILL.md")
	if _, err := s.Adopt(renamed); !errors.Is(err, ErrNotAdoptable) {
		t.Fatalf("adopt of a destination install never wrote: %v", err)
	}
	if got := read(t, filepath.Join(repo, "skills", "alpha", "SKILL.md")); strings.Contains(got, "edited") {
		t.Fatal("a refused adopt rewrote the source")
	}
}

func TestFileReadsInsideConfigOnly(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	c := component(t, s, Skills, "alpha")
	data, err := s.File(c.Preview)
	if err != nil || !strings.Contains(string(data), "# alpha") {
		t.Fatalf("preview %q, err %v", data, err)
	}
	if data, err := s.File("install.yml"); err != nil || !strings.Contains(string(data), "kept by the facade") {
		t.Fatalf("repo-relative read %q, err %v", data, err)
	}
	for _, p := range []string{filepath.Join(home, ".bashrc"), "../outside", filepath.Join(repo, "skills")} {
		if _, err := s.File(p); err == nil {
			t.Fatalf("File(%q) must be refused", p)
		}
	}
}

func TestFileRefusesSymlinkOutOfConfig(t *testing.T) {
	repo, home := fixture(t)
	secret := filepath.Join(home, "secret")
	write(t, secret, "private key")
	link := filepath.Join(repo, "skills", "alpha", "leak.md")
	if err := os.Symlink(secret, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	s := load(t, repo, home)
	if data, err := s.File(link); err == nil {
		t.Fatalf("File followed a symlink out of the config: %q", data)
	}
}

func TestRecordViewCarriesRenderer(t *testing.T) {
	repo, home := fixture(t)
	write(t, filepath.Join(repo, "install.yml"), installYML+"overrides:\n  own/alpha: alpha2\n")
	s := load(t, repo, home)
	for _, r := range s.Records() {
		if r.Destination == filepath.Join(home, ".claude", "skills", "alpha2", "SKILL.md") {
			if r.Renderer != "skill-name" {
				t.Fatalf("renderer %q", r.Renderer)
			}
			return
		}
	}
	t.Fatal("no record for the renamed skill")
}

// After adopt the runtime file is what install would write, so dotcrate
// still owns it: uninstall removes it instead of backing it up.
func TestUninstallAfterAdoptRemovesTheFile(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	installed(t, s)
	dest := filepath.Join(home, ".claude", "skills", "alpha", "SKILL.md")
	write(t, dest, "---\nname: alpha\ndescription: alpha skill for tests\n---\n\n# alpha, edited\n")
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Adopt(dest); err != nil {
		t.Fatal(err)
	}
	rep, err := s.Run("uninstall")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dest); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("adopted file left in place after uninstall: %v, report %q", err, rep.Lines)
	}
}

// An own source that is a symlink may point into upstream/, which only
// vendir writes. Planning skips symlinked files, so this guards that.
func TestAdoptRefusesSymlinkedSource(t *testing.T) {
	repo, home := fixture(t)
	src := filepath.Join(repo, "skills", "alpha", "SKILL.md")
	s := load(t, repo, home)
	installed(t, s)
	// install refuses an own skill with a file linked into upstream/
	// (ADR 0012), so the link replaces the source after install, at a
	// vendored file with the same bytes so the source reads unchanged.
	vendored := filepath.Join(repo, "upstream", "src-a", "skills", "gamma", "alpha-copy.md")
	write(t, vendored, read(t, src))
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(vendored, src); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	dest := filepath.Join(home, ".claude", "skills", "alpha", "SKILL.md")
	before := read(t, vendored)
	write(t, dest, before+"\nedited in the runtime\n")
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Adopt(dest); err == nil {
		t.Fatal("adopt wrote through a symlinked source")
	}
	if read(t, vendored) != before {
		t.Fatal("adopt wrote upstream/")
	}
}

// With nothing vendored install fetches nothing, so the cancel is
// caught between check and apply, not by vendir.
func TestCancelledInstallInstallsNothing(t *testing.T) {
	repo, home := fixture(t)
	write(t, filepath.Join(repo, "sources.yml"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories: []\n")
	write(t, filepath.Join(repo, "dotcrate.lock"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories: []\n")
	if err := os.RemoveAll(filepath.Join(repo, "upstream")); err != nil {
		t.Fatal(err)
	}
	s := load(t, repo, home)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rep, err := s.RunContext(ctx, "install")
	if !errors.Is(err, context.Canceled) || !rep.Failed {
		t.Fatalf("cancelled install: err %v, failed %v, findings %+v", err, rep.Failed, rep.Findings)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "alpha", "SKILL.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancelled install installed: %v", err)
	}
}

// Another config's install holds the machine lock: adopt must change
// nothing, so pressing the key again works.
// matrix: block
func TestAdoptUnderHeldMachineLockChangesNothing(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	installed(t, s)
	dest := filepath.Join(home, ".claude", "skills", "alpha", "SKILL.md")
	src := filepath.Join(repo, "skills", "alpha", "SKILL.md")
	before := read(t, src)
	write(t, dest, "---\nname: alpha\ndescription: alpha skill for tests\n---\n\n# alpha, edited\n")
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	release, err := flock.Acquire(filepath.Join(core.StateDir(home), "lock"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Adopt(dest); !errors.Is(err, ErrLocked) {
		release()
		t.Fatalf("adopt under a held machine lock: %v", err)
	}
	if got := read(t, src); got != before {
		release()
		t.Fatal("adopt wrote the source though it could not record install state")
	}
	release()
	if _, err := s.Adopt(dest); err != nil {
		t.Fatalf("retry after the lock is free: %v", err)
	}
}

// skills/ may be a symlink into upstream/: discovery calls those
// components own, but upstream/ is machine-managed.
// matrix: block
func TestAdoptRefusesSourceResolvingIntoUpstream(t *testing.T) {
	repo, home := fixture(t)
	if err := os.RemoveAll(filepath.Join(repo, "skills")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, "upstream", "src-a", "skills"), filepath.Join(repo, "skills")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	write(t, filepath.Join(repo, "install.yml"), installYML+"overrides:\n  own/gamma: gamma2\n")
	s := load(t, repo, home)
	installed(t, s)
	vendored := filepath.Join(repo, "upstream", "src-a", "skills", "gamma", "SKILL.md")
	before := read(t, vendored)
	dest := filepath.Join(home, ".claude", "skills", "gamma2", "SKILL.md")
	write(t, dest, "---\nname: gamma2\ndescription: gamma skill for tests\n---\n\n# gamma, edited\n")
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Adopt(dest); !errors.Is(err, ErrNotAdoptable) {
		t.Fatalf("adopt through skills/ -> upstream/: %v", err)
	}
	if read(t, vendored) != before {
		t.Fatal("adopt wrote upstream/")
	}
}
