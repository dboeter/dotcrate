package adapters

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/plan"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fixture builds the fixed repo: one own skill, two vendored sources
// both shipping "pdf", one declared override renaming other-src's copy.
func fixture(t *testing.T, installYML string) (plan.Config, string) {
	t.Helper()
	repo, home := t.TempDir(), t.TempDir()
	write(t, filepath.Join(repo, "skills", "my-deploy", "SKILL.md"), "# my-deploy\n")
	write(t, filepath.Join(repo, "upstream", "anthropic-skills", "skills", "pdf", "SKILL.md"), "# pdf\n")
	write(t, filepath.Join(repo, "upstream", "anthropic-skills", "skills", "pdf", "scripts", "x.py"), "print()\n")
	write(t, filepath.Join(repo, "upstream", "other-src", "skills", "pdf", "SKILL.md"), "# pdf too\n")
	if installYML != "" {
		write(t, filepath.Join(repo, "install.yml"), installYML)
	}
	return plan.Config{RepoRoot: repo}, home
}

func normalized(t *testing.T, cfg plan.Config, home string) []string {
	t.Helper()
	records, err := ClaudePlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range records {
		line := strings.ReplaceAll(r.Line(), cfg.RepoRoot, "REPO")
		// slashes keep the expectations valid on windows too
		out = append(out, filepath.ToSlash(strings.ReplaceAll(line, home, "HOME")))
	}
	// planning never mutates the filesystem
	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("planning mutated home: %v", entries)
	}
	return out
}

const overrides = "overrides:\n  other-src/pdf: pdf-tools\n"

func TestAllExpansion(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  claude:\n    skills: all\n"+overrides)
	want := []string{
		"render|claude|REPO/skills/my-deploy/SKILL.md|HOME/.claude/skills/my-deploy/SKILL.md|managed",
		"render|claude|REPO/upstream/anthropic-skills/skills/pdf/SKILL.md|HOME/.claude/skills/pdf/SKILL.md|managed",
		"render|claude|REPO/upstream/anthropic-skills/skills/pdf/scripts/x.py|HOME/.claude/skills/pdf/scripts/x.py|managed",
		"render|claude|REPO/upstream/other-src/skills/pdf/SKILL.md|HOME/.claude/skills/pdf-tools/SKILL.md|managed",
	}
	got := normalized(t, cfg, home)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestIncludeListFilteringAndOverrideRename(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  claude:\n    skills:\n      - pdf-tools\n      - my-deploy\n"+overrides)
	want := []string{
		"render|claude|REPO/upstream/other-src/skills/pdf/SKILL.md|HOME/.claude/skills/pdf-tools/SKILL.md|managed",
		"render|claude|REPO/skills/my-deploy/SKILL.md|HOME/.claude/skills/my-deploy/SKILL.md|managed",
	}
	got := normalized(t, cfg, home)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestNoManifestOrNoRuntimePlansNothing(t *testing.T) {
	for _, installYML := range []string{"", "runtimes:\n  other:\n    skills: all\n"} {
		cfg, home := fixture(t, installYML)
		if got := normalized(t, cfg, home); len(got) != 0 {
			t.Fatalf("install.yml %q: got records %v, want none", installYML, got)
		}
	}
}

func TestUnknownIncludeNameFails(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  claude:\n    skills:\n      - ghost\n")
	if _, err := ClaudePlan(cfg, home); err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Fatalf("want unknown-skill error, got %v", err)
	}
}

func TestUnknownOverrideKeyFails(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  claude:\n    skills: all\noverrides:\n  nowhere/pdf: x\n")
	if _, err := ClaudePlan(cfg, home); err == nil || !strings.Contains(err.Error(), "nowhere/pdf") {
		t.Fatalf("want override-key error, got %v", err)
	}
}

// A staged install.yml in cfg.Install replaces the one on disk: the
// facade recomposes drafts without writing them.
func TestStagedInstallReplacesDisk(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  claude:\n    skills: [my-deploy]\n")
	staged, err := manifest.ParseInstall([]byte("runtimes:\n  claude:\n    skills: all\n" + overrides))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Install = &staged
	got := normalized(t, cfg, home)
	if len(got) != 4 {
		t.Fatalf("staged all should plan 4 records, got %d:\n%s", len(got), strings.Join(got, "\n"))
	}
}
