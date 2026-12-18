package adapters

import (
	"errors"
	"path/filepath"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
)

func init() {
	registerRuntime("freehand", ".freehand", freehandDestinations, FreehandPlan)
	registerDiagnosis("freehand", "freehand")
	core.RegisterRenderer(freehandHooks.renderer, renderFreehandHooks)
	registerInstructions("freehand", nil)
}

var freehandEvents = []string{"on_session_start", "pre_bash", "post_bash", "post_turn"}

// freehandHooks is Freehand's hook format, from microsoft/FreeHand 0.1.5
// (src/freehand/hooks.py at f0e2395, read 2026-12-17). Every event lists
// its handlers directly, {command, timeout_s}, with no matcher and no
// type; Freehand runs commands only.
var freehandHooks = hookFormat{
	runtime:      "freehand",
	renderer:     "freehand-hooks",
	events:       freehandEvents,
	handlers:     []string{"command"},
	flat:         freehandEvents,
	typeOptional: true,
}

// renderFreehandHooks builds the hook registration for
// ~/.freehand/config.json. The hooks directory sits beside the
// destination, as FreehandPlan places it.
func renderFreehandHooks(cfg plan.Config, _, destination string) ([]byte, error) {
	frag, err := hookFragment(cfg, freehandHooks, filepath.Join(filepath.Dir(destination), "hooks"))
	if err == nil && frag == nil {
		err = errors.New("no selected hook has a freehand: block")
	}
	return frag, err
}

// FreehandPlan places skills into Freehand's user directory,
// ~/.freehand/skills/<installed name>/, and the instructions file as
// ~/.freehand/AGENTS.md. Both load in every folder; only a project's own
// need the folder to be trusted. Freehand gives the model only the first
// 40,000 characters of an instruction file, plus the path of the full
// file (context_block in session.py), so a longer one installs whole. Hook components install into
// ~/.freehand/hooks/<name>/ and register in ~/.freehand/config.json, the
// strict JSON file a settings fragment merges into too. Freehand also
// writes that file, one key at a time; projects (folder trust),
// web_projects and project_scripts hold this machine's paths, so a
// fragment may not own them. Credentials are in auth.json, which dotcrate
// never touches. Freehand has no agent definition files, so selecting
// agents fails the plan. Like the other adapters, this one plans for the
// default directory, not one $FREEHAND_HOME names. (microsoft/FreeHand
// 0.1.5, docs/config.md and src/freehand/session.py, read 2026-12-17.)
func FreehandPlan(cfg plan.Config, home string) ([]plan.Record, error) {
	return planTypes(cfg, "freehand", freehandDestinations(home))
}

func freehandDestinations(home string) destinations {
	dir := filepath.Join(home, ".freehand")
	return destinations{
		roots: map[components.Type]string{
			components.Skill: filepath.Join(dir, "skills"),
			components.Hook:  filepath.Join(dir, "hooks"),
		},
		hooks:        &freehandHooks,
		settings:     filepath.Join(dir, "config.json"),
		machineKeys:  []string{"projects", "web_projects", "project_scripts"},
		instructions: filepath.Join(dir, "AGENTS.md"),
		unsupported: []unsupportedFile{{LocationCommands, filepath.Join(dir, "commands"),
			"commands are not a component type"}},
	}
}
