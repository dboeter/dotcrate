package adapters

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
)

func TestAntigravityAllExpansion(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  antigravity:\n    skills: all\n"+overrides)
	records, err := AntigravityPlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"render|antigravity|REPO/skills/my-deploy/SKILL.md|HOME/.gemini/config/skills/my-deploy/SKILL.md|managed",
		"render|antigravity|REPO/upstream/anthropic-skills/skills/pdf/SKILL.md|HOME/.gemini/config/skills/pdf/SKILL.md|managed",
		"render|antigravity|REPO/upstream/anthropic-skills/skills/pdf/scripts/x.py|HOME/.gemini/config/skills/pdf/scripts/x.py|managed",
		"render|antigravity|REPO/upstream/other-src/skills/pdf/SKILL.md|HOME/.gemini/config/skills/pdf-tools/SKILL.md|managed",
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

func TestAntigravityIgnoresClaudeOnlyManifest(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  claude:\n    skills: all\n")
	records, err := AntigravityPlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 0 {
		t.Fatalf("antigravity planned %d records without an antigravity runtime entry", len(records))
	}
}

func TestAntigravityInstructionsBecomeAnAlwaysOnRule(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  antigravity:\n    instructions: instructions/AGENTS.md\n")
	src := filepath.Join(cfg.RepoRoot, "instructions", "AGENTS.md")
	write(t, src, "# me\n")
	want := []string{"render|antigravity|REPO/instructions/AGENTS.md|HOME/.gemini/config/rules/rig.md|managed"}
	if got := planLines(t, AntigravityPlan, cfg, home); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	records, _ := AntigravityPlan(cfg, home)
	got, err := core.Render(cfg, records[0])
	if err != nil {
		t.Fatal(err)
	}
	if want := "---\ntrigger: always_on\n---\n\n# me\n"; string(got) != want {
		t.Fatalf("rule = %q, want %q", got, want)
	}
	// a source with its own frontmatter chose its trigger
	write(t, src, "---\ntrigger: manual\n---\n# me\n")
	if got, _ := core.Render(cfg, records[0]); string(got) != "---\ntrigger: manual\n---\n# me\n" {
		t.Fatalf("rule with frontmatter = %q", got)
	}
	// frontmatter without a trigger gains always_on; a leading horizontal
	// rule is not frontmatter
	for in, want := range map[string]string{
		"---\ndescription: house rules\n---\n# me\n": "---\ntrigger: always_on\ndescription: house rules\n---\n# me\n",
		"---\n# me\n": "---\ntrigger: always_on\n---\n\n---\n# me\n",
	} {
		write(t, src, in)
		if got, err := core.Render(cfg, records[0]); err != nil || string(got) != want {
			t.Fatalf("rule from %q = %q, %v; want %q", in, got, err, want)
		}
	}
}

// agy truncates a rule over 24,000 bytes; dotcrate refuses before mutation.
// matrix: block
func TestAntigravityRefusesARuleOverTheLimit(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  antigravity:\n    instructions: instructions/AGENTS.md\n")
	src := filepath.Join(cfg.RepoRoot, "instructions", "AGENTS.md")
	// the limit counts the added frontmatter
	write(t, src, strings.Repeat("x", agyRuleLimit-len(agyAlwaysOn)+1))
	_, err := AntigravityPlan(cfg, home)
	if err == nil || !strings.Contains(err.Error(), "24000") {
		t.Fatalf("err = %v, want the 24000-byte limit", err)
	}
	write(t, src, strings.Repeat("x", agyRuleLimit-len(agyAlwaysOn)))
	if _, err := AntigravityPlan(cfg, home); err != nil {
		t.Fatalf("a rule of exactly 24000 bytes: %v", err)
	}
}
