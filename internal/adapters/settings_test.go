package adapters

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

func TestSettingsEmitsOneMergeRecordAfterComponents(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  claude:\n    skills: [my-deploy]\n    settings: settings/claude.json\n")
	want := []string{
		"render|claude|REPO/skills/my-deploy/SKILL.md|HOME/.claude/skills/my-deploy/SKILL.md|managed",
		"merge|claude|REPO/settings/claude.json|HOME/.claude/settings.json|json",
	}
	if got := normalized(t, cfg, home); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestSettingsRefusals(t *testing.T) {
	for name, c := range map[string]struct{ yml, want string }{
		"outside the config": {"runtimes:\n  claude:\n    settings: ../settings.json\n", "inside the config"},
		"absolute":           {"runtimes:\n  claude:\n    settings: /etc/settings.json\n", "inside the config"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, home := fixture(t, c.yml)
			_, err := ClaudePlan(cfg, home)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

// Pi, OpenCode, Antigravity and Freehand each merge a settings fragment into their
// own strict-JSON settings file, after their other records.
func TestSettingsForJSONRuntimes(t *testing.T) {
	for _, c := range []struct {
		runtime string
		fn      plan.PlannerFunc
		dest    string
	}{
		{"pi", PiPlan, "HOME/.pi/agent/settings.json"},
		{"opencode", OpenCodePlan, "HOME/.config/opencode/opencode.json"},
		{"antigravity", AntigravityPlan, "HOME/.gemini/antigravity-cli/settings.json"},
		{"freehand", FreehandPlan, "HOME/.freehand/config.json"},
	} {
		t.Run(c.runtime, func(t *testing.T) {
			cfg, home := fixture(t, "runtimes:\n  "+c.runtime+":\n    skills: [my-deploy]\n    settings: settings/s.json\n")
			write(t, filepath.Join(cfg.RepoRoot, "settings", "s.json"), `{"theme": "dark"}`)
			got := planLines(t, c.fn, cfg, home)
			want := "merge|" + c.runtime + "|REPO/settings/s.json|" + c.dest + "|json"
			if len(got) != 2 || got[1] != want {
				t.Fatalf("records:\n%s\nwant last:\n%s", strings.Join(got, "\n"), want)
			}
		})
	}
}

// A fragment that owns a key the runtime writes per machine fails the
// plan, naming the key.
// matrix: block
func TestSettingsRefuseMachineKeys(t *testing.T) {
	for _, c := range []struct {
		runtime, frag, key string
		fn                 plan.PlannerFunc
	}{
		{"pi", `{"lastChangelogVersion": "1.0"}`, "/lastChangelogVersion", PiPlan},
		{"antigravity", `{"trustedWorkspaces": ["/x"]}`, "/trustedWorkspaces", AntigravityPlan},
		{"antigravity", `{"gcp": {"project": "p"}}`, "/gcp/project", AntigravityPlan},
		{"freehand", `{"projects": {"/x": "trusted"}}`, "/projects", FreehandPlan},
		{"freehand", `{"web_projects": {"added": ["/x"]}}`, "/web_projects", FreehandPlan},
		{"freehand", `{"project_scripts": {"/x": [{"name": "t"}]}}`, "/project_scripts", FreehandPlan},
	} {
		cfg, home := fixture(t, "runtimes:\n  "+c.runtime+":\n    settings: settings/s.json\n")
		write(t, filepath.Join(cfg.RepoRoot, "settings", "s.json"), c.frag)
		if _, err := c.fn(cfg, home); err == nil || !strings.Contains(err.Error(), c.key) || !strings.Contains(err.Error(), "per machine") {
			t.Fatalf("%s %s: err = %v", c.runtime, c.key, err)
		}
	}
}

// Codex merges a TOML fragment into ~/.codex/config.toml, before its hook
// registration, and refuses one that owns a table Codex keeps per machine.
func TestCodexSettingsMergeIntoConfigTOML(t *testing.T) {
	cfg, home := fixture(t, "runtimes:\n  codex:\n    skills: [my-deploy]\n    settings: settings/codex.toml\n")
	write(t, filepath.Join(cfg.RepoRoot, "settings", "codex.toml"), "model = \"o3\"\n")
	got := planLines(t, CodexPlan, cfg, home)
	want := "merge|codex|REPO/settings/codex.toml|HOME/.codex/config.toml|toml"
	if len(got) != 2 || got[1] != want {
		t.Fatalf("records:\n%s\nwant last:\n%s", strings.Join(got, "\n"), want)
	}
	for _, frag := range []string{"[projects.\"/home/u\"]\ntrust_level = \"trusted\"\n", "[hooks.state.\"g:0\"]\nenabled = true\n", "[notice]\nhide_full_access_warning = true\n"} {
		write(t, filepath.Join(cfg.RepoRoot, "settings", "codex.toml"), frag)
		if _, err := CodexPlan(cfg, home); err == nil || !strings.Contains(err.Error(), "per machine") {
			t.Fatalf("fragment %q: err = %v", frag, err)
		}
	}
}
