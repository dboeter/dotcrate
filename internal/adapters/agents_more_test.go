package adapters

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
)

const reviewerAgent = "---\nname: reviewer\ndescription: Reviews code.\ntools: Read, Grep, Glob\nmodel: sonnet\ncolor: blue\neffort: high\n---\n\nYou review code.\nBe \"strict\" \\ terse.\n"

// renderAgent plans runtime with one agent definition, and renders its
// record, returning the planned line and the bytes.
func renderAgent(t *testing.T, runtime string, fn plan.PlannerFunc, agent string) (string, string, error) {
	t.Helper()
	cfg, home := fixture(t, "runtimes:\n  "+runtime+":\n    agents: [reviewer]\n")
	write(t, filepath.Join(cfg.RepoRoot, "agents", "reviewer.md"), agent)
	records, err := fn(cfg, home)
	if err != nil {
		return "", "", err
	}
	data, err := core.Render(cfg, records[0])
	if err != nil {
		t.Fatal(err)
	}
	line := strings.ReplaceAll(strings.ReplaceAll(records[0].Line(), cfg.RepoRoot, "REPO"), home, "HOME")
	return filepath.ToSlash(line), string(data), nil
}

// A Claude Code agent definition becomes a Codex agent role file: the
// body as developer_instructions, read-only tools as the read-only
// sandbox, effort as model_reasoning_effort; model and color dropped.
func TestCodexAgentTranslation(t *testing.T) {
	line, got, err := renderAgent(t, "codex", CodexPlan, reviewerAgent)
	if err != nil {
		t.Fatal(err)
	}
	if line != "render|codex|REPO/agents/reviewer.md|HOME/.codex/agents/reviewer.toml|managed" {
		t.Fatalf("record %s", line)
	}
	want := "name = 'reviewer'\ndescription = 'Reviews code.'\nmodel_reasoning_effort = 'high'\nsandbox_mode = 'read-only'\ndeveloper_instructions = \"\"\"\nYou review code.\nBe \"strict\" \\\\ terse.\n\"\"\"\n"
	if got != want {
		t.Fatalf("translated:\n%s\nwant:\n%s", got, want)
	}
	var back codexAgentFile
	if err := toml.Unmarshal([]byte(got), &back); err != nil || back.DeveloperInstructions != "You review code.\nBe \"strict\" \\ terse.\n" {
		t.Fatalf("decoded %+v, %v", back, err)
	}
	// no tools key keeps Codex's sandbox
	_, got, err = renderAgent(t, "codex", CodexPlan, "---\nname: reviewer\ndescription: d\n---\nGo.\n")
	if want := "name = 'reviewer'\ndescription = 'd'\ndeveloper_instructions = \"\"\"\nGo.\n\"\"\"\n"; err != nil || got != want {
		t.Fatalf("no tools: %q, %v; want %q", got, err, want)
	}
}

// A Claude Code agent definition becomes an OpenCode subagent; a tool
// list sets every mapped OpenCode tool on or off.
func TestOpenCodeAgentTranslation(t *testing.T) {
	agent := "---\nname: reviewer\ndescription: Reviews code.\ntools: Read, Grep, Glob, Bash\nmodel: sonnet\n---\n\nYou review code.\n"
	line, got, err := renderAgent(t, "opencode", OpenCodePlan, agent)
	if err != nil {
		t.Fatal(err)
	}
	if line != "render|opencode|REPO/agents/reviewer.md|HOME/.config/opencode/agents/reviewer.md|managed" {
		t.Fatalf("record %s", line)
	}
	want := "---\ndescription: Reviews code.\nmode: subagent\ntools:\n    '*': false\n    bash: true\n    edit: false\n    glob: true\n    grep: true\n    read: true\n    webfetch: false\n    websearch: false\n    write: false\n---\n\nYou review code.\n"
	if got != want {
		t.Fatalf("translated:\n%s\nwant:\n%s", got, want)
	}
	_, got, err = renderAgent(t, "opencode", OpenCodePlan, "---\nname: reviewer\ndescription: d\n---\nGo.\n")
	if err != nil || got != "---\ndescription: d\nmode: subagent\n---\nGo.\n" {
		t.Fatalf("no tools: %q, %v", got, err)
	}
}

// What a runtime cannot express fails the plan before any mutation,
// naming the key or grant.
// matrix: block
func TestCodexAndOpenCodeAgentRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		runtime, agent, want string
	}{
		"codex: write tool":        {"codex", "---\nname: reviewer\ndescription: d\ntools: Read, Bash\n---\nGo.\n", `"Bash"`},
		"codex: scoped grant":      {"codex", "---\nname: reviewer\ndescription: d\ntools: Read(src/*)\n---\nGo.\n", "scoped"},
		"codex: unknown key":       {"codex", "---\nname: reviewer\ndescription: d\nskills: [x]\n---\nGo.\n", `"skills"`},
		"codex: no description":    {"codex", "---\nname: reviewer\ndescription: \" \"\n---\nGo.\n", "description"},
		"codex: empty body":        {"codex", "---\nname: reviewer\ndescription: d\n---\n\n", "developer instructions"},
		"codex: unmapped effort":   {"codex", "---\nname: reviewer\ndescription: d\neffort: max\n---\nGo.\n", `"max"`},
		"codex: non-string effort": {"codex", "---\nname: reviewer\ndescription: d\neffort: 3\n---\nGo.\n", "not a string"},
		"opencode: edit only":      {"opencode", "---\nname: reviewer\ndescription: d\ntools: Read, Edit\n---\nGo.\n", "Edit and Write"},
		"opencode: unknown grant":  {"opencode", "---\nname: reviewer\ndescription: d\ntools: Task\n---\nGo.\n", `"Task"`},
		"opencode: scoped grant":   {"opencode", "---\nname: reviewer\ndescription: d\ntools: Bash(git *)\n---\nGo.\n", "scoped"},
		"opencode: unknown key":    {"opencode", "---\nname: reviewer\ndescription: d\nhooks: {}\n---\nGo.\n", `"hooks"`},
	} {
		t.Run(name, func(t *testing.T) {
			fn := CodexPlan
			if c.runtime == "opencode" {
				fn = OpenCodePlan
			}
			if _, _, err := renderAgent(t, c.runtime, fn, c.agent); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}
