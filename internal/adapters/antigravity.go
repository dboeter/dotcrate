package adapters

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
)

// ~/.gemini alone also means Gemini CLI; agy keeps its own state in
// ~/.gemini/antigravity.
func init() {
	registerRuntime("antigravity", filepath.Join(".gemini", "antigravity"), antigravityDestinations, AntigravityPlan)
	registerDiagnosis("antigravity", "agy")
	core.RegisterRenderer("antigravity-rule", renderAntigravityRule)
	core.RegisterRenderer(agyHooks.renderer, renderAntigravityHooks)
	core.RegisterRenderer("antigravity-agent", agentTranslation(translateAntigravityAgent))
	registerInstructions("antigravity", agyRule)
}

// agyHooks is agy's hook format, from agy 1.5.12's built-in docs
// ("Lifecycle Hooks (hooks.json)", read 2026-11-19). Each top-level key
// of hooks.json names a hook; the tool events wrap handlers in matcher
// groups, the others list handlers directly; type defaults to command,
// the only handler type agy runs.
var agyHooks = hookFormat{
	runtime:      "antigravity",
	renderer:     "antigravity-hooks",
	events:       []string{"SessionStart", "PreToolUse", "PostToolUse", "PreInvocation", "PostInvocation", "Stop"},
	handlers:     []string{"command"},
	grouped:      true,
	flat:         []string{"SessionStart", "PreInvocation", "PostInvocation", "Stop"},
	typeOptional: true,
}

// renderAntigravityHooks builds the hook registration for
// ~/.gemini/config/hooks.json. The hooks directory sits beside it, as
// AntigravityPlan places it.
func renderAntigravityHooks(cfg plan.Config, _, destination string) ([]byte, error) {
	frag, err := hookFragment(cfg, agyHooks, filepath.Join(filepath.Dir(destination), "hooks"))
	if err == nil && frag == nil {
		err = errors.New("no selected hook has an antigravity: block")
	}
	return frag, err
}

// agyRuleLimit is agy's per-file rule cap. agy truncates a longer rule on
// a line boundary, so dotcrate refuses it instead (agy 1.5.12 built-in docs,
// "Workspace Rules", read 2026-11-19).
const agyRuleLimit = 24000

// AntigravityPlan places skills into the runtime's global customization
// root under home: ~/.gemini/config/skills/<installed name>/. agy also
// reads ~/.gemini/skills (shared with the deprecated Gemini CLI) and
// ~/.gemini/antigravity-cli/skills (CLI only); this root also serves
// the Antigravity app. The instructions file installs as the always-on
// rule ~/.gemini/config/rules/dotcrate.md, a file dotcrate owns whole, never
// the user's ~/.gemini/AGENTS.md. Hook components install into
// ~/.gemini/config/hooks/<name>/ and register in hooks.json, one named
// group per hook, so groups other tools wrote stay untouched. An agent
// definition installs as ~/.gemini/config/agents/<installed name>/agent.md,
// its frontmatter translated (antigravity_agents.go). A settings fragment
// merges into ~/.gemini/antigravity-cli/settings.json, strict JSON agy
// also writes (model, trustedWorkspaces, gcp; agy 1.5.20 built-in docs,
// "cli.md", read 2026-12-06); trustedWorkspaces and gcp are per machine,
// so a fragment may not own them. ~/.gemini/config/config.json is agy's
// own (mode 0600, permission grants) and is never merged into.
func AntigravityPlan(cfg plan.Config, home string) ([]plan.Record, error) {
	return planTypes(cfg, "antigravity", antigravityDestinations(home))
}

func antigravityDestinations(home string) destinations {
	root := filepath.Join(home, ".gemini", "config")
	return destinations{
		roots: map[components.Type]string{
			components.Skill: filepath.Join(root, "skills"),
			components.Agent: filepath.Join(root, "agents"),
			components.Hook:  filepath.Join(root, "hooks"),
		},
		agentFile:            func(installed string) string { return filepath.Join(installed, "agent.md") },
		agentRenderer:        "antigravity-agent",
		agentTranslate:       translateAntigravityAgent,
		hooks:                &agyHooks,
		hooksFile:            filepath.Join(root, "hooks.json"),
		instructions:         filepath.Join(root, "rules", "dotcrate.md"),
		instructionsRenderer: "antigravity-rule", instructionsTranslated: true, instructionsSupersede: true,
		settings:    filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"),
		machineKeys: []string{"trustedWorkspaces", "gcp"},
		unsupported: []unsupportedFile{{LocationInstructions, filepath.Join(home, ".gemini", "AGENTS.md"),
			"DotCrate installs instructions as the rule config/rules/dotcrate.md, never in this file"}},
	}
}

// agyAlwaysOn is the frontmatter that makes a rule always on.
const agyAlwaysOn = "---\ntrigger: always_on\n---\n\n"

// renderAntigravityRule makes the instruction file an always-on rule: agy
// reads a rules/ file's trigger from its frontmatter. A source whose
// frontmatter sets a trigger chose its own and passes through; one whose
// frontmatter lacks it gains trigger: always_on. A leading --- that does
// not open a YAML mapping (a horizontal rule) is not frontmatter.
func renderAntigravityRule(_ plan.Config, source, _ string) ([]byte, error) {
	data, err := os.ReadFile(source)
	if err != nil {
		return nil, err
	}
	return agyRule(data)
}

// agyRule finishes instruction text as an always-on rule within agy's
// limit; composed instruction files go through it too.
func agyRule(data []byte) ([]byte, error) {
	fm, err := components.ParseFrontmatter(data)
	switch {
	case err != nil || fm == nil:
		data = append([]byte(agyAlwaysOn), data...)
	case fm["trigger"] == nil:
		// after the opening ---, whose line ending ParseFrontmatter accepted
		open := len("---\n")
		if bytes.HasPrefix(data, []byte("---\r\n")) {
			open = len("---\r\n")
		}
		data = append(append(append([]byte{}, data[:open]...), "trigger: always_on\n"...), data[open:]...)
	}
	if len(data) > agyRuleLimit {
		return nil, fmt.Errorf("the rule is %d bytes; agy truncates a rule over %d bytes, so shorten it", len(data), agyRuleLimit)
	}
	return data, nil
}
