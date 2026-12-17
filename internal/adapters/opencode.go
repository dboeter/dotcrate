package adapters

import (
	"path/filepath"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
)

func init() {
	registerRuntime("opencode", filepath.Join(".config", "opencode"), opencodeDestinations, OpenCodePlan)
	registerDiagnosis("opencode", "opencode")
	core.RegisterRenderer("opencode-agent", agentTranslation(translateOpenCodeAgent))
	registerInstructions("opencode", nil)
}

// OpenCodePlan places skills into OpenCode's global config dir,
// ~/.config/opencode/skills/<installed name>/, and the instructions file
// as ~/.config/opencode/AGENTS.md (opencode.ai/docs/skills and /config,
// per a 2026-11-15 survey of the docs; not checked against a running
// OpenCode). OpenCode also reads ~/.claude/skills and ~/.agents/skills,
// so a skill selected for claude too loads twice. A settings fragment
// merges into ~/.config/opencode/opencode.json, strict JSON (ADR 0016);
// OpenCode 2.4.4 also reads opencode.jsonc, after it, so a key the user
// sets there wins over dotcrate's (opencode.ai/docs/config, read 2026-12-06).
// Its hooks are JS/TS plugins, not a declarative file. An agent
// definition installs as ~/.config/opencode/agents/<installed name>.md,
// translated (agents_more.go).
func OpenCodePlan(cfg plan.Config, home string) ([]plan.Record, error) {
	return planTypes(cfg, "opencode", opencodeDestinations(home))
}

func opencodeDestinations(home string) destinations {
	dir := filepath.Join(home, ".config", "opencode")
	return destinations{
		roots: map[components.Type]string{
			components.Skill: filepath.Join(dir, "skills"),
			components.Agent: filepath.Join(dir, "agents"),
		},
		agentFile:      func(installed string) string { return installed + ".md" },
		agentRenderer:  "opencode-agent",
		agentTranslate: translateOpenCodeAgent,
		instructions:   filepath.Join(dir, "AGENTS.md"),
		settings:       filepath.Join(dir, "opencode.json"),
		unsupported: []unsupportedFile{{LocationSettings, filepath.Join(dir, "opencode.jsonc"),
			"JSONC is not merged (ADR 0016); DotCrate manages opencode.json only"}},
	}
}
