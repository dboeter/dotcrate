package vet

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/plan"
)

// junction makes a directory junction, which needs no privilege, unlike
// a symlink.
func junction(t *testing.T, link, target string) {
	t.Helper()
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v: %s", err, out)
	}
}

// A junction inside a vendored component is not a plain directory: the
// component cannot be approved, whatever mode bits Go reports for it.
func TestVendoredWithJunctionIsRefused(t *testing.T) {
	repo := fixture(t)
	outside := t.TempDir()
	write(t, filepath.Join(outside, "x.md"), "x\n")
	dir := filepath.Join(repo, "upstream", "src", "skills", "theirs")
	junction(t, filepath.Join(dir, "ref2"), outside)
	c := components.Component{Type: components.Skill, Name: "theirs", Origin: "src", Path: dir}
	if _, err := Digest(repo, c); err == nil || !strings.Contains(err.Error(), "ref2") {
		t.Fatalf("Digest = %v; want a refusal naming ref2", err)
	}
}

// An own skill with a junction into upstream/ counts as vendored, and so
// needs approval it can never get.
func TestOwnJunctionIntoUpstreamIsRefused(t *testing.T) {
	repo := fixture(t)
	junction(t, filepath.Join(repo, "skills", "mine", "ref"), filepath.Join(repo, "upstream", "src", "skills", "theirs"))
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: [mine]\n")
	if err := Gate(plan.Config{RepoRoot: repo}); err == nil || !strings.Contains(err.Error(), "own/mine") {
		link := filepath.Join(repo, "skills", "mine", "ref")
		fi, lerr := os.Lstat(link)
		target, rerr := os.Readlink(link)
		eval, eerr := filepath.EvalSymlinks(link)
		up, uerr := filepath.EvalSymlinks(filepath.Join(repo, "upstream"))
		t.Logf("lstat mode %v (%v); readlink %q (%v); evalsymlinks %q (%v); upstream %q (%v)", fileMode(fi), lerr, target, rerr, eval, eerr, up, uerr)
		t.Fatalf("Gate = %v; want own/mine refused", err)
	}
}

func fileMode(fi fs.FileInfo) fs.FileMode {
	if fi == nil {
		return 0
	}
	return fi.Mode()
}
