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
	run := func(args ...string) string {
		t.Helper()
		cmd, _, _, err := route(append([]string{"dotcrate"}, args...), false)
		if cmd == nil {
			t.Fatalf("route %v: %v", args, err)
		}
		return captureStdout(t, func() {
			if err := cmd(cfg, home); err != nil {
				t.Fatalf("%v: %v", args, err)
			}
		})
	}
	run("install")
	state := read(t, filepath.Join(home, ".dotcrate", "state.json"))

	out := run("status", "--runtimes")
	for _, want := range []string{"codex: ignored " + managed + "\n", "  evidence: " + override, "  next: "} {
		if !strings.Contains(out, want) {
			t.Errorf("status --runtimes misses %q:\n%s", want, out)
		}
	}
	if out := run("status") + run("status", "--strict"); out != "" {
		t.Errorf("an ignored file is not drift, but status printed:\n%s", out)
	}
	if got := read(t, filepath.Join(home, ".dotcrate", "state.json")); got != state {
		t.Errorf("status --runtimes changed the install state:\n%s", got)
	}
	run("uninstall")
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
	if err := runtimeStatus(plan.Config{RepoRoot: repo}, home); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("err = %v, want the plan error", err)
	}
}
