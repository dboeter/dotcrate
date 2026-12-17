package adapters

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
)

func TestAntigravityPlansAgentDefinitionsAsFolders(t *testing.T) {
	cfg, home := agentFixture(t, "runtimes:\n  antigravity:\n    agents: [reviewer, planner-x]\n"+
		"overrides:\n  other-src/planner: planner-x\n")
	want := []string{
		"render|antigravity|REPO/agents/reviewer.md|HOME/.gemini/config/agents/reviewer/agent.md|managed",
		"render|antigravity|REPO/upstream/other-src/agents/planner.md|HOME/.gemini/config/agents/planner-x/agent.md|managed",
	}
	if got := planLines(t, AntigravityPlan, cfg, home); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	records, _ := AntigravityPlan(cfg, home)
	got, err := core.Render(cfg, records[1])
	if err != nil {
		t.Fatal(err)
	}
	// the installed name, from the folder; no tools means every tool
	wantMD := "---\nname: planner-x\ndescription: p\nsubagent: true\nmainAgent: false\n" +
		"tools: [read_file, edit_file, write_file, run_command, manage_task, search_web]\n---\n"
	if string(got) != wantMD {
		t.Fatalf("agent.md:\n%s\nwant:\n%s", got, wantMD)
	}
}

func TestAntigravityTranslatesClaudeFrontmatter(t *testing.T) {
	for name, c := range map[string]struct{ dir, in, want string }{
		"comma string, dropped fields, body kept": {
			"scout",
			"---\r\nname: scout\r\ndescription: Finds files.\r\ntools: Read, Grep, Glob, Bash\r\nmodel: haiku\r\ncolor: blue\r\neffort: low\r\n---\r\n\r\nYou scout.\r\n",
			"---\nname: scout\ndescription: Finds files.\nsubagent: true\nmainAgent: false\ntools: [read_file, run_command, manage_task]\n---\r\n\r\nYou scout.\r\n",
		},
		"yaml list, multi-line description": {
			"w",
			"---\nname: w\ndescription: |\n  Writes.\n  Edits.\ntools: [Write, Edit, MultiEdit, WebFetch, WebSearch]\n---\nbody\n",
			"---\nname: w\ndescription: |\n    Writes.\n    Edits.\nsubagent: true\nmainAgent: false\ntools: [write_file, edit_file, search_web]\n---\nbody\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			src := filepath.Join(t.TempDir(), "a.md")
			write(t, src, c.in)
			got, err := agentTranslation(translateAntigravityAgent)(plan.Config{}, src, "/h/agents/"+c.dir+"/agent.md")
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.want {
				t.Fatalf("got:\n%q\nwant:\n%q", got, c.want)
			}
		})
	}
}

// Each refusal names what to change; nothing is dropped that grants or
// limits what the agent may do.
// matrix: block
func TestAntigravityAgentRefusals(t *testing.T) {
	for name, c := range map[string]struct{ fm, want string }{
		"scoped grant":   {"description: d\ntools: Read, Bash(git *)", `"Bash(git *)"`},
		"unknown tool":   {"description: d\ntools: Read, TodoWrite", `"TodoWrite"`},
		"mcp tool":       {"description: d\ntools: [mcp__github__search]", `"mcp__github__search"`},
		"skill tool":     {"description: d\ntools: Read, Skill", `"Skill"`},
		"skills field":   {"description: d\nskills: [find-docs]", "skills"},
		"unknown field":  {"description: d\npermissionMode: plan", "permissionMode"},
		"no description": {"tools: Read", "description"},
		"built-in name":  {"description: d", "built-in"},
		"no frontmatter": {"", "frontmatter"},
	} {
		t.Run(name, func(t *testing.T) {
			agentName := "reviewer"
			if name == "built-in name" {
				agentName = "browser"
			}
			cfg, home := agentFixture(t, "runtimes:\n  antigravity:\n    agents: ["+agentName+"]\n")
			body := "body\n"
			if c.fm != "" {
				body = "---\nname: " + agentName + "\n" + c.fm + "\n---\nbody\n"
			}
			write(t, filepath.Join(cfg.RepoRoot, "agents", agentName+".md"), body)
			_, err := AntigravityPlan(cfg, home)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to name %q", err, c.want)
			}
		})
	}
}
