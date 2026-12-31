package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/plan"
)

// dotcrate status names a borrowed component nobody approved yet, and leaves
// an error in a skill no runtime selects to dotcrate check.
func TestStatusReportsWhatWaitsForReview(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills:\n      all: true\n      exclude: [beta]\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "beta", "SKILL.md"), "no front matter\n")
	mustSay(t, "status", mustDo(t, cfg, home, "status"), `! 2 components need attention

  ! skills/gamma   src-a    not approved yet
  + skills/alpha   claude   missing

→ dotcrate review
`)
	var beta bool
	for _, f := range mustCheck(t, cfg, home) {
		beta = beta || (f.Level == "error" && strings.Contains(f.Path, "beta"))
	}
	if !beta {
		t.Fatal("dotcrate check reports no error in beta: the test proves nothing")
	}
}

func mustCheck(t *testing.T, cfg plan.Config, home string) []check.Finding {
	t.Helper()
	fs, err := check.Run(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	return fs
}

// A config that does not compose still gets a report, exit 0: the plan
// gate's error is the check error that blocks install, and no drift can
// be read without a plan.
func TestStatusReportsAPlanThatDoesNotCompose(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [nope]\n")
	out := mustDo(t, cfg, home, "status")
	mustHave(t, "status", out, "! 1 error needs attention\n\n  ✗ config", `unknown skill "nope"`)
	if strings.Contains(out, "missing") {
		t.Errorf("status = %s\nwant the plan error and no drift", out)
	}
}

// What a finding quotes from a component is escaped, and one that blocks
// nothing is dotcrate check's to show.
func TestStatusEscapesAFindingAndLeavesOutTheRest(t *testing.T) {
	f := finder{home: "/h"}
	got := f.errors([]app.FindingView{
		{Gate: "static", Level: "error", Path: "skills/alpha/SKILL.md", Message: "bad\x1b[31m"},
		{Gate: "junk", Level: "error", Path: "skills/off/x.tmp", Message: "junk", Unselected: true},
		{Gate: "static", Level: "warning", Path: "skills/alpha/SKILL.md", Message: "long"},
	})
	if len(got) != 1 || got[0].why != `bad\x1b[31m` {
		t.Errorf("errors = %+v, want the one error that blocks an install, escaped", got)
	}
}

// dotcrate status --strict prints what status prints, and fails when that
// names anything: here an installed file edited by hand.
// matrix: block
func TestStatusStrictFailsOnDrift(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	cfg := plan.Config{RepoRoot: repo}
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    instructions: CLAUDE.md\n")
	write(t, filepath.Join(repo, "CLAUDE.md"), "# me\n")
	mustDo(t, cfg, home, "install")
	mustSay(t, "clean", mustDo(t, cfg, home, "status", "--strict"), "✓ 1 instruction file installed, nothing to do\n\n  claude   1 instruction file\n")
	write(t, filepath.Join(home, ".claude", "CLAUDE.md"), "# edited\n")
	out, err := do(cfg, home, "status", "--strict")
	if !errors.Is(err, errReported) {
		t.Errorf("drift: err = %v", err)
	}
	mustSay(t, "drift", out, "! 1 instruction file needs attention\n\n  ~ CLAUDE.md   claude   edited there\n\n→ dotcrate install\n")
	if plain := mustDo(t, cfg, home, "status"); plain != out {
		t.Errorf("plain status says\n%s", plain)
	}
}
