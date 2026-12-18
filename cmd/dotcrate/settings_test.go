package main

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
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

			if err := commands["install"](cfg, home); err != nil {
				t.Fatal(err)
			}
			want := map[string]any{"runtimeKey": "mine", "theme": "dark", "nested": map[string]any{"a": 1.0, "b": 2.0}}
			if got := decodeFile(t, dest); !reflect.DeepEqual(got, want) {
				t.Fatalf("installed %v", got)
			}
			if out := captureStdout(t, func() { _ = runStatus(cfg, home) }); out != "" {
				t.Fatalf("status after install:\n%s", out)
			}
			// the runtime edits an owned key: status names it
			write(t, dest, `{"runtimeKey": "mine2", "theme": "light", "nested": {"a": 1, "b": 2}}`)
			out := captureStdout(t, func() { _ = runStatus(cfg, home) })
			if !strings.Contains(out, core.StatusDrifted+"|"+runtime+"|"+dest+"#/theme") || strings.Contains(out, "runtimeKey") {
				t.Fatalf("status after edit:\n%s", out)
			}
			if err := commands["install"](cfg, home); err != nil {
				t.Fatal(err)
			}
			if err := commands["uninstall"](cfg, home); err != nil {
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

	var err error
	out := captureStdout(t, func() { err = dryRun(t)(cfg, home) })
	if err != nil || !strings.Contains(out, "merge|codex|"+frag+"|"+dest+"|toml") ||
		!strings.Contains(out, "  + /model_reasoning_effort = \"high\"") || !strings.Contains(out, "  + /tui/animations = false") {
		t.Fatalf("dry run err %v:\n%s", err, out)
	}
	if err := commands["install"](cfg, home); err != nil {
		t.Fatal(err)
	}
	installed := "# mine\nmodel = \"gpt-5\"\nmodel_reasoning_effort = \"high\"\n\n[projects.\"/home/u/code\"]\ntrust_level = \"trusted\"\n\n[tui]\ntheme = \"dark\"\nanimations = false\n\n[hooks.state.\"guard:0\"]\nenabled = true\ntrusted_hash = \"abc\"\n"
	if got := read(t, dest); got != installed {
		t.Fatalf("installed:\n%s\nwant:\n%s", got, installed)
	}
	if out := captureStdout(t, func() { _ = runStatus(cfg, home) }); out != "" {
		t.Fatalf("status after install:\n%s", out)
	}
	// Codex trusts another project and the user edits an owned key
	edited := strings.Replace(installed, "animations = false", "animations = true", 1) + "\n[projects.\"/home/u/other\"]\ntrust_level = \"trusted\"\n"
	write(t, dest, edited)
	out = captureStdout(t, func() { _ = runStatus(cfg, home) })
	if !strings.Contains(out, "DRIFTED|codex|"+dest+"#/tui/animations") || strings.Contains(out, "projects") {
		t.Fatalf("status after edit:\n%s", out)
	}
	// the fragment moves on: install updates only dotcrate's lines, and leaves
	// the dropped key the user edited (reported DRIFTED ... left in place)
	write(t, frag, "model_reasoning_effort = \"medium\"\n")
	out = captureStdout(t, func() { err = commands["install"](cfg, home) })
	if err != nil || !strings.Contains(out, "DRIFTED "+dest+"#/tui/animations left in place") {
		t.Fatalf("install err %v:\n%s", err, out)
	}
	if got := read(t, dest); !strings.Contains(got, "model_reasoning_effort = \"medium\"") || !strings.Contains(got, "animations = true") ||
		!strings.Contains(got, "[projects.\"/home/u/other\"]") || !strings.Contains(got, "trusted_hash = \"abc\"") {
		t.Fatalf("after update:\n%s", got)
	}
	if err := commands["uninstall"](cfg, home); err != nil {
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
	if err := commands["install"](cfg, home); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dest); got != "# Shared\n\n# Claude\n" {
		t.Fatalf("installed %q", got)
	}
	if out := captureStdout(t, func() { _ = runStatus(cfg, home) }); out != "" {
		t.Fatalf("status after install:\n%s", out)
	}
	write(t, filepath.Join(repo, "instructions", "shared.md"), "# Shared v2\n")
	if out := captureStdout(t, func() { _ = runStatus(cfg, home) }); !strings.Contains(out, "DRIFTED|claude|"+dest) {
		t.Fatalf("status after a source edit:\n%s", out)
	}
	if err := commands["install"](cfg, home); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dest); got != "# Shared v2\n\n# Claude\n" {
		t.Fatalf("reinstalled %q", got)
	}
	if err := commands["uninstall"](cfg, home); err != nil {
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
	if err := commands["install"](cfg, home); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dest); got != "# Codex\n" {
		t.Fatalf("installed %q", got)
	}
	if out := captureStdout(t, func() { _ = runStatus(cfg, home) }); out != "" {
		t.Fatalf("status after install:\n%s", out)
	}
	write(t, dest, "# Codex, edited\n")
	if out := captureStdout(t, func() { _ = runStatus(cfg, home) }); !strings.Contains(out, "DRIFTED|codex|"+dest) {
		t.Fatalf("status after an edit:\n%s", out)
	}
	out := captureStdout(t, func() {
		if err := commands["uninstall"](cfg, home); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "DRIFTED "+dest+" left in place (backed up)") || read(t, dest) != "# Codex, edited\n" {
		t.Fatalf("uninstall:\n%s", out)
	}
	write(t, dest, "# Codex\n")
	if err := commands["install"](cfg, home); err != nil {
		t.Fatal(err)
	}
	if err := commands["uninstall"](cfg, home); err != nil {
		t.Fatal(err)
	}
	if exists(dest) {
		t.Fatal("uninstall left an unedited AGENTS.md")
	}
}
