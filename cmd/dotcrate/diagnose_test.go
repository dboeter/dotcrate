package main

import (
	"os"
	"path/filepath"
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

// The mark says already that there is no test, so -v adds nothing to that.
func TestStatusRuntimesSaysOnceWhatHasNoTest(t *testing.T) {
	onPath(t, "claude")
	home := t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, "repo")}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "tidy", "SKILL.md"), skillText("tidy"))
	mustDo(t, cfg, home, "install")
	const want = "✓ No ignored files found\n\n  claude   ? skills\n\n  ? = DotCrate has no test for it yet\n"
	mustSay(t, "status --runtimes", mustDo(t, cfg, home, "status", "--runtimes"), want)
	mustSay(t, "status --runtimes -v", mustDo(t, cfg, home, "status", "--runtimes", "-v"), want)

	onPath(t)
	mustSay(t, "status --runtimes without the program", mustDo(t, cfg, home, "status", "--runtimes"),
		"✓ No ignored files found\n\n  claude   ? skills (the program is not on PATH)\n")
}

func TestStatusRuntimesFailsWithoutAPlan(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  codex:\n    skills: [nope]\n")
	out, err := do(plan.Config{RepoRoot: repo}, home, "status", "--runtimes")
	if err == nil {
		t.Error("it succeeded")
	}
	mustSay(t, "status --runtimes", out, "✗ Nothing checked, 1 error to fix first\n\n  ✗ install.yml   codex   skills: include list names unknown skill \"nope\"\n")
}

// Before its sources are there, a config can seem to select nothing.
func TestStatusRuntimesBeforeTheFirstFetch(t *testing.T) {
	cfg, home := vendoredRepo(t)
	for _, dir := range []string{"skills", "upstream"} {
		if err := os.Rename(filepath.Join(cfg.RepoRoot, dir), filepath.Join(home, dir)); err != nil {
			t.Fatal(err)
		}
	}
	mustSay(t, "with all", mustDo(t, cfg, home, "status", "--runtimes"), "Install would fetch src-a first, only then it is clear what changes\n→ dotcrate install\n")
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [gamma]\n")
	mustSay(t, "with a name", outputOf(cfg, home, "status", "--runtimes"),
		"✗ Nothing checked, src-a must be fetched first\n→ dotcrate install   fetches src-a first\n")

	// a renamed skill cannot be written without front matter, which no fetch solves
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\noverrides:\n  own/alpha: neat\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "alpha", "SKILL.md"), "no front matter\n")
	const broken = "✗ Nothing checked, 1 error to fix first\n\n  ✗ skills/neat   SKILL.md   frontmatter: missing opening delimiter\n"
	mustSay(t, "status --runtimes with a broken skill and a source to fetch", outputOf(cfg, home, "status", "--runtimes"), broken)
}
