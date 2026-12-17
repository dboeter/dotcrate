package adapters

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

// planLines runs a planner and returns its records with the repo and home
// replaced by REPO and HOME, in forward slashes.
func planLines(t *testing.T, fn plan.PlannerFunc, cfg plan.Config, home string) []string {
	t.Helper()
	records, err := fn(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range records {
		line := strings.ReplaceAll(r.Line(), cfg.RepoRoot, "REPO")
		out = append(out, filepath.ToSlash(strings.ReplaceAll(line, home, "HOME")))
	}
	return out
}

func TestPiPlansSkillsAndInstructions(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  pi:\n    skills: [my-deploy, pdf-tools]\n    instructions: instructions/AGENTS.md\n"+overrides)
	write(t, filepath.Join(cfg.RepoRoot, "instructions", "AGENTS.md"), "# me\n")
	want := []string{
		"render|pi|REPO/skills/my-deploy/SKILL.md|HOME/.pi/agent/skills/my-deploy/SKILL.md|managed",
		"render|pi|REPO/upstream/other-src/skills/pdf/SKILL.md|HOME/.pi/agent/skills/pdf-tools/SKILL.md|managed",
		"render|pi|REPO/instructions/AGENTS.md|HOME/.pi/agent/AGENTS.md|managed",
	}
	if got := planLines(t, PiPlan, cfg, home); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestOpenCodePlansSkillsAndInstructions(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  opencode:\n    skills: [my-deploy]\n    instructions: instructions/AGENTS.md\n")
	write(t, filepath.Join(cfg.RepoRoot, "instructions", "AGENTS.md"), "# me\n")
	want := []string{
		"render|opencode|REPO/skills/my-deploy/SKILL.md|HOME/.config/opencode/skills/my-deploy/SKILL.md|managed",
		"render|opencode|REPO/instructions/AGENTS.md|HOME/.config/opencode/AGENTS.md|managed",
	}
	if got := planLines(t, OpenCodePlan, cfg, home); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Pi has neither a declarative hook file nor agent definition files;
// OpenCode has no declarative hook file.
func TestPiAndOpenCodeRefuseAgentsAndHooks(t *testing.T) {
	for _, c := range []struct {
		runtime string
		fn      plan.PlannerFunc
		keys    []string
	}{{"pi", PiPlan, []string{"agents", "hooks"}}, {"opencode", OpenCodePlan, []string{"hooks"}}} {
		for _, key := range c.keys {
			cfg, home := hookFixture(t, "runtimes:\n  "+c.runtime+":\n    "+key+": all\n")
			_, err := c.fn(cfg, home)
			if err == nil || !strings.Contains(err.Error(), "has no destination for") {
				t.Errorf("%s with %s: err = %v, want no destination", c.runtime, key, err)
			}
		}
	}
}
