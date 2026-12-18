package adapters

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
)

const freehandGuard = `---
description: Refuses rm -rf outside the project.
requires: [hook-lib]
freehand:
  pre_bash:
    - command: bash "{dir}/guard.sh"
      timeout_s: 10
  on_session_start:
    - command: bash "{dir}/guard.sh" session
---
`

func freehandFixture(t *testing.T) (plan.Config, string) {
	t.Helper()
	cfg, home := hookFixture(t, "runtimes:\n  freehand:\n    skills: [my-deploy]\n    hooks: [guard, hook-lib]\n"+
		"    instructions: instructions/AGENTS.md\n    settings: settings/freehand.json\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "my-deploy", "SKILL.md"), "---\nname: my-deploy\ndescription: d\n---\nGo.\n")
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "HOOK.md"), freehandGuard)
	write(t, filepath.Join(cfg.RepoRoot, "instructions", "AGENTS.md"), "# me\n")
	write(t, filepath.Join(cfg.RepoRoot, "settings", "freehand.json"), `{"theme": "dark"}`)
	return cfg, home
}

func TestFreehandPlansEverythingItTakes(t *testing.T) {
	cfg, home := freehandFixture(t)
	want := []string{
		"render|freehand|REPO/skills/my-deploy/SKILL.md|HOME/.freehand/skills/my-deploy/SKILL.md|managed",
		"render|freehand|REPO/hooks/guard/HOOK.md|HOME/.freehand/hooks/guard/HOOK.md|managed",
		"render|freehand|REPO/hooks/guard/guard.sh|HOME/.freehand/hooks/guard/guard.sh|managed",
		"render|freehand|REPO/hooks/hook-lib/HOOK.md|HOME/.freehand/hooks/hook-lib/HOOK.md|managed",
		"render|freehand|REPO/hooks/hook-lib/lib.sh|HOME/.freehand/hooks/hook-lib/lib.sh|managed",
		"render|freehand|REPO/hooks/hook-lib/timer.sh|HOME/.freehand/hooks/hook-lib/timer.sh|managed",
		"render|freehand|REPO/instructions/AGENTS.md|HOME/.freehand/AGENTS.md|managed",
		"merge|freehand|REPO/settings/freehand.json|HOME/.freehand/config.json|json",
		"merge|freehand|REPO|HOME/.freehand/config.json|json",
	}
	if got := planLines(t, FreehandPlan, cfg, home); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Settings and hooks share config.json with what Freehand writes there:
// its folder trust and a hook event dotcrate does not use survive an
// install and an uninstall.
func TestFreehandInstallKeepsWhatFreehandWrote(t *testing.T) {
	cfg, home := freehandFixture(t)
	config := filepath.Join(home, ".freehand", "config.json")
	const own = `"projects":{"/src":"trusted"}`
	write(t, config, `{"hooks":{"post_turn":["notify.sh"]},`+own+`}`)
	records, err := FreehandPlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.ApplyInstall(cfg, home, records); err != nil {
		t.Fatal(err)
	}
	guard := `bash \"` + filepath.ToSlash(filepath.Join(home, ".freehand", "hooks", "guard")) + `/guard.sh\"`
	want := `{"hooks":{"on_session_start":[{"command":"` + guard + ` session"}],"post_turn":["notify.sh"],` +
		`"pre_bash":[{"command":"` + guard + `","timeout_s":10}]},` + own + `,"theme":"dark"}`
	if got := canonicalJSON(t, readJSON(t, config)); got != want {
		t.Fatalf("installed:\n%s\nwant:\n%s", got, want)
	}
	if _, err := core.ApplyUninstall(cfg, home, records); err != nil {
		t.Fatal(err)
	}
	if got, want := canonicalJSON(t, readJSON(t, config)), `{"hooks":{"post_turn":["notify.sh"]},`+own+`}`; got != want {
		t.Fatalf("uninstalled:\n%s\nwant:\n%s", got, want)
	}
}

// matrix: block
func TestFreehandHooksRefusals(t *testing.T) {
	for name, c := range map[string]struct{ hook, want string }{
		"another runtime's event": {strings.Replace(freehandGuard, "  pre_bash:", "  PreToolUse:", 1), `unknown freehand event "PreToolUse"`},
		"no block":                {guardHook, "has no freehand: block"},
		"matcher":                 {strings.Replace(freehandGuard, "      timeout_s: 10", "      matcher: Bash", 1), "pre_bash takes handlers directly"},
		"http handler":            {strings.Replace(freehandGuard, "      timeout_s: 10", "      type: http", 1), `unknown freehand handler type "http"`},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, home := freehandFixture(t)
			write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "HOOK.md"), c.hook)
			if _, err := FreehandPlan(cfg, home); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to name %q", err, c.want)
			}
		})
	}
}

// Freehand shows the model the start of a long instruction file and the
// path of the rest, so dotcrate installs one of any length, unchanged.
func TestFreehandInstallsLongInstructions(t *testing.T) {
	cfg, home := freehandFixture(t)
	long := strings.Repeat("a", 40001)
	write(t, filepath.Join(cfg.RepoRoot, "instructions", "AGENTS.md"), long)
	records, err := FreehandPlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.ApplyInstall(cfg, home, records); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(home, ".freehand", "AGENTS.md")); err != nil || string(got) != long {
		t.Fatalf("installed %d bytes, %v; want %d", len(got), err, len(long))
	}
}
