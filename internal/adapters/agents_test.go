package adapters

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

// agentFixture adds agent definitions to the fixed repo: one own, one
// vendored by other-src, and an own "pdf" that shares a skill's name.
func agentFixture(t *testing.T, installYML string) (plan.Config, string) {
	t.Helper()
	cfg, home := fixture(t, installYML)
	write(t, filepath.Join(cfg.RepoRoot, "agents", "reviewer.md"), "---\nname: reviewer\ndescription: r\n---\n")
	write(t, filepath.Join(cfg.RepoRoot, "agents", "pdf.md"), "---\nname: pdf\ndescription: p\n---\n")
	write(t, filepath.Join(cfg.RepoRoot, "upstream", "other-src", "agents", "planner.md"), "---\nname: planner\ndescription: p\n---\n")
	return cfg, home
}

func TestClaudePlansAgentDefinitions(t *testing.T) {
	cfg, home := agentFixture(t, "runtimes:\n  claude:\n    skills: [my-deploy]\n    agents: all\n"+
		"overrides:\n  other-src/pdf: pdf-tools\n  other-src/planner: planner-x\n")
	want := []string{
		"render|claude|REPO/skills/my-deploy/SKILL.md|HOME/.claude/skills/my-deploy/SKILL.md|managed",
		"render|claude|REPO/agents/pdf.md|HOME/.claude/agents/pdf.md|managed",
		"render|claude|REPO/agents/reviewer.md|HOME/.claude/agents/reviewer.md|managed",
		"render|claude|REPO/upstream/other-src/agents/planner.md|HOME/.claude/agents/planner-x.md|managed",
	}
	got := normalized(t, cfg, home)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	records, err := ClaudePlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	renderers := map[string]string{"pdf.md": "identity", "reviewer.md": "identity", "planner-x.md": "agent-name"}
	for _, r := range records[1:] {
		if base := filepath.Base(r.Destination); r.Renderer != renderers[base] {
			t.Errorf("agent definition %s renders with %q, want %q", base, r.Renderer, renderers[base])
		}
	}
}

// The installed name comes from the destination file stem: an agent
// definition has no directory of its own.
func TestAgentNameRendersInstalledName(t *testing.T) {
	src := filepath.Join(t.TempDir(), "agents", "planner.md")
	write(t, src, "---\r\nname: planner\r\ndescription: p\r\n---\r\nname: body\r\n")
	got, err := renderAgentName(plan.Config{}, src, filepath.Join(t.TempDir(), "agents", "planner-x.md"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "---\r\nname: planner-x\r\ndescription: p\r\n---\r\nname: body\r\n"; string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	write(t, src, "---\ndescription: p\n---\n")
	if _, err := renderAgentName(plan.Config{}, src, "/h/agents/planner-x.md"); err == nil {
		t.Fatal("expected error for frontmatter without name")
	}
}

func TestAbsentAgentsKeyPlansNoAgentDefinitions(t *testing.T) {
	cfg, home := agentFixture(t, "runtimes:\n  claude:\n    skills: [my-deploy]\n")
	if got := normalized(t, cfg, home); len(got) != 1 {
		t.Fatalf("want only the my-deploy skill, got %v", got)
	}
}

func TestExcludeDropsFromAll(t *testing.T) {
	cfg, home := agentFixture(t, "runtimes:\n  claude:\n    skills: {all: true, exclude: [pdf]}\n    agents: {all: true, exclude: [pdf, reviewer]}\n"+overrides)
	want := []string{
		"render|claude|REPO/skills/my-deploy/SKILL.md|HOME/.claude/skills/my-deploy/SKILL.md|managed",
		"render|claude|REPO/upstream/other-src/skills/pdf/SKILL.md|HOME/.claude/skills/pdf-tools/SKILL.md|managed",
		"render|claude|REPO/upstream/other-src/agents/planner.md|HOME/.claude/agents/planner.md|managed",
	}
	got := normalized(t, cfg, home)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestExcludeErrorsNameRuntimeAndEntry(t *testing.T) {
	for yml, want := range map[string]string{
		"skills: {all: true, exclude: [ghost]}":                  `"ghost"`,
		"skills: {all: true, exclude: [pdf, pdf]}":               `repeats "pdf"`,
		"agents: {all: true, exclude: [pdf, reviewer, planner]}": "zero components",
	} {
		cfg, home := agentFixture(t, "runtimes:\n  claude:\n    "+yml+"\n")
		_, err := plan.Compose(cfg, home)
		if err == nil || !strings.Contains(err.Error(), "claude") || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want error naming claude and %s, got %v", yml, want, err)
		}
	}
}

// A runtime without a destination for a type fails the plan when
// install.yml selects that type for it, even with nothing to place.
// matrix: block
func TestUnsupportedTypeFailsNamingRuntimeAndType(t *testing.T) {
	for _, runtime := range []string{"pi", "freehand"} {
		for _, agents := range []string{"all", "[reviewer]", "{all: true, exclude: [pdf]}"} {
			cfg, home := agentFixture(t, "runtimes:\n  "+runtime+":\n    skills: all\n    agents: "+agents+"\n"+overrides)
			_, err := plan.Compose(cfg, home)
			if err == nil || !strings.Contains(err.Error(), runtime) || !strings.Contains(err.Error(), "agent definitions") {
				t.Errorf("%s agents: %s: want a planner error naming the runtime and type, got %v", runtime, agents, err)
			}
		}
		// selecting nothing of the type is not an error
		cfg, home := agentFixture(t, "runtimes:\n  "+runtime+":\n    skills: all\n    agents: []\n"+overrides)
		if _, err := plan.Compose(cfg, home); err != nil {
			t.Errorf("%s with an empty agents list: %v", runtime, err)
		}
	}
}

func TestRuntimesListSupportedTypes(t *testing.T) {
	got := map[string]string{}
	for _, rt := range Runtimes() {
		var types []string
		for _, ty := range rt.Types {
			types = append(types, string(ty))
		}
		got[rt.Name] = strings.Join(types, ",")
	}
	want := map[string]string{
		"claude": "skill,agent definition,hook", "codex": "skill,agent definition,hook", "antigravity": "skill,agent definition,hook",
		"opencode": "skill,agent definition", "pi": "skill", "freehand": "skill,hook",
	}
	for name, w := range want {
		if got[name] != w {
			t.Errorf("%s supports %q, want %q", name, got[name], w)
		}
	}
}

func TestSkillIndexListsSkillsOnly(t *testing.T) {
	cfg, _ := agentFixture(t, overrides)
	got, err := renderSkillIndex(cfg, cfg.RepoRoot, "")
	if err != nil {
		t.Fatal(err)
	}
	want := "# generated by dotcrate install; do not edit\nmy-deploy own/my-deploy\npdf anthropic-skills/pdf\npdf-tools other-src/pdf\n"
	if string(got) != want {
		t.Fatalf("skill index:\n%s\nwant:\n%s", got, want)
	}
}
