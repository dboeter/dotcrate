package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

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
		{"skills/a --all", importArgs{}, "--all is not a flag of dotcrate import"},
		{"skills/a -v", importArgs{typ: "skills", name: "a", verbose: true}, ""},
	} {
		got, err := readImportArgs(strings.Fields(c.args))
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
	return do(cfg, home, append([]string{"import"}, strings.Fields(args)...)...)
}

// applyLine is the command that a preview ends in.
var applyLine = regexp.MustCompile(`(?m)^→ dotcrate import (.*--apply [0-9a-f]{16})$`)

// anyway is what to add to a preview that names something to fix first.
var anyway = regexp.MustCompile(`(?m)^  To import it anyway, add (--apply [0-9a-f]{16})$`)

// previewOf is a preview with ID in place of its ID, which holds the paths
// of a temporary home.
func previewOf(t *testing.T, cfg plan.Config, home, args string) string {
	t.Helper()
	out, err := importOutput(t, cfg, home, args)
	if err != nil {
		t.Fatalf("dotcrate import %s: %v\n%s", args, err, out)
	}
	return regexp.MustCompile(`--apply [0-9a-f]{16}\b`).ReplaceAllString(out, "--apply ID")
}

// The listing and the preview of one item write nothing, and the preview
// names the files, the paths that install takes, what stays, the way back
// and the one command that goes on.
func TestImportListsAndPreviewsWithoutWriting(t *testing.T) {
	cfg, home := importHome(t)
	mustSay(t, "the listing", mustDo(t, cfg, home, "import"), `1 component to import

    skills/tidy   claude

→ dotcrate import skills/tidy   preview one
`)
	mustSay(t, "the preview", previewOf(t, cfg, home, "skills/tidy"), `Preview of skills/tidy from claude, nothing is written yet

  import    copies 2 files to ~/config/skills/tidy
  install   then manages the equal copies in claude
            then puts it in codex

→ dotcrate import skills/tidy --from claude --apply ID
`)
	if out := previewOf(t, cfg, home, "skills/tidy -v"); strings.Contains(out, "SECRET-LOOKING") {
		t.Errorf("the preview prints file content:\n%s", out)
	}
	mustSay(t, "the preview -v", previewOf(t, cfg, home, "skills/tidy -v"), `Preview of skills/tidy from claude, nothing is written yet

  import    copies 2 files to ~/config/skills/tidy
      ~/.claude/skills/tidy/SKILL.md   45 bytes
      ~/.claude/skills/tidy/ref/form.md   20 bytes
  install   then manages the equal copies in claude
            then puts it in codex

  Whose it is now: the user or another tool, DotCrate has no record of placing it
  install.yml does not select it for antigravity, freehand, opencode and pi, which stay as they are
  It is your own then: DotCrate asks for no review of it and never updates it
  An import refuses a file named like a credential, but does not look for secrets inside. Read it before you share your config.
  To undo the import, delete ~/config/skills/tidy
  To undo an install of it, save a copy, delete it from the config and install again. Replaced files are in ~/.dotcrate/backups.
  What install manages, dotcrate uninstall removes

→ dotcrate import skills/tidy --from claude --apply ID
`)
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
		return m[1]
	}

	stale := command()
	write(t, filepath.Join(source, "ref", "form.md"), "another text\n")
	out, err := importOutput(t, cfg, home, stale)
	if err == nil {
		t.Error("a stale preview succeeded")
	}
	mustSay(t, "a stale preview", out, "✗ Nothing imported, something changed since the preview\n→ dotcrate import skills/tidy --from claude   shows it again\n")
	if exists(dest) {
		t.Fatal("a stale preview was imported")
	}

	apply := command()
	if out, err = importOutput(t, cfg, home, apply); err != nil {
		t.Fatalf("import = %v\n%s", err, out)
	}
	mustSay(t, "the import", out, "✓ Imported skills/tidy, 2 files\n→ dotcrate install --dry-run   what an install does with it\n")
	if !exists(filepath.Join(dest, "ref", "form.md")) {
		t.Error("the import did not copy both files")
	}
	if exists(filepath.Join(home, ".codex")) {
		t.Error("the import installed")
	}
	if out, err = importOutput(t, cfg, home, apply); err != nil {
		t.Errorf("a repeated import = %v", err)
	}
	mustSay(t, "a repeated import", out, "✓ Your config has skills/tidy already, nothing copied\n→ dotcrate install\n")
	if _, err := do(cfg, home, "install"); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(home, ".codex", "skills", "tidy", "ref", "form.md")) != "another text\n" {
		t.Error("install did not place the import")
	}
	if _, err := do(cfg, home, "uninstall"); err != nil {
		t.Fatal(err)
	}
	if exists(source) || !exists(dest) {
		t.Error("uninstall must remove what install took over and keep the config's copy")
	}
}

// Copies that differ are a choice, and each has its command.
func TestImportAsksWhichCopyToTake(t *testing.T) {
	cfg, home := importHome(t)
	write(t, filepath.Join(home, ".codex", "skills", "tidy", "SKILL.md"), "---\nname: tidy\ndescription: Another one.\n---\n")
	mustSay(t, "the listing", mustDo(t, cfg, home, "import"), `1 component to import

  ! skills/tidy   claude ≠ codex   pick with --from

→ dotcrate import skills/tidy --from claude   preview one
`)
	out, err := importOutput(t, cfg, home, "skills/tidy")
	if err == nil {
		t.Error("an import took one of two different copies")
	}
	mustSay(t, "the refusal", out, `✗ skills/tidy is not the same everywhere, pick one

  claude
  codex    SKILL.md differs, ref/form.md is missing here

→ dotcrate import skills/tidy --from claude
→ dotcrate import skills/tidy --from codex
`)
	mustSay(t, "the preview of one", previewOf(t, cfg, home, "skills/tidy --from claude"), `Preview of skills/tidy from claude, nothing is written yet

  import    copies 2 files to ~/config/skills/tidy
  install   then manages the equal copies in claude
            then replaces SKILL.md in codex, after a backup
            then adds ref/form.md to codex

→ dotcrate import skills/tidy --from claude --apply ID
`)
}

// The config has another version, so no copy can be taken. Then there is nothing
// to choose.
func TestImportOffersNoChoiceThatTheConfigRefuses(t *testing.T) {
	cfg, home := importHome(t)
	write(t, filepath.Join(home, ".codex", "skills", "tidy", "SKILL.md"), "---\nname: tidy\ndescription: Another one.\n---\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "tidy", "SKILL.md"), "---\nname: tidy\ndescription: The one of the config.\n---\n")
	out, err := importOutput(t, cfg, home, "skills/tidy")
	if err == nil {
		t.Error("an import went on over another version in the config")
	}
	mustSay(t, "the refusal", out, `✗ skills/tidy cannot be imported

  the config already has another version, ~/config/skills/tidy (compared with the copy of claude: SKILL.md differs, ref/form.md is missing here); an import never overwrites, so move one of them away first

→ dotcrate import   lists what can
`)
	// one that equals it is the only choice
	write(t, filepath.Join(cfg.RepoRoot, "skills", "tidy", "SKILL.md"), "---\nname: tidy\ndescription: Another one.\n---\n")
	if out, err = importOutput(t, cfg, home, "skills/tidy"); err == nil {
		t.Error("an import chose between two different copies")
	}
	mustSay(t, "with an equal one", out, `✗ skills/tidy is not the same everywhere, pick one

  claude
  codex    SKILL.md differs, ref/form.md is missing here

→ dotcrate import skills/tidy --from codex
`)
	// install.yml would give each of them another name
	if err := os.Rename(filepath.Join(cfg.RepoRoot, "skills", "tidy"), filepath.Join(cfg.RepoRoot, "skills", "other")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(cfg.RepoRoot, "skills", "other", "SKILL.md"), skillText("other"))
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\noverrides:\n  own/tidy: neat\n")
	mustSay(t, "with an override", outputOf(cfg, home, "import", "skills/tidy"), "✗ skills/tidy cannot be imported\n\n"+
		"  install.yml renames own/tidy to neat, which would rename the import too; remove that override first\n\n→ dotcrate import   lists what can\n")
}

// A directory that is none has its name once.
func TestImportNamesWhatItCannotReadOnce(t *testing.T) {
	cfg, home := importHome(t)
	write(t, filepath.Join(home, ".codex", "skills"), "x")
	mustHave(t, "the listing", mustDo(t, cfg, home, "import"), "\n  ! ~/.codex/skills   codex   not read, it is not a directory\n")
	mustHave(t, "a preview of what is there", outputOf(cfg, home, "import", "skills/tidy", "--from", "codex"), "\n  ~/.codex/skills was not read, it is not a directory\n")
}

// A copy that DotCrate cannot compare is a choice too: the listing asks for
// it, and names the copy that an import can take.
func TestImportAsksWhenACopyCannotBeCompared(t *testing.T) {
	cfg, home := importHome(t)
	if err := os.MkdirAll(filepath.Join(home, ".codex", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	link(t, filepath.Join(home, "theirs"), filepath.Join(home, ".codex", "skills", "tidy"))
	mustSay(t, "the listing", mustDo(t, cfg, home, "import"), `1 component to import

  ! skills/tidy   claude ≠ codex   pick with --from

→ dotcrate import skills/tidy --from claude   preview one
`)
	out, err := importOutput(t, cfg, home, "skills/tidy")
	if err == nil {
		t.Error("an import took a copy while another could not be compared")
	}
	mustSay(t, "the refusal", out, `✗ Not every copy of skills/tidy can be compared, pick one

  claude
  codex    a link to ~/theirs

→ dotcrate import skills/tidy --from claude
`)
}

// A runtime's own form of an agent definition cannot be imported. The choice
// and the preview both name the keys that an install takes from it.
func TestImportNamesTheKeysThatARuntimeLoses(t *testing.T) {
	cfg, home := importHome(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    agents: all\n  codex:\n    agents: all\n")
	write(t, filepath.Join(home, ".claude", "agents", "helper.md"), "---\nname: helper\ndescription: Helps.\n---\nHelp.\n")
	write(t, filepath.Join(home, ".codex", "agents", "helper.toml"), "name = \"helper\"\ndescription = \"Helps.\"\nmodel = \"o9\"\ndeveloper_instructions = \"\"\"\nHelp.\n\"\"\"\n")
	out, err := importOutput(t, cfg, home, "agents/helper")
	if err == nil {
		t.Error("an import took a copy while another is not the same")
	}
	mustSay(t, "the refusal", out, `✗ agents/helper is not the same everywhere, pick one

  claude
  codex    in its own form, which would lose model

→ dotcrate import agents/helper --from claude
`)
	mustSay(t, "the preview", previewOf(t, cfg, home, "agents/helper --from claude"), `Preview of agents/helper from claude, nothing is written yet

  import    copies 1 file to ~/config/agents/helper.md
  install   then manages the equal copies in claude
            then replaces helper.toml in codex, after a backup: its own form loses model

→ dotcrate import agents/helper --from claude --apply ID
`)
}

// A file that takes the place of a link says so, since what the link leads
// to stays and is no longer read.
func TestImportPreviewNamesALinkThatAFileReplaces(t *testing.T) {
	cfg, home := importHome(t)
	theirs := filepath.Join(home, "theirs.md")
	write(t, theirs, "---\nname: tidy\ndescription: Another one.\n---\n")
	at := filepath.Join(home, ".codex", "skills", "tidy", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	link(t, theirs, at)
	mustHave(t, "the preview", previewOf(t, cfg, home, "skills/tidy --from claude"),
		"\n            then replaces SKILL.md in codex, after a backup: a link to ~/theirs.md, which stays as it is\n")
}

// A directory name is text of other people too, and never gets into a command
// when a shell would read more than one plain word.
func TestImportNamesNoUnsafeComponentInACommand(t *testing.T) {
	cfg, home := importHome(t)
	if err := os.Rename(filepath.Join(home, ".claude", "skills", "tidy"), filepath.Join(home, ".claude", "skills", "a;touch pwned")); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"import"}, {"import", "-v"}, {"import", "skills/a;touch pwned"}} {
		out, _ := do(cfg, home, args...)
		for _, cmd := range commandLines(out) {
			if strings.Contains(cmd, "pwned") {
				t.Errorf("%q shows the command %q", args, cmd)
			}
		}
	}
}

// An import that brings a check error says so and fails, since the next
// install would refuse.
func TestImportFailsOnACheckError(t *testing.T) {
	cfg, home := importHome(t)
	write(t, filepath.Join(home, ".claude", "skills", "tidy", "SKILL.md"), "no frontmatter\n")
	out, err := importOutput(t, cfg, home, "skills/tidy")
	if err != nil {
		t.Fatalf("preview = %v\n%s", err, out)
	}
	mustHave(t, "the preview", out, "✗ skills/tidy would block every install, fix it first\n\n  ✗ ~/.claude/skills/tidy/SKILL.md   ", "\n  install   would then ", "\n  To import it anyway, add --apply ")
	m := anyway.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("the preview names no way to import it anyway:\n%s", out)
	}
	out, err = importOutput(t, cfg, home, "skills/tidy "+m[1])
	if !errors.Is(err, errReported) {
		t.Errorf("import = %v", err)
	}
	mustHave(t, "the import", out, "✓ Imported skills/tidy, 2 files\n\n  ✗ skills/tidy   SKILL.md   ")
	if !strings.HasSuffix(filepath.ToSlash(out), " to fix before dotcrate install, or delete ~/config/skills/tidy\n") { // dotcrate check says the same error
		t.Errorf("the import ends with a next step that says it again:\n%s", out)
	}

	// one that no runtime selects stops no install, and fails the import too
	cfg, home = importHome(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: []\n")
	write(t, filepath.Join(home, ".claude", "skills", "tidy", "SKILL.md"), "no frontmatter\n")
	if m = applyLine.FindStringSubmatch(outputOf(cfg, home, "import", "skills/tidy")); m == nil {
		t.Fatal("the preview of one that no runtime selects has no command")
	}
	out, err = importOutput(t, cfg, home, m[1])
	if !errors.Is(err, errReported) {
		t.Errorf("import of one that no runtime selects = %v", err)
	}
	mustSay(t, "the import of one that no runtime selects", out, `✓ Imported skills/tidy, 2 files

  ✗ skills/tidy   SKILL.md   frontmatter: missing opening delimiter

  1 error to fix before a runtime selects it, or delete ~/config/skills/tidy
`)
}

// A name with a line break cannot add a line of its own to an error.
func TestImportErrorStaysOnOneLine(t *testing.T) {
	cfg, home := importHome(t)
	out, err := do(cfg, home, "import", "skills/x\nimported skills/x")
	if err == nil {
		t.Error("imported what is not there")
	}
	mustSay(t, "the refusal", out, `✗ skills/x\nimported skills/x cannot be imported

  no runtime has such a component

→ dotcrate import   lists what can
`)
}

// The preview prints what install deletes as deleted, what it takes from
// another tool as replaced, and what stops it, and never a hook command.
func TestImportPreviewPrintsTheForecast(t *testing.T) {
	cfg, home := importHome(t)
	if _, err := do(cfg, home, "install"); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(home, ".codex", "skills", "gone")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "gone", "SKILL.md"), "---\nname: gone\ndescription: d\n---\n")
	if _, err := do(cfg, home, "install"); err != nil || !exists(gone) {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(cfg.RepoRoot, "skills", "gone")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    hooks: all\n  pi:\n    skills: all\n")
	write(t, filepath.Join(home, ".pi", "agent", "skills", "gone", "SKILL.md"), "---\nname: gone\ndescription: d\n---\n")
	out := previewOf(t, cfg, home, "skills/gone --from pi")
	mustHave(t, "the preview", out, "\n            then deletes it from claude and codex, where nothing selects it any more\n")
	if out := previewOf(t, cfg, home, "skills/gone --from pi -v"); !strings.Contains(out, "does not select it for antigravity, freehand and opencode, which stay as they are") {
		t.Errorf("a copy that install deletes is listed as staying:\n%s", out)
	}

	hook := filepath.Join(home, ".claude", "hooks", "guard")
	write(t, filepath.Join(hook, "HOOK.md"), "---\ndescription: d\nclaude:\n  Stop:\n    - hooks:\n        - type: command\n          command: bash \"{dir}/g.sh\"\n---\n")
	write(t, filepath.Join(hook, "g.sh"), "exit 0\n")
	settings := filepath.Join(home, ".claude", "settings.json")
	write(t, settings, `{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "tool --token SECRET-VALUE"}]}]}}`)
	out = previewOf(t, cfg, home, "hooks/guard -v")
	mustHave(t, "the preview of a hook", out, "\n            then changes settings.json in claude\n", "              hooks.Stop replaces what the user or another tool registered there")
	if strings.Contains(out, "SECRET-VALUE") {
		t.Errorf("the preview shows a hook command:\n%s", out)
	}
	write(t, settings, "{SECRET-VALUE")
	out = previewOf(t, cfg, home, "hooks/guard -v")
	mustHave(t, "the preview beside a broken settings file", out, "✗ hooks/guard would block every install, fix it first\n\n  ✗ ~/.claude/settings.json   not valid JSON at line 1\n")
	if strings.Contains(out, "SECRET-VALUE") {
		t.Errorf("the preview shows what is in the settings file:\n%s", out)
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
	out := previewOf(t, cfg, home, "skills/tidy --from claude")
	mustHave(t, "the preview", out, "\n            then replaces ~/.codex/skills/tidy/SKILL.md, a link to ~/gone.md which does not exist: no backup, so note where it leads\n")
	if strings.Contains(out, "adds SKILL.md") {
		t.Errorf("the preview names the link as an added file too:\n%s", out)
	}
}

// A hook that is registered by hand exactly as planned changes hands
// without a write. The preview and the dry run both say so, without printing
// the command, and an uninstall then removes it.
// matrix: proceed
func TestAdoptedRegistrationIsNamed(t *testing.T) {
	cfg, home := importHome(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    hooks: all\n")
	hook := filepath.Join(home, ".claude", "hooks", "guard")
	write(t, filepath.Join(hook, "HOOK.md"), "---\ndescription: d\nclaude:\n  Stop:\n    - hooks:\n        - type: command\n          command: echo SECRET-VALUE\n---\n")
	settings := filepath.Join(home, ".claude", "settings.json")
	write(t, settings, `{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "echo SECRET-VALUE"}]}]}}`)
	out, err := importOutput(t, cfg, home, "hooks/guard")
	if err != nil {
		t.Fatalf("preview = %v\n%s", err, out)
	}
	mustHave(t, "the preview", out, "\n            then manages hooks.Stop in settings.json of claude, which is equal already\n")
	if strings.Contains(out, "SECRET-VALUE") {
		t.Errorf("the preview shows a hook command:\n%s", out)
	}
	m := applyLine.FindStringSubmatch(out)
	if m == nil {
		t.Fatal("no command to apply it")
	}
	if _, err := importOutput(t, cfg, home, m[1]); err != nil {
		t.Fatal(err)
	}
	mustSay(t, "the dry run", mustDo(t, cfg, home, "install", "--dry-run"), `Nothing to write, DotCrate would start managing 1 component

  = hooks/guard   claude

  Equal already (=): DotCrate manages it from then on, so an uninstall removes it too

→ dotcrate install
`)
	mustHave(t, "the dry run -v", mustDo(t, cfg, home, "install", "--dry-run", "-v"), "= ~/.claude/hooks/guard/HOOK.md\n", "= ~/.claude/settings.json#/hooks/Stop\n")
	mustDo(t, cfg, home, "install")
	mustSay(t, "a dry run after it", mustDo(t, cfg, home, "install", "--dry-run"), "✓ Nothing to change, 1 component in place\n")
	if _, err := do(cfg, home, "uninstall"); err != nil || strings.Contains(read(t, settings), "SECRET-VALUE") {
		t.Errorf("uninstall = %v, settings = %s", err, read(t, settings))
	}
}

// What the next install does in any case is one line with numbers, since a new
// config waits with thousands of files.
func TestImportPreviewCountsWhatWaitsAnyway(t *testing.T) {
	cfg, home := npxHome(t, nil)
	write(t, filepath.Join(home, ".claude", "skills", "tidy", "SKILL.md"), skillText("tidy"))
	write(t, filepath.Join(home, ".claude", "skills", "old", "SKILL.md"), "another text\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "old", "SKILL.md"), skillText("old"))
	write(t, filepath.Join(cfg.RepoRoot, "skills", "other", "SKILL.md"), skillText("other"))
	mustSay(t, "the preview", previewOf(t, cfg, home, "skills/tidy"), `Preview of skills/tidy from claude, nothing is written yet

  import    copies 1 file to ~/config/skills/tidy
  install   then manages the equal copies in claude
            then puts it in codex
            also has other work waiting, 3 files to add and 1 to replace   → dotcrate install --dry-run

→ dotcrate import skills/tidy --from claude --apply ID
`)
}

// What is left out for one reason has the reason once, also with -v. What
// DotCrate placed is no part of that: it is counted, and with -v named.
func TestImportSaysOnceWhyItLeavesThingsOut(t *testing.T) {
	cfg, home := manyHome(t, 2)
	mustDo(t, cfg, home, "install")
	for _, name := range []string{"_lib", "drafts"} {
		write(t, filepath.Join(home, ".claude", "skills", name, "notes.md"), "no skill\n")
	}
	write(t, filepath.Join(home, ".codex", "skills", "drafts", "notes.md"), "no skill\n")
	mustSay(t, "import", mustDo(t, cfg, home, "import"), `✓ Nothing to import

  Left out, -v lists them
    2 without a SKILL.md or HOOK.md

  DotCrate manages 2 components here already
`)
	mustSay(t, "import -v", mustDo(t, cfg, home, "import", "-v"), `✓ Nothing to import

  Left out
    2 without a SKILL.md or HOOK.md
      ~/.claude/skills/_lib
      ~/.claude/skills/drafts
      ~/.codex/skills/drafts

  DotCrate manages 2 components here already
    skills   s01, s02
`)
}

// When no copy can be taken, each reason is there once, with the runtimes that
// it is true of. A link says where it leads, since that tells which tool made it.
func TestImportSaysOnceWhyNoCopyCanBeTaken(t *testing.T) {
	cfg, home := manyHome(t, 1)
	write(t, filepath.Join(cfg.RepoRoot, "skills", "old", "SKILL.md"), skillText("old"))
	mustDo(t, cfg, home, "install")
	if err := os.Rename(filepath.Join(cfg.RepoRoot, "skills", "old"), filepath.Join(t.TempDir(), "old")); err != nil {
		t.Fatal(err)
	}
	at := func(dir, name string) string { return filepath.Join(home, dir, "skills", name) }
	for dir, form := range map[string]string{".claude": "default", ".codex": "own", ".agents": "default"} {
		target := filepath.Join(home, "tool", form)
		write(t, filepath.Join(target, "SKILL.md"), skillText("linked"))
		if err := os.MkdirAll(filepath.Dir(at(dir, "linked")), 0o755); err != nil {
			t.Fatal(err)
		}
		link(t, target, at(dir, "linked"))
	}
	for _, dir := range []string{".claude", ".codex"} {
		write(t, filepath.Join(at(dir, "empty"), "notes.md"), "no skill\n")
	}
	const next = "\n→ dotcrate import   lists what can\n"
	const links = "\n  An import follows no link, so put a real copy in its place first\n" + next
	for args, want := range map[string]string{
		"skills/linked":              "  claude, common   a link to ~/tool/default\n  codex            a link to ~/tool/own\n" + links,
		"skills/linked --from codex": "  codex   a link to ~/tool/own\n" + links,
		"skills/empty":               "  claude, codex   the directory holds no SKILL.md\n" + next,
		"skills/old":                 "  claude, codex   DotCrate placed it already, from this config or another\n" + next,
	} {
		name, _, _ := strings.Cut(args, " ")
		out, err := do(cfg, home, append([]string{"import"}, strings.Fields(args)...)...)
		if err == nil {
			t.Errorf("import %s succeeded", args)
		}
		mustSay(t, "import "+args, out, "✗ "+name+" cannot be imported\n\n"+want)
	}

	write(t, filepath.Join(home, ".claude", "settings.json"), `{"a": 1, "hooks": {"Stop": []}}`)
	write(t, filepath.Join(home, ".codex", "config.toml"), "a = 1\n")
	write(t, filepath.Join(home, ".claude", "CLAUDE.md"), "mine\n")
	write(t, filepath.Join(home, ".codex", "AGENTS.md"), "mine\n")
	mustSay(t, "import", mustDo(t, cfg, home, "import"), `✓ Nothing to import

  Left out, -v lists them
    1 without a SKILL.md or HOOK.md
    1 that another installer linked
    4 files of other kinds, such as settings

  DotCrate manages 2 components here already

→ dotcrate install
`)
	mustHave(t, "import -v", mustDo(t, cfg, home, "import", "-v"), `
    1 that another installer linked
      skills/linked
        ~/.claude/skills/linked   a link to ~/tool/default
        ~/.codex/skills/linked    a link to ~/tool/own
        ~/.agents/skills/linked   a link to ~/tool/default
    4 files of other kinds, such as settings
      Not imported, since it is no component; copy it into the config and name it under instructions: in install.yml
        ~/.claude/CLAUDE.md
        ~/.codex/AGENTS.md
      An import takes no settings, and install changes only the keys a config names
        ~/.claude/settings.json   2 of its keys are not DotCrate's
        ~/.codex/config.toml      1 of its keys is not DotCrate's
      A hook component on the same event replaces them
        ~/.claude/settings.json   registers hooks that DotCrate did not write (/hooks)

`)
	// one that the config has already is refused for that, whatever its copies are
	write(t, filepath.Join(cfg.RepoRoot, "skills", "linked", "SKILL.md"), skillText("linked"))
	mustHave(t, "import of one that the config has", outputOf(cfg, home, "import", "skills/linked", "--from", "codex"),
		"✗ skills/linked cannot be imported\n\n  the config already has it as ~/repo/skills/linked, and the copy of codex cannot be compared with it: ")
}

// A reason is the same for each runtime where it holds, and it goes before what a
// person would do by hand. A link to a copy that an import can take names that one.
func TestImportSaysWhoseACopyIs(t *testing.T) {
	cfg, home := minimalRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude: {agents: all}\n  codex: {agents: all}\n")
	placed := filepath.Join(cfg.RepoRoot, "agents", "placed.md")
	write(t, placed, "---\nname: placed\ndescription: d\n---\nbody\n")
	mustDo(t, cfg, home, "install")
	if err := os.Rename(placed, filepath.Join(t.TempDir(), "placed.md")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, ".codex", "agents", "own.toml"), "name = \"own\"\ndescription = \"d\"\ndeveloper_instructions = \"x\"\n")
	write(t, filepath.Join(home, ".config", "opencode", "agents", "own.md"), "---\ndescription: d\n---\nx\n")
	common := filepath.Join(home, ".agents", "skills", "shared")
	write(t, filepath.Join(common, "SKILL.md"), skillText("shared"))
	if err := os.MkdirAll(filepath.Join(home, ".codex", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	link(t, common, filepath.Join(home, ".codex", "skills", "shared"))
	const lists = "\n→ dotcrate import   lists what can\n"
	for args, want := range map[string]string{
		"agents/placed":              "  claude, codex   DotCrate placed it already, from this config or another\n" + lists,
		"agents/own":                 "  codex, opencode   in the form of that runtime, and DotCrate converts only from the form of a config\n\n  Write agents/own.md by hand\n" + lists,
		"skills/shared --from codex": "  codex   a link to the copy of common\n\n→ dotcrate import skills/shared --from common\n",
	} {
		name, _, _ := strings.Cut(args, " ")
		mustSay(t, "import "+args, outputOf(cfg, home, append([]string{"import"}, strings.Fields(args)...)...), "✗ "+name+" cannot be imported\n\n"+want)
	}
}

// The list says which copies are equal, to each other and to the config. How a
// copy differs is there for the first one of each content.
func TestImportSaysWhichCopiesAreEqual(t *testing.T) {
	const three = `
        ~/.claude/skills/tidy
        ~/.codex/skills/tidy             SKILL.md differs, more.md is only here
        ~/.config/opencode/skills/tidy   equal to the copy of codex
`
	for name, c := range map[string]struct {
		config map[string]string // the files of the skill in the config
		says   string
	}{
		"as the first":  {map[string]string{"SKILL.md": skillText("tidy")}, "your config has its own, equal to the copy of claude"},
		"as the others": {map[string]string{"SKILL.md": skillText("other"), "more.md": "x\n"}, "your config has its own, equal to the copies of codex and opencode"},
		"as none":       {map[string]string{"SKILL.md": skillText("mine")}, "your config has its own, compared with the first copy: SKILL.md differs"},
	} {
		cfg, home := minimalRepo(t)
		for dir, text := range map[string]string{".claude": "tidy", ".codex": "other", ".config/opencode": "other"} {
			at := filepath.Join(home, filepath.FromSlash(dir), "skills", "tidy")
			write(t, filepath.Join(at, "SKILL.md"), skillText(text))
			if text == "other" {
				write(t, filepath.Join(at, "more.md"), "x\n")
			}
		}
		for file, text := range c.config {
			write(t, filepath.Join(cfg.RepoRoot, "skills", "tidy", file), text)
		}
		mustHave(t, name, mustDo(t, cfg, home, "import", "-v"), "\n      skills/tidy"+three+"        "+c.says+"\n")
	}
	// one content everywhere
	cfg, home := minimalRepo(t)
	for _, dir := range []string{filepath.Join(home, ".claude"), filepath.Join(home, ".codex"), cfg.RepoRoot} {
		write(t, filepath.Join(dir, "skills", "tidy", "SKILL.md"), skillText("tidy"))
	}
	mustHave(t, "one content", mustDo(t, cfg, home, "import", "-v"), "\n        ~/.codex/skills/tidy\n        your config has its own, which is equal\n")
}

// A heading says why the components below it are left out, so none of them says
// it again. In another list the reason is short, since many can have it.
func TestImportSaysNoReasonOfAHeadingAgain(t *testing.T) {
	cfg, home := minimalRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude: {skills: all}\n  codex: {skills: all}\n")
	mine := filepath.Join(cfg.RepoRoot, "skills", "mine")
	write(t, filepath.Join(mine, "SKILL.md"), skillText("mine"))
	mustDo(t, cfg, home, "install")
	write(t, filepath.Join(home, ".claude", "skills", "mine", "SKILL.md"), skillText("edited"))
	for _, name := range []string{"aide", "scout"} {
		write(t, filepath.Join(home, ".codex", "agents", name+".toml"), "name = \""+name+"\"\ndescription = \"d\"\ndeveloper_instructions = \"x\"\n")
	}
	write(t, filepath.Join(home, ".claude", "agents", "scout.md"), "---\nname: scout\ndescription: another\n---\nx\n")
	out := mustDo(t, cfg, home, "import", "-v")
	mustHave(t, "import -v", out, `
  ! agents/scout   claude ≠ codex   pick with --from
      ~/.claude/agents/scout.md
      ~/.codex/agents/scout.toml   in its own form; written from the first copy, it would change description, developer_instructions
`, `
    1 that your config has already
      skills/mine
        ~/.claude/skills/mine   DotCrate placed it, and a file in it changed since
        ~/.codex/skills/mine    DotCrate placed it; SKILL.md differs
        your config has its own, equal to the copy of codex
    1 in a runtime's own form, which DotCrate does not convert
      agents/aide
        ~/.codex/agents/aide.toml
`)
	if err := os.Rename(mine, filepath.Join(t.TempDir(), "mine")); err != nil {
		t.Fatal(err)
	}
	mustHave(t, "import -v without it in the config", mustDo(t, cfg, home, "import", "-v"), `
    1 that DotCrate placed and you changed
      skills/mine
        ~/.claude/skills/mine
        ~/.codex/skills/mine    DotCrate placed it; SKILL.md differs
`)
}

// A preview with -v has what the checks say in the form of dotcrate check -v, and
// what stays at a runtime once.
func TestAPreviewSaysEachFactOnce(t *testing.T) {
	cfg, home := minimalRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude: {skills: all}\n  codex: {skills: all}\n")
	for _, dir := range []string{".claude", ".codex", ".pi/agent", ".config/opencode"} {
		at := filepath.Join(home, filepath.FromSlash(dir), "skills", "tidy")
		write(t, filepath.Join(at, "SKILL.md"), skillText("tidy")+"eval $x\n\neval $y\n")
		write(t, filepath.Join(at, "ref", "x.md"), "eval $z\n")
		write(t, filepath.Join(at, "a.sh"), "exit 0\n")
		write(t, filepath.Join(at, "lib", "b.py"), "pass\n")
	}
	for _, dir := range []string{".claude", ".codex"} {
		write(t, filepath.Join(cfg.RepoRoot, "skills", "other", "SKILL.md"), skillText("other"))
		write(t, filepath.Join(home, dir, "skills", "tidy", "notes.txt"), "mine\n")
	}
	for _, dir := range []string{".pi/agent", ".config/opencode"} {
		write(t, filepath.Join(home, filepath.FromSlash(dir), "skills", "tidy", "a.sh"), "exit 1\n")
	}
	out := previewOf(t, cfg, home, "skills/tidy --from pi -v")
	mustHave(t, "the preview", out, `
  install   then replaces a.sh in claude and codex, after a backup
      ~ a.sh
      = SKILL.md
      = lib/b.py
      = ref/x.md
`, `

  Suspicious lines, read them once
  ! SKILL.md:5, 7   eval
  ! ref/x.md:1      eval

  2 code files
    a.sh
    lib/b.py

  Whose it is now: the user or another tool, DotCrate has no record of placing it
  Not DotCrate's, so it stays: notes.txt in claude and codex
  install.yml does not select it for antigravity, freehand, opencode and pi, which stay as they are
`)
	mustHave(t, "the preview without -v", previewOf(t, cfg, home, "skills/tidy --from pi"), "\n\n  5 warnings about what is in it, -v shows them\n")
}
