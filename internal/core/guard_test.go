package core

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

// linkedRuntimeDir makes home/.rt/skills a symlink into a directory
// another installer owns, outside the paths dotcrate plans, and returns that
// target.
func linkedRuntimeDir(t *testing.T, home string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	target := filepath.Join(home, "other-installer", "skills")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".rt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(home, ".rt", "skills")); err != nil {
		t.Fatal(err)
	}
	return target
}

// matrix: block
func TestInstallRefusesADestinationUnderASymlinkedDirectory(t *testing.T) {
	cfg, home := testEnv(t)
	target := linkedRuntimeDir(t, home)
	ok := renderRec(cfg, home, "z.md")
	ok.Destination = filepath.Join(home, ".rt", "plain", "z.md")
	write(t, ok.Source, "z")
	rec := renderRec(cfg, home, "a.md")
	write(t, rec.Source, "a")

	_, err := ApplyInstall(cfg, home, []plan.Record{ok, rec})
	if err == nil {
		t.Fatal("install under a symlinked directory succeeded")
	}
	link := filepath.Join(home, ".rt", "skills")
	if !strings.Contains(err.Error(), link) || !strings.Contains(err.Error(), target) {
		t.Fatalf("error %q does not name the link %s and its target %s", err, link, target)
	}
	if _, serr := os.Stat(filepath.Join(target, "a.md")); !os.IsNotExist(serr) {
		t.Fatal("install wrote through the link")
	}
	if _, serr := os.Stat(ok.Destination); !os.IsNotExist(serr) {
		t.Fatal("install mutated before refusing")
	}
}

func TestUninstallRefusesADestinationUnderASymlinkedDirectory(t *testing.T) {
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "a.md")
	write(t, rec.Source, "a")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	// another installer links the directory afterwards and holds the same name
	if err := os.RemoveAll(filepath.Join(home, ".rt", "skills")); err != nil {
		t.Fatal(err)
	}
	target := linkedRuntimeDir(t, home)
	write(t, filepath.Join(target, "a.md"), "a")

	if _, err := ApplyUninstall(cfg, home, []plan.Record{rec}); err == nil {
		t.Fatal("uninstall under a symlinked directory succeeded")
	}
	if read(t, filepath.Join(target, "a.md")) != "a" {
		t.Fatal("uninstall deleted through the link")
	}
}

func TestPruneRefusesAStatedDestinationUnderASymlinkedDirectory(t *testing.T) {
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "a.md")
	write(t, rec.Source, "a")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(home, ".rt", "skills")); err != nil {
		t.Fatal(err)
	}
	target := linkedRuntimeDir(t, home)
	write(t, filepath.Join(target, "a.md"), "a")

	if vs, err := Status(cfg, home, nil); err != nil || len(vs) != 1 || vs[0].Code != StatusInvalid {
		t.Fatalf("status = %v, %v; want the stated destination INVALID, not STALE", vs, err)
	}
	if _, err := ApplyInstall(cfg, home, nil); err == nil {
		t.Fatal("prune under a symlinked directory succeeded")
	}
	if read(t, filepath.Join(target, "a.md")) != "a" {
		t.Fatal("prune deleted through the link")
	}
	if !inState(t, home, rec.Destination) {
		t.Fatal("a refused prune dropped the state entry")
	}
}

// matrix: warn
func TestStatusReportsADestinationUnderASymlinkedDirectoryInvalid(t *testing.T) {
	cfg, home := testEnv(t)
	linkedRuntimeDir(t, home)
	rec := renderRec(cfg, home, "a.md")
	write(t, rec.Source, "a")
	vs, err := Status(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 1 || vs[0].Code != StatusInvalid || !strings.Contains(vs[0].Reason, "symlink") {
		t.Fatalf("verdicts = %v, want one INVALID naming the symlink", vs)
	}
}

func TestRestoreRefusesADestinationUnderASymlinkedDirectory(t *testing.T) {
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "a.md")
	installGenerations(t, cfg, home, rec, 2)
	gens, err := Backups(home, rec.Destination)
	if err != nil || len(gens) == 0 {
		t.Fatalf("no backups: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(home, ".rt", "skills")); err != nil {
		t.Fatal(err)
	}
	target := linkedRuntimeDir(t, home)
	write(t, filepath.Join(target, "a.md"), "theirs")
	if _, err := Restore(cfg.RepoRoot, home, rec.Destination, filepath.Base(gens[0])); err == nil {
		t.Fatal("restore under a symlinked directory succeeded")
	}
	if read(t, filepath.Join(target, "a.md")) != "theirs" {
		t.Fatal("restore wrote through the link")
	}
}

func TestALinkedHomeIsNotRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	cfg, real := testEnv(t)
	home := filepath.Join(t.TempDir(), "home")
	if err := os.Symlink(real, home); err != nil {
		t.Fatal(err)
	}
	cfg.RepoRoot = filepath.Join(home, "repo")
	rec := renderRec(cfg, home, "a.md")
	write(t, rec.Source, "a")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatalf("install under a linked $HOME: %v", err)
	}
}

// A linked file at a render destination (Dotagents' ~/.claude/CLAUDE.md)
// becomes a regular file, even when the link's target already holds the
// bytes, and the target is left as it was.
func TestRenderReplacesALinkedDestinationWithARegularFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	for name, theirs := range map[string]string{"same bytes": "mine", "other bytes": "theirs"} {
		t.Run(name, func(t *testing.T) {
			cfg, home := testEnv(t)
			rec := renderRec(cfg, home, "CLAUDE.md")
			rec.Destination = filepath.Join(home, ".rt", "CLAUDE.md")
			write(t, rec.Source, "mine")
			target := filepath.Join(home, "dotagents", "CLAUDE.md")
			write(t, target, theirs)
			if err := os.MkdirAll(filepath.Dir(rec.Destination), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, rec.Destination); err != nil {
				t.Fatal(err)
			}
			vs, err := Status(cfg, home, []plan.Record{rec})
			if err != nil || len(vs) != 1 || vs[0].Code != StatusDrifted {
				t.Fatalf("status before install = %v, %v; want DRIFTED", vs, err)
			}
			if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
				t.Fatal(err)
			}
			fi, err := os.Lstat(rec.Destination)
			if err != nil || !fi.Mode().IsRegular() {
				t.Fatalf("destination is not a regular file: %v %v", fi, err)
			}
			if read(t, rec.Destination) != "mine" || read(t, target) != theirs {
				t.Fatal("install changed the link's target or wrote the wrong bytes")
			}
			if len(backupsFor(t, home, rec.Destination)) != 1 {
				t.Fatal("the replaced link's bytes were not backed up")
			}
		})
	}
}

// A link another installer put where dotcrate placed a file is not dotcrate's to
// delete, even when its target holds the bytes dotcrate wrote.
// matrix: leave
func TestRemovalLeavesALinkAtAStatedDestination(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	for name, apply := range map[string]func(plan.Config, string, []plan.Record) ([]string, error){
		"install": ApplyInstall, "uninstall": ApplyUninstall,
	} {
		t.Run(name, func(t *testing.T) {
			cfg, home := testEnv(t)
			rec := renderRec(cfg, home, "a.md")
			write(t, rec.Source, "a")
			if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(home, "dotfiles", "a.md")
			write(t, target, "a")
			if err := os.Remove(rec.Destination); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, rec.Destination); err != nil {
				t.Fatal(err)
			}
			reports, err := apply(cfg, home, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(reports) != 1 || !strings.Contains(reports[0], "left in place") || !isLink(rec.Destination) {
				t.Fatalf("reports = %v; link kept = %v", reports, isLink(rec.Destination))
			}
			if inState(t, home, rec.Destination) {
				t.Fatal("the entry survived")
			}
		})
	}
}
