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

// codexGuard has a block for each of Claude Code and Codex.
const codexGuard = `---
description: Refuses rm -rf outside the project.
requires: [hook-lib]
claude:
  PreToolUse:
    - matcher: Bash
      hooks:
        - type: command
          command: bash "{dir}/guard.sh"
codex:
  PreToolUse:
    - matcher: "^Bash$"
      hooks:
        - type: command
          command: bash "{dir}/guard.sh"
          timeout: 10
---
`

func codexFixture(t *testing.T, installYML string) (plan.Config, string) {
	t.Helper()
	cfg, home := hookFixture(t, installYML)
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "HOOK.md"), codexGuard)
	return cfg, home
}

func TestCodexHooksPlanFilesThenHooksJSON(t *testing.T) {
	cfg, home := codexFixture(t, "runtimes:\n  codex:\n    hooks: [guard, hook-lib]\n")
	want := []string{
		"render|codex|REPO/hooks/guard/HOOK.md|HOME/.codex/hooks/guard/HOOK.md|managed",
		"render|codex|REPO/hooks/guard/guard.sh|HOME/.codex/hooks/guard/guard.sh|managed",
		"render|codex|REPO/hooks/hook-lib/HOOK.md|HOME/.codex/hooks/hook-lib/HOOK.md|managed",
		"render|codex|REPO/hooks/hook-lib/lib.sh|HOME/.codex/hooks/hook-lib/lib.sh|managed",
		"render|codex|REPO/hooks/hook-lib/timer.sh|HOME/.codex/hooks/hook-lib/timer.sh|managed",
		"merge|codex|REPO|HOME/.codex/hooks.json|json",
	}
	records, err := CodexPlan(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range records {
		line := strings.ReplaceAll(r.Line(), cfg.RepoRoot, "REPO")
		got = append(got, filepath.ToSlash(strings.ReplaceAll(line, home, "HOME")))
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if last := records[len(records)-1]; last.Renderer != "codex-hooks" {
		t.Fatalf("registration renderer = %q", last.Renderer)
	}
}

func TestCodexHooksRefusals(t *testing.T) {
	cases := map[string]struct{ hook, want string }{
		// ConfigChange is a Claude Code event, not a Codex one
		"claude-only event": {strings.Replace(codexGuard, "codex:\n  PreToolUse:", "codex:\n  ConfigChange:", 1), "ConfigChange"},
		"no codex block":    {guardHook, "has no codex: block"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			cfg, home := codexFixture(t, "runtimes:\n  codex:\n    hooks: [guard, hook-lib]\n")
			write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "HOOK.md"), c.hook)
			_, err := CodexPlan(cfg, home)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to name %q", err, c.want)
			}
		})
	}
}

func TestCodexHooksInstallKeepsOtherKeysAndNotesApproval(t *testing.T) {
	cfg, home := codexFixture(t, "runtimes:\n  codex:\n    hooks: [guard, hook-lib]\n")
	hooksJSON := filepath.Join(home, ".codex", "hooks.json")
	write(t, hooksJSON, `{"description":"mine","hooks":{"Stop":[{"hooks":[{"type":"command","command":"true"}]}]}}`)

	apply := func() []string {
		t.Helper()
		notes := InstallNotes(home)
		records, err := CodexPlan(cfg, home)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := core.ApplyInstall(cfg, home, records); err != nil {
			t.Fatal(err)
		}
		return notes()
	}
	got := apply()
	if len(got) != 1 || !strings.Contains(got[0], hooksJSON) || !strings.Contains(got[0], "/hooks") {
		t.Fatalf("notes after first install = %q, want one naming %s and /hooks", got, hooksJSON)
	}
	data, err := os.ReadFile(hooksJSON)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Description string                      `json:"description"`
		Hooks       map[string][]map[string]any `json:"hooks"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Description != "mine" || len(doc.Hooks["Stop"]) != 1 {
		t.Fatalf("unowned keys changed: %s", data)
	}
	cmd := doc.Hooks["PreToolUse"][0]["hooks"].([]any)[0].(map[string]any)["command"]
	wantCmd := `bash "` + filepath.ToSlash(filepath.Join(home, ".codex", "hooks", "guard")) + `/guard.sh"`
	if cmd != wantCmd {
		t.Fatalf("command = %v, want %s", cmd, wantCmd)
	}
	if got := apply(); len(got) != 0 {
		t.Fatalf("notes after unchanged reinstall = %q, want none", got)
	}
}
