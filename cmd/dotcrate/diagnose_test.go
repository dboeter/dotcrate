package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

// A clean install whose AGENTS.md an override shadows: status --runtimes
// reports it and exits 0, while status, status --strict and uninstall
// behave as if the override were not there, and the override stays.
func TestStatusRuntimesReportsShadowingAndChangesNothingElse(t *testing.T) {
	t.Setenv("CODEX_HOME", "")
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	cfg := plan.Config{RepoRoot: repo}
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  codex:\n    instructions: AGENTS.md\n")
	write(t, filepath.Join(repo, "AGENTS.md"), "# managed\n")
	managed := filepath.Join(home, ".codex", "AGENTS.md")
	override := filepath.Join(home, ".codex", "AGENTS.override.md")
	write(t, override, "# override\n")
	mustDo(t, cfg, home, "install")
	state := read(t, filepath.Join(home, ".dotcrate", "state.json"))

	mustHave(t, "status --runtimes", mustDo(t, cfg, home, "status", "--runtimes"),
		"! 1 installed file is ignored\n\n  codex   ! AGENTS.md\n\n  ! ~/.codex/AGENTS.md\n    ~/.codex/AGENTS.override.md")
	// an ignored file is not drift
	mustHave(t, "status --strict", mustDo(t, cfg, home, "status", "--strict"), "✓ 1 instruction file installed, nothing to do\n")
	if got := read(t, filepath.Join(home, ".dotcrate", "state.json")); got != state {
		t.Errorf("status --runtimes changed the install state:\n%s", got)
	}
	mustDo(t, cfg, home, "uninstall")
	if _, err := os.Stat(managed); !os.IsNotExist(err) {
		t.Errorf("uninstall left %s (%v)", managed, err)
	}
	if got := read(t, override); got != "# override\n" {
		t.Errorf("the override changed: %q", got)
	}
}

func TestStatusRuntimesFailsWithoutAPlan(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  codex:\n    skills: [nope]\n")
	if out, err := do(plan.Config{RepoRoot: repo}, home, "status", "--runtimes"); err == nil || !strings.Contains(out, "nope") {
		t.Fatalf("err = %v, want the plan error\n%s", err, out)
	}
}
