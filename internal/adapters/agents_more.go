package adapters

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"gopkg.in/yaml.v3"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
)

// Agent definitions for Codex and OpenCode are translated from Claude
// Code's format, as for Antigravity (antigravity_agents.go): a key or a
// grant the runtime cannot express fails the plan, since dropping it
// would change what the agent may do. model and color only tune how the
// agent looks or which model runs it, so they are dropped, as for agy;
// effort maps to Codex's model_reasoning_effort when Codex shares the
// value (another value fails) and is dropped for OpenCode.

// agentTranslator writes an agent definition of a config in a runtime's
// own form, for the file at destination. It reads no file and has no side
// effects, so an import can compare with bytes it holds.
type agentTranslator func(data []byte, destination string) ([]byte, error)

// agentTranslation makes the renderer of a translator.
func agentTranslation(translate agentTranslator) core.Renderer {
	return func(_ plan.Config, source, destination string) ([]byte, error) {
		data, err := os.ReadFile(source)
		if err != nil {
			return nil, err
		}
		return translate(data, destination)
	}
}

// claudeAgentKeys are the Claude Code frontmatter keys every
// translation accepts; any other key fails the plan.
var claudeAgentKeys = []string{"name", "description", "tools", "model", "color", "effort"}

// claudeAgent is a Claude Code agent definition read for translation to
// one runtime: its frontmatter, its closing --- line and the body after
// it. runtime is the install.yml name an error tells the user to exclude
// the definition for; label is what the error calls the runtime.
type claudeAgent struct {
	runtime, label string
	fm             map[string]any
	closing, body  string
}

func readClaudeAgent(data []byte, runtime, label string) (claudeAgent, error) {
	head, closing, body, err := splitFrontmatter(string(data))
	if err != nil {
		return claudeAgent{}, err
	}
	var fm map[string]any
	if err := yaml.Unmarshal([]byte(head), &fm); err != nil {
		return claudeAgent{}, err
	}
	return claudeAgent{runtime: runtime, label: label, fm: fm, closing: closing, body: body}, nil
}

// checkKeys fails on a frontmatter key outside claudeAgentKeys.
func (a claudeAgent) checkKeys() error {
	for _, k := range slices.Sorted(maps.Keys(a.fm)) {
		if !slices.Contains(claudeAgentKeys, k) {
			return fmt.Errorf("frontmatter key %q has no %s equivalent; remove it or exclude the agent definition for %s", k, a.label, a.runtime)
		}
	}
	return nil
}

func (a claudeAgent) description() (string, error) {
	d, _ := a.fm["description"].(string)
	if strings.TrimSpace(d) == "" {
		return "", fmt.Errorf("%s requires a description", a.label)
	}
	return d, nil
}

// grants returns the tools key as a list of plain grants, or nil with
// ok false when the key is absent (Claude Code: every tool). A scoped
// grant such as Bash(git *) fails: no target runtime scopes grants, and
// dropping the scope would widen it.
func (a claudeAgent) grants() (grants []string, ok bool, err error) {
	switch x := a.fm["tools"].(type) {
	case nil:
		return nil, false, nil
	case string:
		for g := range strings.SplitSeq(x, ",") {
			if g = strings.TrimSpace(g); g != "" {
				grants = append(grants, g)
			}
		}
	case []any:
		for _, e := range x {
			s, isStr := e.(string)
			if !isStr {
				return nil, false, errors.New("tools must be a list of tool names")
			}
			if s = strings.TrimSpace(s); s != "" {
				grants = append(grants, s)
			}
		}
	default:
		return nil, false, errors.New("tools must be a string or a list of tool names")
	}
	for _, g := range grants {
		if strings.Contains(g, "(") {
			return nil, false, fmt.Errorf("tool grant %q is scoped and %s has no scoped grants; remove the scope or exclude the agent definition for %s", g, a.label, a.runtime)
		}
	}
	return grants, true, nil
}

// codexReadOnly are the Claude Code grants Codex's read-only sandbox
// allows; a tool list of only these becomes sandbox_mode = "read-only".
var codexReadOnly = []string{"Read", "Glob", "Grep"}

// codexEfforts are the Claude Code effort values Codex's
// model_reasoning_effort shares.
var codexEfforts = []string{"low", "medium", "high"}

// codexAgentFile is the agent role file Codex 0.170.0 discovers in
// ~/.codex/agents/*.toml: name, description and developer_instructions
// are required; any config.toml key may follow (openai/codex
// agent-roles/src/agent_role_config.rs at ae5fc446, read 2026-12-06).
type codexAgentFile struct {
	Name                  string `toml:"name"`
	Description           string `toml:"description"`
	ModelReasoningEffort  string `toml:"model_reasoning_effort,omitempty"`
	SandboxMode           string `toml:"sandbox_mode,omitempty"`
	DeveloperInstructions string `toml:"developer_instructions,multiline"`
}

// translateCodexAgent translates a Claude Code agent definition into a
// Codex agent role file: the installed name from the destination's stem,
// the body as developer_instructions. Codex has no per-agent tool list:
// no tools key keeps Codex's own sandbox, a list of read-only tools
// becomes the read-only sandbox, and any other list fails. effort maps
// to model_reasoning_effort when Codex shares the value.
func translateCodexAgent(data []byte, destination string) ([]byte, error) {
	a, err := readClaudeAgent(data, "codex", "codex")
	if err != nil {
		return nil, err
	}
	if err := a.checkKeys(); err != nil {
		return nil, err
	}
	f := codexAgentFile{Name: strings.TrimSuffix(filepath.Base(destination), ".toml")}
	if f.Description, err = a.description(); err != nil {
		return nil, err
	}
	if f.DeveloperInstructions = strings.TrimLeft(a.body, "\r\n"); strings.TrimSpace(f.DeveloperInstructions) == "" {
		return nil, errors.New("codex requires developer instructions; the agent definition's body is empty")
	}
	grants, listed, err := a.grants()
	if err != nil {
		return nil, err
	}
	if listed {
		for _, g := range grants {
			if !slices.Contains(codexReadOnly, g) {
				return nil, fmt.Errorf("tool grant %q: Codex has no per-agent tool list, only a sandbox, and a list beyond %s cannot be expressed; remove tools or exclude the agent definition for codex",
					g, strings.Join(codexReadOnly, ", "))
			}
		}
		f.SandboxMode = "read-only"
	}
	raw := a.fm["effort"]
	e, isStr := raw.(string)
	switch {
	case raw == nil:
	case !isStr:
		return nil, fmt.Errorf("effort %v is not a string; use one of %s or remove it", raw, strings.Join(codexEfforts, ", "))
	case e == "":
	case slices.Contains(codexEfforts, e):
		f.ModelReasoningEffort = e
	default:
		return nil, fmt.Errorf("effort %q has no Codex model_reasoning_effort; use one of %s or remove it", e, strings.Join(codexEfforts, ", "))
	}
	return toml.Marshal(f)
}

// openCodeTools maps a Claude Code grant to OpenCode's legacy tools key;
// OpenCode 2.4.4 resolves bash to its shell permission and write and
// edit to one edit permission (checked with opencode debug agents,
// 2026-12-06; opencode.ai/docs/agents).
var openCodeTools = map[string]string{
	"Read":      "read",
	"Glob":      "glob",
	"Grep":      "grep",
	"Edit":      "edit",
	"MultiEdit": "edit",
	"Write":     "write",
	"Bash":      "bash",
	"WebFetch":  "webfetch",
	"WebSearch": "websearch",
}

// openCodeAgentFile is the frontmatter dotcrate writes, in this key order.
type openCodeAgentFile struct {
	Description string          `yaml:"description"`
	Mode        string          `yaml:"mode"`
	Tools       map[string]bool `yaml:"tools,omitempty"`
}

// translateOpenCodeAgent translates a Claude Code agent definition into an
// OpenCode agent: a subagent with the description, its name from the
// file name, the body as its prompt. A tool list becomes OpenCode's tools
// map: "*": false first, so tools the list does not grant (OpenCode's
// subagent, skill, question, worktree tools and any it adds later) are
// denied, then every mapped tool on or off. OpenCode 2.4.4 turns that
// into a deny-all rule before the per-tool rules (opencode debug agents,
// 2026-12-06). Since OpenCode governs edit and write with one permission,
// a list granting only one of them fails.
func translateOpenCodeAgent(data []byte, _ string) ([]byte, error) {
	a, err := readClaudeAgent(data, "opencode", "opencode")
	if err != nil {
		return nil, err
	}
	if err := a.checkKeys(); err != nil {
		return nil, err
	}
	f := openCodeAgentFile{Mode: "subagent"}
	if f.Description, err = a.description(); err != nil {
		return nil, err
	}
	grants, listed, err := a.grants()
	if err != nil {
		return nil, err
	}
	if listed {
		f.Tools = map[string]bool{"*": false} // yaml sorts "*" first
		for _, key := range openCodeTools {
			f.Tools[key] = false
		}
		for _, g := range grants {
			key, ok := openCodeTools[g]
			if !ok {
				return nil, fmt.Errorf("tool grant %q has no OpenCode equivalent; remove it or exclude the agent definition for opencode", g)
			}
			f.Tools[key] = true
		}
		if f.Tools["edit"] != f.Tools["write"] {
			return nil, errors.New("tools grant only one of Edit and Write, and OpenCode governs both with one permission; grant both or neither, or exclude the agent definition for opencode")
		}
	}
	out, err := yaml.Marshal(f)
	if err != nil {
		return nil, err
	}
	return []byte("---\n" + string(out) + "---\n" + a.body), nil
}
