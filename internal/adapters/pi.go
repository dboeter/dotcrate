package adapters

import (
	"path/filepath"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/plan"
)

func init() {
	registerRuntime("pi", filepath.Join(".pi", "agent"), piDestinations, PiPlan)
	registerDiagnosis("pi", "pi")
	registerInstructions("pi", nil)
}

// PiPlan places skills into Pi's user agent dir, ~/.pi/agent/skills/
// <installed name>/, and the instructions file as ~/.pi/agent/AGENTS.md
// (pi.dev/docs/latest/configuration, per a 2026-11-15 survey of the docs;
// not checked against a running Pi). A settings fragment merges into
// ~/.pi/agent/settings.json, strict JSON that Pi also writes, merging
// only the fields it changed (pi 1.4.0, settings-manager.js, read
// 2026-12-06); lastChangelogVersion is Pi's bookkeeping, so a fragment
// may not own it. Pi has extensions, not a declarative hook file or agent
// definition files, so selecting either fails the plan.
func PiPlan(cfg plan.Config, home string) ([]plan.Record, error) {
	return planTypes(cfg, "pi", piDestinations(home))
}

func piDestinations(home string) destinations {
	agentDir := filepath.Join(home, ".pi", "agent")
	return destinations{
		roots:        map[components.Type]string{components.Skill: filepath.Join(agentDir, "skills")},
		instructions: filepath.Join(agentDir, "AGENTS.md"),
		settings:     filepath.Join(agentDir, "settings.json"),
		machineKeys:  []string{"lastChangelogVersion"},
	}
}
