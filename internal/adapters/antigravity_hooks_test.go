package adapters

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
)

// agyGuard has a tool event, which agy wraps in matcher groups, and a
// session event, which takes handlers directly; the second handler leaves
// type out, which agy defaults to command.
const agyGuard = `---
description: Refuses rm -rf outside the project.
requires: [hook-lib]
antigravity:
  PreToolUse:
    - matcher: run_command
      hooks:
        - type: command
          command: bash "{dir}/guard.sh"
          timeout: 10
  PreInvocation:
    - command: bash "{dir}/guard.sh" session
---
`

func agyHookFixture(t *testing.T) (plan.Config, string) {
	t.Helper()
	cfg, home := hookFixture(t, "runtimes:\n  antigravity:\n    hooks: [guard, hook-lib]\n")
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "HOOK.md"), agyGuard)
	return cfg, home
}

func TestAntigravityHooksPlanFilesThenHooksJSON(t *testing.T) {
	cfg, home := agyHookFixture(t)
	want := []string{
		"render|antigravity|REPO/hooks/guard/HOOK.md|HOME/.gemini/config/hooks/guard/HOOK.md|managed",
		"render|antigravity|REPO/hooks/guard/guard.sh|HOME/.gemini/config/hooks/guard/guard.sh|managed",
		"render|antigravity|REPO/hooks/hook-lib/HOOK.md|HOME/.gemini/config/hooks/hook-lib/HOOK.md|managed",
		"render|antigravity|REPO/hooks/hook-lib/lib.sh|HOME/.gemini/config/hooks/hook-lib/lib.sh|managed",
		"render|antigravity|REPO/hooks/hook-lib/timer.sh|HOME/.gemini/config/hooks/hook-lib/timer.sh|managed",
		"merge|antigravity|REPO|HOME/.gemini/config/hooks.json|json",
	}
	if got := planLines(t, AntigravityPlan, cfg, home); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// matrix: block
func TestAntigravityHooksRefusals(t *testing.T) {
	cases := map[string]struct{ hook, want string }{
		"claude-only event": {strings.Replace(agyGuard, "  PreInvocation:", "  ConfigChange:", 1), "ConfigChange"},
		"no block":          {guardHook, "has no antigravity: block"},
		"wrapper under a session event": {strings.Replace(agyGuard, "    - command: bash \"{dir}/guard.sh\" session",
			"    - hooks:\n        - command: bash \"{dir}/guard.sh\"", 1), "PreInvocation takes handlers directly"},
		"bare handler under a tool event": {strings.Replace(agyGuard,
			"    - matcher: run_command\n      hooks:\n        - type: command\n          command: bash \"{dir}/guard.sh\"\n          timeout: 10",
			"    - type: command\n      command: bash \"{dir}/guard.sh\"", 1), "PreToolUse: an entry must hold a non-empty hooks list"},
		"http handler": {strings.Replace(agyGuard, "        - type: command", "        - type: http", 1), `unknown antigravity handler type "http"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			cfg, home := agyHookFixture(t)
			write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "HOOK.md"), c.hook)
			_, err := AntigravityPlan(cfg, home)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to name %q", err, c.want)
			}
		})
	}
}

// Each hook component is its own named group, so the groups other tools
// wrote stay as they are, through install and uninstall.
func TestAntigravityHooksInstallOneGroupPerHook(t *testing.T) {
	cfg, home := agyHookFixture(t)
	hooksJSON := filepath.Join(home, ".gemini", "config", "hooks.json")
	herdr := `{"PreInvocation":[{"command":"bash herdr.sh","timeout":10,"type":"command"}]}`
	write(t, hooksJSON, `{"herdr":`+herdr+`}`)
	records, err := AntigravityPlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.ApplyInstall(cfg, home, records); err != nil {
		t.Fatal(err)
	}
	doc := readJSON(t, hooksJSON)
	if got := canonicalJSON(t, doc["herdr"]); got != herdr {
		t.Fatalf("herdr group changed: %s", got)
	}
	dir := filepath.ToSlash(filepath.Join(home, ".gemini", "config", "hooks", "guard"))
	want := `{"PreInvocation":[{"command":"bash \"` + dir + `/guard.sh\" session"}],` +
		`"PreToolUse":[{"hooks":[{"command":"bash \"` + dir + `/guard.sh\"","timeout":10,"type":"command"}],"matcher":"run_command"}]}`
	if got := canonicalJSON(t, doc["guard"]); got != want {
		t.Fatalf("guard group:\n%s\nwant:\n%s", got, want)
	}
	if _, ok := doc["hooks"]; ok {
		t.Fatal("agy reads a top-level hooks key as a hook named hooks")
	}
	if _, err := core.ApplyUninstall(cfg, home, records); err != nil {
		t.Fatal(err)
	}
	doc = readJSON(t, hooksJSON)
	// core created the guard group, so the uninstall that empties it removes it
	if _, ok := doc["guard"]; ok {
		t.Fatalf("guard after uninstall = %s, want it gone", canonicalJSON(t, doc["guard"]))
	}
	if got := canonicalJSON(t, doc["herdr"]); got != herdr {
		t.Fatalf("herdr group changed by uninstall: %s", got)
	}
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func canonicalJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
