package main

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/plan"
)

func TestStatusSections(t *testing.T) {
	findings := []app.FindingView{
		{Gate: "vetted", Level: "warning", Path: "upstream/src-a/skills/gamma", Message: "src-a/gamma is not approved"},
		{Gate: "static", Level: "error", Path: "skills/alpha/SKILL.md", Message: "bad\x1b[31m"},
		{Gate: "junk", Level: "error", Path: "skills/off/x.tmp", Message: "junk", Unselected: true}, // blocks nothing
		{Gate: "static", Level: "warning", Path: "skills/alpha/SKILL.md", Message: "long"},          // dotcrate check's to show
	}
	verdicts := []app.VerdictView{
		{Code: "OK", Owner: "claude", Destination: "/h/a"},
		{Code: "MISSING", Owner: "claude", Destination: "/h/b"},
	}
	want := []string{
		"Check errors that block install:",
		`  error|static|skills/alpha/SKILL.md|bad\x1b[31m`,
		"Vendored components waiting for review:",
		"  warning|vetted|upstream/src-a/skills/gamma|src-a/gamma is not approved",
		"Installed files that differ from the plan:",
		"  MISSING|claude|/h/b",
	}
	if got := statusSections(findings, verdicts); !slices.Equal(got, want) {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got := statusSections(findings[2:], verdicts[:1]); got != nil {
		t.Fatalf("nothing to report printed %q", got)
	}
}

// dotcrate status names a vendored component nobody approved yet, and leaves
// an error in a skill no runtime selects to dotcrate check.
func TestStatusReportsWhatWaitsForReview(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills:\n      all: true\n      exclude: [beta]\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "beta", "SKILL.md"), "no front matter\n")
	lines, err := statusLines(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	// nothing is installed yet, so the drift section lists MISSING files
	if len(lines) < 3 || lines[0] != "Vendored components waiting for review:" || !strings.Contains(lines[1], "|vetted|") || !strings.Contains(lines[1], "gamma") ||
		lines[2] != "Installed files that differ from the plan:" || slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, "beta") }) {
		t.Fatalf("status = %q, want gamma waiting for review, then drift, and no beta", lines)
	}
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
	lines, err := statusLines(cfg, home)
	if err != nil {
		t.Fatalf("status failed: %v", err)
	}
	if len(lines) < 2 || lines[0] != "Check errors that block install:" || !strings.HasPrefix(lines[1], "  error|plan|") ||
		slices.Contains(lines, "Installed files that differ from the plan:") {
		t.Fatalf("status = %q, want the plan error and no drift", lines)
	}
}

// dotcrate status --strict prints what status prints, and fails when that is
// anything: here an installed file edited by hand, then nothing after a
// reinstall.
// matrix: block
func TestStatusStrictFailsOnDrift(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	cfg := plan.Config{RepoRoot: repo}
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    instructions: CLAUDE.md\n")
	write(t, filepath.Join(repo, "CLAUDE.md"), "# me\n")
	run, verb, _, err := route([]string{"dotcrate", "status", "--strict"}, false)
	if run == nil || verb != "status" {
		t.Fatalf("route: %v", err)
	}
	if err := commands["install"](cfg, home); err != nil {
		t.Fatal(err)
	}
	if out := captureStdout(t, func() { err = run(cfg, home) }); err != nil || out != "" {
		t.Fatalf("clean: %v\n%s", err, out)
	}
	write(t, filepath.Join(home, ".claude", "CLAUDE.md"), "# edited\n")
	out := captureStdout(t, func() { err = run(cfg, home) })
	if !errors.Is(err, errNotClean) || !strings.Contains(out, "DRIFTED|claude|") {
		t.Fatalf("drift: %v\n%s", err, out)
	}
	if err := runStatus(cfg, home); err != nil {
		t.Fatalf("plain status must still exit 0: %v", err)
	}
}
