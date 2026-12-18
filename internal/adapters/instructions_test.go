package adapters

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
)

func TestInstructionsEmitOneRenderRecordBeforeSettings(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  claude:\n    skills: [my-deploy]\n    instructions: instructions/claude.md\n    settings: settings/claude.json\n")
	write(t, filepath.Join(cfg.RepoRoot, "instructions", "claude.md"), "# me\n")
	want := []string{
		"render|claude|REPO/skills/my-deploy/SKILL.md|HOME/.claude/skills/my-deploy/SKILL.md|managed",
		"render|claude|REPO/instructions/claude.md|HOME/.claude/CLAUDE.md|managed",
		"merge|claude|REPO/settings/claude.json|HOME/.claude/settings.json|json",
	}
	if got := normalized(t, cfg, home); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestInstructionsRefusals(t *testing.T) {
	for name, c := range map[string]struct{ yml, want string }{
		"outside the config": {"runtimes:\n  claude:\n    instructions: ../CLAUDE.md\n", "inside the config"},
		"absolute":           {"runtimes:\n  claude:\n    instructions: /etc/CLAUDE.md\n", "inside the config"},
		"missing file":       {"runtimes:\n  claude:\n    instructions: instructions/nope.md\n", "nope.md"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, home := fixture(t, c.yml)
			_, err := ClaudePlan(cfg, home)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

// Several instruction files compose, in the listed order, into one
// render record whose source is the config; the renderer joins them with
// one blank line, ending each with a newline.
func TestInstructionsComposeSeveralFilesInOrder(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  claude:\n    instructions: [instructions/shared.md, instructions/claude.md]\n")
	write(t, filepath.Join(cfg.RepoRoot, "instructions", "shared.md"), "# Shared\nno newline at end")
	write(t, filepath.Join(cfg.RepoRoot, "instructions", "claude.md"), "# Claude\n")
	want := []string{"render|claude|REPO|HOME/.claude/CLAUDE.md|managed"}
	if got := normalized(t, cfg, home); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	records, err := ClaudePlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	data, err := core.Render(cfg, records[0])
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "# Shared\nno newline at end\n\n# Claude\n" {
		t.Fatalf("composed %q", data)
	}
	// one file in a list is the plain record, as before
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    instructions: [instructions/claude.md]\n")
	if got := normalized(t, cfg, home); got[0] != "render|claude|REPO/instructions/claude.md|HOME/.claude/CLAUDE.md|managed" {
		t.Fatalf("single-file list: %v", got)
	}
}

// Composed text for antigravity still becomes an always-on rule, and the
// rule limit applies to the whole.
func TestInstructionsComposeForAntigravityAsOneRule(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  antigravity:\n    instructions: [a.md, b.md]\n")
	write(t, filepath.Join(cfg.RepoRoot, "a.md"), "A\n")
	write(t, filepath.Join(cfg.RepoRoot, "b.md"), "B\n")
	records, err := AntigravityPlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	data, err := core.Render(cfg, records[0])
	if err != nil || string(data) != "---\ntrigger: always_on\n---\n\nA\n\nB\n" {
		t.Fatalf("composed %q, %v", data, err)
	}
	write(t, filepath.Join(cfg.RepoRoot, "b.md"), strings.Repeat("x", 24000))
	if _, err := AntigravityPlan(cfg, home); err == nil || !strings.Contains(err.Error(), "24000") {
		t.Fatalf("err = %v, want the rule limit", err)
	}
}

// Each listed file is checked: a missing one, one listed twice, or a
// vendored one fails the plan, naming it.
// matrix: block
func TestInstructionsListRefusals(t *testing.T) {
	for name, c := range map[string]struct{ list, want string }{
		"missing":  {"[a.md, nope.md]", "nope.md"},
		"twice":    {"[a.md, a.md]", "twice"},
		"vendored": {"[a.md, upstream/anthropic-skills/x.md]", "vendored file under upstream/"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, home := fixture(t, "runtimes:\n  claude:\n    instructions: "+c.list+"\n")
			write(t, filepath.Join(cfg.RepoRoot, "a.md"), "A\n")
			write(t, filepath.Join(cfg.RepoRoot, "upstream", "anthropic-skills", "x.md"), "X\n")
			if _, err := ClaudePlan(cfg, home); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

// Codex's instruction file installs as ~/.codex/AGENTS.md, through the
// renderer that holds it to Codex's documented 32 KiB limit; a larger
// file, one or composed, fails the plan before any mutation.
// matrix: block
func TestCodexInstructionsInstallAsAgentsMDWithinTheLimit(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  codex:\n    instructions: instructions/codex.md\n")
	write(t, filepath.Join(cfg.RepoRoot, "instructions", "codex.md"), "# Codex\n")
	want := "render|codex|REPO/instructions/codex.md|HOME/.codex/AGENTS.md|managed"
	if got := planLines(t, CodexPlan, cfg, home); len(got) != 1 || got[0] != want {
		t.Fatalf("records %v, want %s", got, want)
	}
	write(t, filepath.Join(cfg.RepoRoot, "instructions", "codex.md"), strings.Repeat("x", 32*1024+1))
	if _, err := CodexPlan(cfg, home); err == nil || !strings.Contains(err.Error(), "32768") {
		t.Fatalf("err = %v, want the limit", err)
	}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  codex:\n    instructions: [a.md, b.md]\n")
	write(t, filepath.Join(cfg.RepoRoot, "a.md"), strings.Repeat("a", 20000))
	write(t, filepath.Join(cfg.RepoRoot, "b.md"), strings.Repeat("b", 20000))
	if _, err := CodexPlan(cfg, home); err == nil || !strings.Contains(err.Error(), "32768") {
		t.Fatalf("composed: err = %v, want the limit", err)
	}
}

// Every runtime with an instruction file composes a list; an empty file
// in the list adds no text and no extra blank line.
func TestInstructionsComposeForEveryRuntime(t *testing.T) {
	for _, c := range []struct {
		runtime, want string
		fn            plan.PlannerFunc
	}{
		{"opencode", "A\n\nB\n", OpenCodePlan},
		{"pi", "A\n\nB\n", PiPlan},
		{"freehand", "A\n\nB\n", FreehandPlan},
		{"codex", "A\n\nB\n", CodexPlan},
		{"claude", "A\n\nB\n", ClaudePlan},
	} {
		cfg, home := fixture(t, "runtimes:\n  "+c.runtime+":\n    instructions: [a.md, empty.md, b.md]\n")
		write(t, filepath.Join(cfg.RepoRoot, "a.md"), "A\n")
		write(t, filepath.Join(cfg.RepoRoot, "empty.md"), "")
		write(t, filepath.Join(cfg.RepoRoot, "b.md"), "B\n")
		records, err := c.fn(cfg, home)
		if err != nil {
			t.Fatalf("%s: %v", c.runtime, err)
		}
		data, err := core.Render(cfg, records[0])
		if err != nil || string(data) != c.want {
			t.Fatalf("%s composed %q, %v; want %q", c.runtime, data, err, c.want)
		}
	}
}

// Exactly Codex's documented limit is accepted; one byte more is refused.
func TestCodexInstructionsAcceptExactlyTheLimit(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  codex:\n    instructions: codex.md\n")
	write(t, filepath.Join(cfg.RepoRoot, "codex.md"), strings.Repeat("x", 32*1024))
	if _, err := CodexPlan(cfg, home); err != nil {
		t.Fatalf("32768 bytes: %v", err)
	}
}
