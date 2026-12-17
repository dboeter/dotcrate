package adapters

import (
	"errors"
	"path/filepath"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
)

func init() {
	registerRuntime("claude", ".claude", claudeDestinations, ClaudePlan)
	registerDiagnosis("claude", "claude")
	core.RegisterRenderer(claudeHooks.renderer, renderClaudeHooks)
	registerInstructions("claude", nil)
}

// claudeHooks is Claude Code's hook format, from its hooks reference
// (code.claude.com/docs/en/hooks, read 2026-11-14). A new event needs a
// dotcrate release before a hook can use it.
var claudeHooks = hookFormat{
	runtime:  "claude",
	renderer: "claude-hooks",
	events: []string{
		"SessionStart", "Setup", "UserPromptSubmit", "UserPromptExpansion", "PreToolUse",
		"PermissionRequest", "PermissionDenied", "PostToolUse", "PostToolUseFailure", "PostToolBatch",
		"Notification", "MessageDisplay", "SubagentStart", "SubagentStop", "TaskCreated",
		"TaskCompleted", "Stop", "StopFailure", "TeammateIdle", "InstructionsLoaded", "ConfigChange",
		"CwdChanged", "DirectoryAdded", "FileChanged", "WorktreeCreate", "WorktreeRemove",
		"PreCompact", "PostCompact", "PreModelSwitch", "PostModelSwitch", "Elicitation",
		"ElicitationResult", "SessionEnd",
	},
	handlers: []string{"command", "http", "mcp_tool", "prompt", "agent"},
}

// renderClaudeHooks builds the hook registration for ~/.claude/settings.json.
// The hooks directory sits beside the destination, as ClaudePlan places it.
func renderClaudeHooks(cfg plan.Config, _, destination string) ([]byte, error) {
	frag, err := hookFragment(cfg, claudeHooks, filepath.Join(filepath.Dir(destination), "hooks"))
	if err == nil && frag == nil {
		err = errors.New("no selected hook has a claude: block")
	}
	return frag, err
}

// ClaudePlan places skills into the runtime's native skills dir under
// home, ~/.claude/skills/<installed name>/, and agent definitions into
// its agents dir, ~/.claude/agents/<installed name>.md. A settings
// fragment merges into ~/.claude/settings.json, and an instructions
// file installs as ~/.claude/CLAUDE.md. Hook components install into
// ~/.claude/hooks/<name>/ and register in the settings file.
func ClaudePlan(cfg plan.Config, home string) ([]plan.Record, error) {
	return planTypes(cfg, "claude", claudeDestinations(home))
}

func claudeDestinations(home string) destinations {
	return destinations{
		roots: map[components.Type]string{
			components.Skill: filepath.Join(home, ".claude", "skills"),
			components.Agent: filepath.Join(home, ".claude", "agents"),
			components.Hook:  filepath.Join(home, ".claude", "hooks"),
		},
		hooks:        &claudeHooks,
		settings:     filepath.Join(home, ".claude", "settings.json"),
		instructions: filepath.Join(home, ".claude", "CLAUDE.md"),
		unsupported: []unsupportedFile{{LocationCommands, filepath.Join(home, ".claude", "commands"),
			"commands are not a component type"}},
	}
}
