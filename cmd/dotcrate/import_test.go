package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
)

func TestParseImport(t *testing.T) {
	for _, c := range []struct {
		args string
		want importArgs
		err  string
	}{
		{"", importArgs{}, ""},
		{"skills/tidy", importArgs{typ: "skills", name: "tidy"}, ""},
		{"--from claude agents/a --apply 12", importArgs{typ: "agents", name: "a", from: "claude", apply: "12"}, ""},
		{"tidy", importArgs{}, "is not skills/<name>"},
		{"skills/", importArgs{}, "is not skills/<name>"},
		{"settings/x", importArgs{}, "is not skills/<name>"},
		{"skills/a skills/b", importArgs{}, "one at a time"},
		{"--from claude", importArgs{}, "need a component"},
		{"--apply 12", importArgs{}, "need a component"},
		{"skills/a --apply=", importArgs{}, "--apply needs a value"},
		{"skills/a --all", importArgs{}, "not defined"},
	} {
		got, err := parseImport(strings.Fields(c.args))
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%q: %v, want %q", c.args, err, c.err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%q = %+v, %v", c.args, got, err)
		}
	}
}

// importHome has one skill of the user for claude, which install.yml
// selects for claude and codex.
func importHome(t *testing.T) (cfg plan.Config, home string) {
	t.Helper()
	t.Setenv("PATH", t.TempDir()) // no git, no vendir
	home = t.TempDir()
	cfg = plan.Config{RepoRoot: filepath.Join(home, "config")}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n  codex:\n    skills: all\n")
	write(t, filepath.Join(home, ".claude", "skills", "tidy", "SKILL.md"), "---\nname: tidy\ndescription: Tidy a page.\n---\n")
	write(t, filepath.Join(home, ".claude", "skills", "tidy", "ref", "form.md"), "SECRET-LOOKING text\n")
	return cfg, home
}

func importOutput(t *testing.T, cfg plan.Config, home, args string) (string, error) {
	t.Helper()
	a, err := parseImport(strings.Fields(args))
	if err != nil {
		t.Fatal(err)
	}
	return stdoutOf(t, func() error { return importCommand(a)(cfg, home) })
}

var applyLine = regexp.MustCompile(`(?m)^Import exactly this with: dotcrate (import .*--apply [0-9a-f]{16})$`)

// The listing and the preview of one item write nothing, and the preview
// names the files, the paths that install takes, what stays, the way back
// and the one command that goes on.
func TestImportListsAndPreviewsWithoutWriting(t *testing.T) {
	cfg, home := importHome(t)
	out, err := importOutput(t, cfg, home, "")
	if err != nil || !strings.Contains(out, "skills/tidy\n  claude      content 1") {
		t.Errorf("listing = %v\n%s", err, out)
	}
	out, err = importOutput(t, cfg, home, "skills/tidy")
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(home, ".claude", "skills", "tidy")
	dest := filepath.Join(cfg.RepoRoot, "skills", "tidy")
	for _, want := range []string{
		"PREVIEW: import skills/tidy from claude. Nothing has been written.",
		"copy " + filepath.Join(source, "SKILL.md") + " -> " + filepath.Join(dest, "SKILL.md"),
		"copy " + filepath.Join(source, "ref", "form.md") + " -> " + filepath.Join(dest, "ref", "form.md"),
		source + ": taken over",
		filepath.Join(home, ".codex", "skills", "tidy") + ": created",
		"antigravity, freehand, opencode, pi: install.yml does not select it there",
		"before an install: delete " + dest,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the preview lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "SECRET-LOOKING") {
		t.Errorf("the preview prints file content:\n%s", out)
	}
	if !applyLine.MatchString(out) {
		t.Errorf("the preview does not end in the command that applies it:\n%s", out)
	}
	for _, p := range []string{filepath.Join(cfg.RepoRoot, "skills"), filepath.Join(home, ".codex"), filepath.Join(home, ".dotcrate", "state.json")} {
		if exists(p) {
			t.Errorf("a preview created %s", p)
		}
	}
}

// The command a preview prints imports, and install and uninstall then
// work as with any own component. A change after the preview stops it.
func TestImportAppliesThePreviewItPrinted(t *testing.T) {
	cfg, home := importHome(t)
	source := filepath.Join(home, ".claude", "skills", "tidy")
	dest := filepath.Join(cfg.RepoRoot, "skills", "tidy")
	command := func() string {
		out, err := importOutput(t, cfg, home, "skills/tidy")
		m := applyLine.FindStringSubmatch(out)
		if err != nil || m == nil {
			t.Fatalf("preview = %v\n%s", err, out)
		}
		return strings.TrimPrefix(m[1], "import ")
	}

	stale := command()
	write(t, filepath.Join(source, "ref", "form.md"), "another text\n")
	if _, err := importOutput(t, cfg, home, stale); err == nil || !strings.Contains(err.Error(), "Run dotcrate import skills/tidy --from claude again") {
		t.Errorf("a stale preview: %v", err)
	}
	if exists(dest) {
		t.Fatal("a stale preview was imported")
	}

	apply := command()
	out, err := importOutput(t, cfg, home, apply)
	if err != nil || !strings.Contains(out, "imported skills/tidy: copied 2 files to "+dest) || !strings.Contains(out, "nothing was installed") {
		t.Fatalf("import = %v\n%s", err, out)
	}
	if exists(filepath.Join(home, ".codex")) {
		t.Error("the import installed")
	}
	if out, err = importOutput(t, cfg, home, apply); err != nil || !strings.Contains(out, "already has skills/tidy") {
		t.Errorf("a repeated import = %v\n%s", err, out)
	}
	if err := runInstall(cfg, home); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(home, ".codex", "skills", "tidy", "ref", "form.md")) != "another text\n" {
		t.Error("install did not place the import")
	}
	if err := runUninstall(cfg, home); err != nil {
		t.Fatal(err)
	}
	if exists(source) || !exists(dest) {
		t.Error("uninstall must remove what install took over and keep the config's copy")
	}
}

// An import that brings a check error says so and fails, since the next
// install would refuse.
func TestImportFailsOnACheckError(t *testing.T) {
	cfg, home := importHome(t)
	write(t, filepath.Join(home, ".claude", "skills", "tidy", "SKILL.md"), "no frontmatter\n")
	out, err := importOutput(t, cfg, home, "skills/tidy")
	m := applyLine.FindStringSubmatch(out)
	if err != nil || m == nil {
		t.Fatalf("preview = %v\n%s", err, out)
	}
	out, err = importOutput(t, cfg, home, strings.TrimPrefix(m[1], "import "))
	if err == nil || !strings.Contains(err.Error(), "new error(s)") || !strings.Contains(out, "error|structural|") || !strings.Contains(out, "to undo: delete") {
		t.Errorf("import = %v\n%s", err, out)
	}
}

// A name with a line break cannot add a line of its own to an error.
func TestImportErrorStaysOnOneLine(t *testing.T) {
	cfg, home := importHome(t)
	err := importCommand(importArgs{typ: "skills", name: "x\nimported skills/x"})(cfg, home)
	if err == nil || strings.Contains(errorLine(err), "\n") || !strings.Contains(errorLine(err), "imported skills/x") {
		t.Errorf("err = %q", errorLine(err))
	}
}

// The preview prints what install deletes as deleted, what it takes from
// another tool as replaced, and what stops it, and never a hook command.
func TestImportPreviewPrintsTheForecast(t *testing.T) {
	cfg, home := importHome(t)
	if err := runInstall(cfg, home); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(home, ".codex", "skills", "gone")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "gone", "SKILL.md"), "---\nname: gone\ndescription: d\n---\n")
	if err := runInstall(cfg, home); err != nil || !exists(gone) {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(cfg.RepoRoot, "skills", "gone")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    hooks: all\n  pi:\n    skills: all\n")
	write(t, filepath.Join(home, ".pi", "agent", "skills", "gone", "SKILL.md"), "---\nname: gone\ndescription: d\n---\n")
	out, err := importOutput(t, cfg, home, "skills/gone --from pi")
	if err != nil || !strings.Contains(out, gone+": DELETED (") || !strings.Contains(out, "DELETED, an earlier install placed it: SKILL.md") {
		t.Errorf("preview = %v\n%s", err, out)
	}
	if _, stays, _ := strings.Cut(out, "What stays as it is:"); strings.Contains(stays, gone) {
		t.Errorf("a path that install deletes is listed as staying:\n%s", out)
	}

	hook := filepath.Join(home, ".claude", "hooks", "guard")
	write(t, filepath.Join(hook, "HOOK.md"), "---\ndescription: d\nclaude:\n  Stop:\n    - hooks:\n        - type: command\n          command: bash \"{dir}/g.sh\"\n---\n")
	write(t, filepath.Join(hook, "g.sh"), "exit 0\n")
	settings := filepath.Join(home, ".claude", "settings.json")
	write(t, settings, `{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "tool --token SECRET-VALUE"}]}]}}`)
	out, err = importOutput(t, cfg, home, "hooks/guard")
	if err != nil || !strings.Contains(out, settings+": changed") || !strings.Contains(out, "/hooks/Stop REPLACES what the user or another tool registered there") || strings.Contains(out, "SECRET-VALUE") {
		t.Errorf("preview = %v\n%s", err, out)
	}
	write(t, settings, "{SECRET-VALUE")
	out, err = importOutput(t, cfg, home, "hooks/guard")
	if err != nil || !strings.Contains(out, "INSTALL REFUSES TO RUN") || !strings.Contains(out, "not valid JSON") || strings.Contains(out, "SECRET-VALUE") {
		t.Errorf("preview = %v\n%s", err, out)
	}
}

// Install replaces a link that leads to nothing, with nothing to back up,
// so the preview must say where it led.
// matrix: proceed
func TestImportPreviewNamesALinkToNothing(t *testing.T) {
	cfg, home := importHome(t)
	gone, at := filepath.Join(home, "gone.md"), filepath.Join(home, ".codex", "skills", "tidy", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(gone, at); err != nil {
		t.Fatal(err)
	}
	out, err := importOutput(t, cfg, home, "skills/tidy --from claude")
	if err != nil || !strings.Contains(out, "NO BACKUP   "+at+" is a link to "+gone+",") || strings.Contains(out, "added: SKILL.md") {
		t.Errorf("preview = %v\n%s", err, out)
	}
}

// A hook that is registered by hand exactly as planned changes hands
// without a write. The preview and the dry run both say so, and that an
// uninstall then removes it, without printing the command.
// matrix: proceed
func TestAdoptedRegistrationIsNamed(t *testing.T) {
	cfg, home := importHome(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    hooks: all\n")
	hook := filepath.Join(home, ".claude", "hooks", "guard")
	write(t, filepath.Join(hook, "HOOK.md"), "---\ndescription: d\nclaude:\n  Stop:\n    - hooks:\n        - type: command\n          command: echo SECRET-VALUE\n---\n")
	settings := filepath.Join(home, ".claude", "settings.json")
	write(t, settings, `{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "echo SECRET-VALUE"}]}]}}`)
	out, err := importOutput(t, cfg, home, "hooks/guard")
	if err != nil || !strings.Contains(out, settings+": taken over (") || !strings.Contains(out, "/hooks/Stop keeps its value, which equals the planned one, and becomes DotCrate's: a later dotcrate uninstall removes it") || strings.Contains(out, "SECRET-VALUE") {
		t.Errorf("preview = %v\n%s", err, out)
	}
	m := applyLine.FindStringSubmatch(out)
	if m == nil {
		t.Fatal("no command to apply it")
	}
	if _, err := importOutput(t, cfg, home, strings.TrimPrefix(m[1], "import ")); err != nil {
		t.Fatal(err)
	}
	for _, verbose := range []bool{false, true} {
		out, err = stdoutOf(t, func() error { return dryRunCommand(verbose)(cfg, home) })
		if err != nil || !strings.Contains(out, "settings "+settings+"\n  = /hooks/Stop taken over as it is") ||
			!strings.Contains(out, "uninstall then removes them)\n  = "+filepath.Join(hook, "HOOK.md")+"\n") || strings.Contains(out, "  = "+core.StateDir(home)) {
			t.Errorf("dry run, verbose %v = %v\n%s", verbose, err, out)
		}
	}
	if err := runInstall(cfg, home); err != nil {
		t.Fatal(err)
	}
	if out, err = stdoutOf(t, func() error { return dryRunCommand(false)(cfg, home) }); err != nil || strings.Contains(out, "  = ") {
		t.Errorf("after the install nothing changes hands: %v\n%s", err, out)
	}
	if err := runUninstall(cfg, home); err != nil || strings.Contains(read(t, settings), "SECRET-VALUE") {
		t.Errorf("uninstall = %v, settings = %s", err, read(t, settings))
	}
}

// What the next install creates in any case is one line with a number, since
// a new config waits with thousands of files. What it changes or deletes is
// still named.
func TestImportPreviewCountsWhatWaitsAnyway(t *testing.T) {
	cfg, home := npxHome(t, nil)
	write(t, filepath.Join(home, ".claude", "skills", "tidy", "SKILL.md"), skillText("tidy"))
	write(t, filepath.Join(home, ".claude", "skills", "old", "SKILL.md"), "another text\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "old", "SKILL.md"), skillText("old"))
	write(t, filepath.Join(cfg.RepoRoot, "skills", "other", "SKILL.md"), skillText("other"))
	out, err := importOutput(t, cfg, home, "skills/tidy")
	if err != nil {
		t.Fatal(err)
	}
	// other in both runtimes, old in Codex
	if want := "  also        3 files created, also without this import: dotcrate install --dry-run lists them\n"; !strings.Contains(out, want) {
		t.Errorf("the preview lacks %q:\n%s", want, out)
	}
	if p := filepath.Join("skills", "other", "SKILL.md"); strings.Contains(out, p) {
		t.Errorf("the preview still names %s:\n%s", p, out)
	}
	if want := "  also        " + filepath.Join(home, ".claude", "skills", "old", "SKILL.md") + ": replaced"; !strings.Contains(out, want) {
		t.Errorf("the preview lacks %q:\n%s", want, out)
	}
}
