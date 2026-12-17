package adapters

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCodexAllExpansion(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  codex:\n    skills: all\n"+overrides)
	records, err := CodexPlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"render|codex|REPO/skills/my-deploy/SKILL.md|HOME/.codex/skills/my-deploy/SKILL.md|managed",
		"render|codex|REPO/upstream/anthropic-skills/skills/pdf/SKILL.md|HOME/.codex/skills/pdf/SKILL.md|managed",
		"render|codex|REPO/upstream/anthropic-skills/skills/pdf/scripts/x.py|HOME/.codex/skills/pdf/scripts/x.py|managed",
		"render|codex|REPO/upstream/other-src/skills/pdf/SKILL.md|HOME/.codex/skills/pdf-tools/SKILL.md|managed",
	}
	var got []string
	for _, r := range records {
		line := strings.ReplaceAll(r.Line(), cfg.RepoRoot, "REPO")
		got = append(got, filepath.ToSlash(strings.ReplaceAll(line, home, "HOME")))
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCodexIgnoresClaudeOnlyManifest(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  claude:\n    skills: all\n")
	records, err := CodexPlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 0 {
		t.Fatalf("codex planned %d records without a codex runtime entry", len(records))
	}
}
