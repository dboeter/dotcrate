package main

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

func decodeFile(t *testing.T, path string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(read(t, path)), &doc); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return doc
}

// Each runtime's settings: plans, installs, reports drift and uninstalls
// through the CLI, and the keys the runtime wrote survive every step.
func TestSettingsRoundTripPerRuntime(t *testing.T) {
	for runtime, dest := range map[string]string{
		"pi":          filepath.Join(".pi", "agent", "settings.json"),
		"opencode":    filepath.Join(".config", "opencode", "opencode.json"),
		"antigravity": filepath.Join(".gemini", "antigravity-cli", "settings.json"),
		"freehand":    filepath.Join(".freehand", "config.json"),
	} {
		t.Run(runtime, func(t *testing.T) {
			home := t.TempDir()
			repo := filepath.Join(home, "repo")
			cfg := plan.Config{RepoRoot: repo}
			dest := filepath.Join(home, dest)
			write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  "+runtime+":\n    settings: settings/s.json\n")
			write(t, filepath.Join(repo, "settings", "s.json"), `{"theme": "dark", "nested": {"a": 1}}`)
			write(t, dest, `{"runtimeKey": "mine", "nested": {"b": 2}}`)

			if _, err := do(cfg, home, "install"); err != nil {
				t.Fatal(err)
			}
			want := map[string]any{"runtimeKey": "mine", "theme": "dark", "nested": map[string]any{"a": 1.0, "b": 2.0}}
			if got := decodeFile(t, dest); !reflect.DeepEqual(got, want) {
				t.Fatalf("installed %v", got)
			}
			mustDo(t, cfg, home, "status", "--strict")
			// the runtime edits an owned key: status names it, and no other
			write(t, dest, `{"runtimeKey": "mine2", "theme": "light", "nested": {"a": 1, "b": 2}}`)
			mustSay(t, "status after edit", mustDo(t, cfg, home, "status"), "! 1 setting needs attention\n\n  ~ "+filepath.Base(dest)+"   "+runtime+"   theme, edited there, install replaces your edit\n\n→ dotcrate install\n")
			if _, err := do(cfg, home, "install"); err != nil {
				t.Fatal(err)
			}
			if _, err := do(cfg, home, "uninstall"); err != nil {
				t.Fatal(err)
			}
			want = map[string]any{"runtimeKey": "mine2", "nested": map[string]any{"b": 2.0}}
			if got := decodeFile(t, dest); !reflect.DeepEqual(got, want) {
				t.Fatalf("after uninstall %v", got)
			}
		})
	}
}

// Codex settings: plans, installs, diffs in the dry run, reports drift
// and uninstalls through the CLI, and config.toml keeps its comments,
// project trust and hook approvals byte for byte.
func TestCodexSettingsRoundTripKeepsMachineTables(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	cfg := plan.Config{RepoRoot: repo}
	dest := filepath.Join(home, ".codex", "config.toml")
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  codex:\n    settings: settings/codex.toml\n")
	frag := filepath.Join(repo, "settings", "codex.toml")
	write(t, frag, "model_reasoning_effort = \"high\"\n\n[tui]\nanimations = false\n")
	machine := "# mine\nmodel = \"gpt-5\"\n\n[projects.\"/home/u/code\"]\ntrust_level = \"trusted\"\n\n[tui]\ntheme = \"dark\"\n\n[hooks.state.\"guard:0\"]\nenabled = true\ntrusted_hash = \"abc\"\n"
	write(t, dest, machine)

	mustSay(t, "dry run", mustDo(t, cfg, home, "install", "--dry-run"), `2 settings would change

  + config.toml   codex   model_reasoning_effort: "high"
  + config.toml   codex   tui.animations: false

→ dotcrate install
`)
	if _, err := do(cfg, home, "install"); err != nil {
		t.Fatal(err)
	}
	installed := "# mine\nmodel = \"gpt-5\"\nmodel_reasoning_effort = \"high\"\n\n[projects.\"/home/u/code\"]\ntrust_level = \"trusted\"\n\n[tui]\ntheme = \"dark\"\nanimations = false\n\n[hooks.state.\"guard:0\"]\nenabled = true\ntrusted_hash = \"abc\"\n"
	if got := read(t, dest); got != installed {
		t.Fatalf("installed:\n%s\nwant:\n%s", got, installed)
	}
	mustDo(t, cfg, home, "status", "--strict")
	// Codex trusts another project and the user edits an owned key
	edited := strings.Replace(installed, "animations = false", "animations = true", 1) + "\n[projects.\"/home/u/other\"]\ntrust_level = \"trusted\"\n"
	write(t, dest, edited)
	mustSay(t, "status after edit", mustDo(t, cfg, home, "status"), "! 1 setting needs attention\n\n  ~ config.toml   codex   tui.animations, edited there, install replaces your edit\n\n→ dotcrate install\n")
	// the fragment moves on: install updates only dotcrate's lines, and leaves
	// the dropped key the user edited, and says so
	write(t, frag, "model_reasoning_effort = \"medium\"\n")
	mustSay(t, "install", mustDo(t, cfg, home, "install"), `✓ Installed, 1 setting changed

  ~ config.toml   codex   model_reasoning_effort: "high" → "medium"
  ! config.toml   codex   tui.animations: true, left there, you edited it
`)
	if got := read(t, dest); !strings.Contains(got, "model_reasoning_effort = \"medium\"") || !strings.Contains(got, "animations = true") ||
		!strings.Contains(got, "[projects.\"/home/u/other\"]") || !strings.Contains(got, "trusted_hash = \"abc\"") {
		t.Fatalf("after update:\n%s", got)
	}
	if _, err := do(cfg, home, "uninstall"); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(machine, "theme = \"dark\"\n", "theme = \"dark\"\nanimations = true\n", 1) + "\n[projects.\"/home/u/other\"]\ntrust_level = \"trusted\"\n"
	if got := read(t, dest); got != want {
		t.Fatalf("after uninstall:\n%q\nwant:\n%q", got, want)
	}
}

// Composed instructions install as one file, read OK, show a source edit
// as drift until the next install, and uninstall removes the file.
func TestComposedInstructionsRoundTrip(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	cfg := plan.Config{RepoRoot: repo}
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    instructions:\n      - instructions/shared.md\n      - instructions/claude.md\n")
	write(t, filepath.Join(repo, "instructions", "shared.md"), "# Shared\n")
	write(t, filepath.Join(repo, "instructions", "claude.md"), "# Claude\n")
	dest := filepath.Join(home, ".claude", "CLAUDE.md")
	if _, err := do(cfg, home, "install"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dest); got != "# Shared\n\n# Claude\n" {
		t.Fatalf("installed %q", got)
	}
	mustDo(t, cfg, home, "status", "--strict")
	write(t, filepath.Join(repo, "instructions", "shared.md"), "# Shared v2\n")
	mustHave(t, "status after a source edit", mustDo(t, cfg, home, "status"), "  ~ CLAUDE.md   claude   out of date\n")
	if _, err := do(cfg, home, "install"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dest); got != "# Shared v2\n\n# Claude\n" {
		t.Fatalf("reinstalled %q", got)
	}
	if _, err := do(cfg, home, "uninstall"); err != nil {
		t.Fatal(err)
	}
	if exists(dest) {
		t.Fatal("uninstall left the composed file")
	}
}

// Codex instructions install as ~/.codex/AGENTS.md, report a local edit
// as drift, and uninstall backs the edited file up and leaves it.
func TestCodexInstructionsRoundTrip(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	cfg := plan.Config{RepoRoot: repo}
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  codex:\n    instructions: instructions/codex.md\n")
	write(t, filepath.Join(repo, "instructions", "codex.md"), "# Codex\n")
	dest := filepath.Join(home, ".codex", "AGENTS.md")
	if _, err := do(cfg, home, "install"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dest); got != "# Codex\n" {
		t.Fatalf("installed %q", got)
	}
	mustDo(t, cfg, home, "status", "--strict")
	write(t, dest, "# Codex, edited\n")
	mustHave(t, "status after an edit", mustDo(t, cfg, home, "status"), "  ~ AGENTS.md   codex   edited there, install replaces your edit\n")
	mustHave(t, "uninstall", mustDo(t, cfg, home, "uninstall"), "  ! AGENTS.md   codex   left there, you edited it\n")
	if read(t, dest) != "# Codex, edited\n" {
		t.Fatal("uninstall changed the edited file")
	}
	write(t, dest, "# Codex\n")
	if _, err := do(cfg, home, "install"); err != nil {
		t.Fatal(err)
	}
	if _, err := do(cfg, home, "uninstall"); err != nil {
		t.Fatal(err)
	}
	if exists(dest) {
		t.Fatal("uninstall left an unedited AGENTS.md")
	}
}
