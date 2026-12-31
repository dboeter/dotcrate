package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
)

// A source install would fetch first can hold a component install.yml
// names: the dry run says the plan waits on that fetch, not that install
// would refuse the config. It fails, since the plan of -v is not all of it.
func TestDryRunNamesAFetchThePlanWaitsOn(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [alpha, gamma]\n")
	if err := os.RemoveAll(filepath.Join(cfg.RepoRoot, "upstream", "src-a")); err != nil {
		t.Fatal(err)
	}
	const known = `1 component would change

  + skills/alpha   claude

  ! Install fetches src-a first, which can change more than this shows

→ dotcrate install
`
	out, err := do(cfg, home, "install", "--dry-run")
	mustSay(t, "the dry run", out, known)
	verbose, verr := do(cfg, home, "install", "--dry-run", "-v")
	if lines, _, _ := strings.Cut(verbose, "\n\n"); strings.Count(lines, "\t# ") != 1 || !strings.HasSuffix(lines, "\t# own/alpha, selected by list") {
		t.Errorf("the plan is\n%s", verbose)
	}
	if !errors.Is(err, errReported) || !errors.Is(verr, errReported) {
		t.Errorf("the dry run = %v, with -v %v", err, verr)
	}
}

// settingsConfig is a config whose claude runtime owns keys of
// ~/.claude/settings.json through a settings fragment.
func settingsConfig(t *testing.T, fragment string) (plan.Config, string) {
	t.Helper()
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    settings: settings/claude.json\n")
	write(t, filepath.Join(repo, "settings", "claude.json"), fragment)
	return plan.Config{RepoRoot: repo}, home
}

// The dry run shows which owned settings values install would add, change
// and remove, not only the file that holds them.
func TestDryRunShowsOwnedSettingsChanges(t *testing.T) {
	cfg, home := settingsConfig(t, `{"model": "opus", "theme": "dark"}`)
	dest := filepath.Join(home, ".claude", "settings.json")
	write(t, dest, `{"theme": "light", "trust": true}`)
	mustSay(t, "the dry run", mustDo(t, cfg, home, "install", "--dry-run"), `2 settings would change

  + settings.json   claude   model: "opus"
  ~ settings.json   claude   theme: "light" → "dark", replaces what is there, after a backup

→ dotcrate install
`)
	if read(t, dest) != `{"theme": "light", "trust": true}` {
		t.Fatal("the dry run wrote the settings file")
	}

	// installed, then the fragment drops a key and changes another
	mustHave(t, "install", mustDo(t, cfg, home, "install"), "\n  ~ settings.json   claude   theme: \"light\" → \"dark\", what was there is in ~/.dotcrate/backups\n")
	write(t, filepath.Join(cfg.RepoRoot, "settings", "claude.json"), `{"model": "sonnet"}`)
	mustSay(t, "the dry run", mustDo(t, cfg, home, "install", "--dry-run"), `2 settings would change

  ~ settings.json   claude   model: "opus" → "sonnet"
  - settings.json   claude   theme: "dark"

→ dotcrate install
`)
}

// An object that install made goes with the last key that was in it, so -v
// names it at that key.
func TestAnEmptiedObjectIsNamedAtItsKey(t *testing.T) {
	cfg, home := settingsConfig(t, `{"one": {"a": 1}, "two": {"b": 2}}`)
	mustDo(t, cfg, home, "install")
	write(t, filepath.Join(cfg.RepoRoot, "settings", "claude.json"), `{"three": 3}`)
	mustHave(t, "the dry run", mustDo(t, cfg, home, "install", "--dry-run", "-v"), `
  - settings.json   claude   one.a: 1
      - ~/.claude/settings.json#/one/a
      - ~/.claude/settings.json#/one
  + settings.json   claude   three: 3
      + ~/.claude/settings.json#/three
  - settings.json   claude   two.b: 2
      - ~/.claude/settings.json#/two/b
      - ~/.claude/settings.json#/two
`)
}

// The dry run lists each thing that install changes and no other, and says
// what it puts out of the way of the user's. Install then says the same.
func TestDryRunListsOnlyWhatInstallChanges(t *testing.T) {
	home := t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, "repo")}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	source := func(name string) string { return filepath.Join(cfg.RepoRoot, "skills", name, "SKILL.md") }
	installed := func(name string) string { return filepath.Join(home, ".claude", "skills", name, "SKILL.md") }
	skill := func(name, body string) string {
		return "---\nname: " + name + "\ndescription: d\n---\n" + body + "\n"
	}
	for _, name := range []string{"changed", "dropped", "dropped-edited", "edited", "linked", "same"} {
		write(t, source(name), skill(name, "v1"))
	}
	mustDo(t, cfg, home, "install")

	write(t, source("changed"), skill("changed", "v2"))
	write(t, source("new"), skill("new", "v1"))
	for _, name := range []string{"dropped", "dropped-edited"} {
		if err := os.RemoveAll(filepath.Dir(source(name))); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"dropped-edited", "edited"} {
		write(t, installed(name), skill(name, "edited in the runtime"))
	}
	write(t, source("mine"), skill("mine", "from the config"))
	write(t, installed("mine"), skill("mine", "written by hand"))
	odd := func(at string) string { return filepath.Join(filepath.Dir(at), "a\u202eb.md") }
	write(t, odd(source("mine")), "from the config")
	write(t, odd(installed("mine")), "written by hand")
	shownOdd := filepath.Join(filepath.Dir(installed("mine")), `a\u202eb.md`)
	theirs := filepath.Join(home, "dotfiles", "SKILL.md")
	write(t, theirs, skill("linked", "theirs"))
	if err := os.Remove(installed("linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(theirs, installed("linked")); err != nil {
		t.Fatal(err)
	}

	mustSay(t, "the dry run", mustDo(t, cfg, home, "install", "--dry-run"), `6 components would change

  ~ skills/changed          claude
  ~ skills/edited           claude   replaces your edit, after a backup
  ~ skills/linked           claude   replaces a link to ~/dotfiles/SKILL.md, which stays as it is
  ~ skills/mine             claude   replaces a file that DotCrate did not place, after a backup
  + skills/new              claude
  ! skills/dropped-edited   claude   stays, you edited it
  - skills/dropped          claude

→ dotcrate install
`)
	// a file name must not change what the terminal shows of the lines around it
	out := mustDo(t, cfg, home, "install", "--dry-run", "-v")
	if want := "\n      ~ " + tilde(home, shownOdd) + "\n"; !strings.Contains(out, want) || strings.Contains(out, "\u202e") {
		t.Errorf("the dry run lacks %q:\n%q", want, out)
	}

	mustSay(t, "install", mustDo(t, cfg, home, "install"), `✓ Installed, 6 components changed

  ~ skills/changed          claude
  ~ skills/edited           claude   your edit is in ~/.dotcrate/backups
  ~ skills/linked           claude   replaced a link to ~/dotfiles/SKILL.md, which stays as it is
  ~ skills/mine             claude   the file that was there is in ~/.dotcrate/backups
  + skills/new              claude
  ! skills/dropped-edited   claude   left there, you edited it
  - skills/dropped          claude
`)
	mustSay(t, "a dry run after the install", mustDo(t, cfg, home, "install", "--dry-run"), "✓ Nothing to change, 6 components in place\n")
	mustSay(t, "a second install", mustDo(t, cfg, home, "install"), "✓ Already up to date, 6 components\n")

	// --verbose adds the plan before it: every managed file, where it comes from
	// and why it is selected. The odd name is escaped there too, the tab is not.
	out = mustDo(t, cfg, home, "install", "--dry-run", "-v")
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	oddLine := "render|claude|" + filepath.Join(filepath.Dir(source("mine")), `a\u202eb.md`) + "|" + shownOdd + "|managed\t# own/mine, selected by all"
	if len(lines) != 10 || lines[8] != "" || lines[9] != "✓ Nothing to change, 6 components in place" || !slices.Contains(lines, oddLine) ||
		!slices.Contains(lines, "render|claude|"+source("same")+"|"+installed("same")+"|managed\t# own/same, selected by all") {
		t.Errorf("verbose dry run\n%s\nwant every managed file, among them:\n%s", out, oddLine)
	}
}

// The dry run also names what is no ordinary file of dotcrate's: a link to
// nothing, a link in place of a dropped file, a rule that a file with another
// name replaces, and the skill index when somebody edited it.
func TestDryRunNamesLinksAndRetiredFiles(t *testing.T) {
	home := t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, "repo")}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  antigravity:\n    instructions: AGENTS.md\n  claude:\n    skills: all\n")
	write(t, filepath.Join(cfg.RepoRoot, "AGENTS.md"), "# me\n")
	source := func(name string) string { return filepath.Join(cfg.RepoRoot, "skills", name, "SKILL.md") }
	installed := func(name string) string { return filepath.Join(home, ".claude", "skills", name, "SKILL.md") }
	write(t, source("dropped"), "---\nname: dropped\ndescription: d\n---\n")
	records, err := plan.Compose(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	// as an earlier version placed the rule, under another name
	var rule, placed string
	for i, r := range records {
		if r.Owner == "antigravity" {
			placed = r.Destination
			rule = filepath.Join(filepath.Dir(placed), "earlier.md")
			records[i].Destination = rule
		}
	}
	if _, err := core.ApplyInstall(cfg, home, records); err != nil || rule == "" {
		t.Fatalf("first install: %v, rule %q", err, rule)
	}

	write(t, rule, "my edit\n")
	index := filepath.Join(home, ".dotcrate", "skill-index.txt")
	write(t, index, "my edit\n")
	write(t, source("dead"), "---\nname: dead\ndescription: d\n---\n")
	theirs, gone := filepath.Join(home, "dotfiles", "SKILL.md"), filepath.Join(home, "gone.md")
	write(t, theirs, "theirs\n")
	if err := os.RemoveAll(filepath.Dir(source("dropped"))); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(installed("dropped")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(installed("dead")), 0o755); err != nil {
		t.Fatal(err)
	}
	for at, target := range map[string]string{installed("dropped"): theirs, installed("dead"): gone} {
		if err := os.Symlink(target, at); err != nil {
			t.Fatal(err)
		}
	}

	mustSay(t, "the dry run", mustDo(t, cfg, home, "install", "--dry-run"), `1 component, 1 instruction file and 2 files would change

  ~ skills/dead                         claude        replaces a link to ~/gone.md, which leads nowhere
  ! skills/dropped                      claude        stays, something else is in its place
  + dotcrate.md                         antigravity
  - ~/.gemini/config/rules/earlier.md                 a file with another name replaces it, your edit is backed up
  ~ skill-index.txt                                   replaces your edit, after a backup

→ dotcrate install
`)
	mustSay(t, "install", mustDo(t, cfg, home, "install"), `✓ Installed, 1 component, 1 instruction file and 2 files changed

  ~ skills/dead                         claude        replaced a link to ~/gone.md, which led nowhere
  ! skills/dropped                      claude        left there, something else is in its place
  + dotcrate.md                         antigravity
  - ~/.gemini/config/rules/earlier.md                 a file with another name replaced it, your edit is in ~/.dotcrate/backups
  ~ skill-index.txt                                   your edit is in ~/.dotcrate/backups
`)
}

// A settings file install cannot merge fails the dry run as install
// would refuse it, after the file and the reason are printed.
// matrix: block
func TestDryRunRefusesAnUnmergeableSettingsFile(t *testing.T) {
	cfg, home := settingsConfig(t, `{"model": "opus"}`)
	write(t, filepath.Join(home, ".claude", "settings.json"), `{not json`)
	out, err := do(cfg, home, "install", "--dry-run")
	if !errors.Is(err, errReported) {
		t.Errorf("err = %v, want install would refuse on the malformed file", err)
	}
	mustHave(t, "the dry run", out, "✗ Install would stop, something is in the way\n\n  ✗ settings.json   claude   ", "not valid JSON")
}

// A settings file that does not parse has the same words in every command: the
// line, and not the parser's own message, which can quote a value.
func TestASettingsFileThatDoesNotParseNamesItsLine(t *testing.T) {
	home := t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, "repo")}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    settings: claude.json\n  codex:\n    settings: codex.toml\n")
	write(t, filepath.Join(cfg.RepoRoot, "claude.json"), `{"model": "opus"}`)
	write(t, filepath.Join(cfg.RepoRoot, "codex.toml"), "model = \"o3\"\n")
	write(t, filepath.Join(home, ".claude", "settings.json"), "{\n  \"token\": S3CRET\n}\n")
	write(t, filepath.Join(home, ".codex", "config.toml"), "a = 1\ntoken = S3CRET\n")
	const rows = "\n\n  ✗ settings.json   claude   not valid JSON at line 2\n  ✗ config.toml     codex    not valid TOML at line 2\n"
	mustSay(t, "status", mustDo(t, cfg, home, "status"), "! 2 settings files need attention"+rows)
	mustSay(t, "the dry run", outputOf(cfg, home, "install", "--dry-run"), "✗ Install would stop, something is in the way"+rows)
	mustSay(t, "install", outputOf(cfg, home, "install"), "✗ Nothing installed, something is in the way"+rows)
	write(t, filepath.Join(cfg.RepoRoot, "claude.json"), "{\n  \"model\": opus\n}\n")
	mustSay(t, "check", outputOf(cfg, home, "check"), "✗ 1 error\n\n  ✗ claude.json   not valid JSON at line 2\n")
}

// What stands at the key above it can leave no place for a key of the config. The
// line says what would, in the words of the file.
func TestASettingsFileWithoutAPlaceForAKey(t *testing.T) {
	const object, table = "%s must be an object to hold %s, which your config sets", "%s must be a [%[1]s] table to hold %s, which your config sets"
	for _, c := range []struct{ file, has, sets, want string }{
		{"settings.json", `{"env": 3}`, `{"env": {"A": "b"}}`, fmt.Sprintf(object, "env", "env.A")},
		{"settings.json", `{"a": {"b/c": []}}`, `{"a": {"b/c": {"d": 1}}}`, fmt.Sprintf(object, "a.b/c", "a.b/c.d")},
		{"config.toml", "tui = 3\n", "[tui]\ntheme = \"x\"\n", fmt.Sprintf(object, "tui", "tui.theme")},
		{"config.toml", "tui = { theme = \"y\" }\n", "[tui]\ntheme = \"x\"\n", fmt.Sprintf(table, "tui", "tui.theme")},
		{"config.toml", "[[srv]]\nx = 2\n", "[srv]\nx = 1\n", "srv is a list of tables, which cannot hold srv.x from your config"},
	} {
		home := t.TempDir()
		cfg := plan.Config{RepoRoot: filepath.Join(home, "repo")}
		runtime, dir, own := "claude", ".claude", "own.json"
		if c.file == "config.toml" {
			runtime, dir, own = "codex", ".codex", "own.toml"
		}
		write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  "+runtime+":\n    settings: "+own+"\n")
		write(t, filepath.Join(cfg.RepoRoot, own), c.sets)
		write(t, filepath.Join(home, dir, c.file), c.has)
		row := "\n\n  ✗ " + c.file + "   " + runtime + "   " + c.want + "\n"
		mustSay(t, "status of "+c.has, mustDo(t, cfg, home, "status"), "! 1 settings file needs attention"+row)
		mustSay(t, "install over "+c.has, outputOf(cfg, home, "install"), "✗ Nothing installed, something is in the way"+row)
	}
}

// Install refuses an instruction file under upstream/: nothing approves
// a single vendored file, so it never reaches the runtime.
func TestInstallRefusesAVendoredInstructionsFile(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	cfg := plan.Config{RepoRoot: repo}
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    instructions: upstream/src/CLAUDE.md\n")
	write(t, filepath.Join(repo, "upstream", "src", "CLAUDE.md"), "# vendored\n")
	out, err := do(cfg, home, "install")
	if err == nil || !strings.Contains(out, "vendored file under upstream/") {
		t.Fatalf("err = %v, output:\n%s\nwant install to refuse the vendored instructions file", err, out)
	}
	if exists(filepath.Join(home, ".claude", "CLAUDE.md")) {
		t.Fatal("install placed the vendored instructions file")
	}
}

// check and the dry run refuse a plan that would write a secret-shaped
// file, here a database a skill ships, and the refusal points at
// excluding the component, since an override cannot rename a file.
func TestCheckAndDryRunRefuseASecretShapedFile(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	cfg := plan.Config{RepoRoot: repo}
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	write(t, filepath.Join(repo, "skills", "hello", "SKILL.md"), "---\nname: hello\ndescription: Says hello.\n---\nSay hello.\n")
	write(t, filepath.Join(repo, "skills", "hello", "fixtures", "x.db"), "data")
	out, err := do(cfg, home, "install", "--dry-run")
	if err == nil || !strings.Contains(out, "secret-shaped") || !strings.Contains(out, "exclude the component for this runtime") {
		t.Fatalf("dry run err = %v, output:\n%s", err, out)
	}
	out, err = do(cfg, home, "check")
	if err == nil || !strings.Contains(out, "secret-shaped") {
		t.Fatalf("check err = %v, output:\n%s", err, out)
	}
}

// What stops install at a destination stops the dry run too, after the list,
// which names it: a missing line would read as no change.
func TestDryRunRefusesADestinationItCannotRead(t *testing.T) {
	cfg, home := importHome(t)
	write(t, filepath.Join(cfg.RepoRoot, "skills", "foo", "SKILL.md"), "---\nname: foo\ndescription: d\n---\n")
	at := filepath.Join(home, ".codex", "skills", "foo", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(at, at); err != nil { // unreadable for every user
		t.Fatal(err)
	}
	out, err := do(cfg, home, "install", "--dry-run", "-v")
	if !errors.Is(err, errReported) {
		t.Errorf("dry run = %v", err)
	}
	mustHave(t, "the dry run", out, "✗ Install would stop, something is in the way\n\n  ✗ skills/foo   codex   ", "\n      ✗ ~/.codex/skills/foo/SKILL.md\n")
	out, err = do(cfg, home, "install")
	if err == nil {
		t.Error("install ran")
	}
	mustHave(t, "install", out, "✗ Nothing installed, something is in the way\n\n  ✗ skills/foo   codex   ")
}

// A linked directory stops install once, however many files go below it.
func TestDryRunNamesALinkedDirectoryOnce(t *testing.T) {
	cfg, home := importHome(t)
	for _, name := range []string{"foo", "bar"} {
		write(t, filepath.Join(cfg.RepoRoot, "skills", name, "SKILL.md"), "---\nname: "+name+"\ndescription: d\n---\n")
	}
	theirs, at := filepath.Join(home, "dotfiles", "skills"), filepath.Join(home, ".codex", "skills")
	for _, dir := range []string{theirs, filepath.Dir(at)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(theirs, at); err != nil {
		t.Fatal(err)
	}
	out, err := do(cfg, home, "install", "--dry-run")
	if !errors.Is(err, errReported) {
		t.Errorf("dry run = %v", err)
	}
	mustSay(t, "the dry run", out, `✗ Install would stop, something is in the way

  ✗ ~/.codex/skills   codex   a link to ~/dotfiles/skills, DotCrate needs a real directory

  Otherwise it would change
  + skills/bar   claude
  + skills/foo   claude

→ dotcrate import   says whose the links are
`)
}

// A settings file below a linked directory stops install too. The dry run
// names the link instead of keys that install never writes.
func TestDryRunNamesALinkAboveASettingsFile(t *testing.T) {
	cfg, home := settingsConfig(t, `{"model": "opus"}`)
	claude, theirs := filepath.Join(home, ".claude"), filepath.Join(home, "dotfiles")
	if _, err := do(cfg, home, "install"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(claude, theirs); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(theirs, claude); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, file, text string }{
		{"no change", "install.yml", "runtimes:\n  claude:\n    settings: settings/claude.json\n"},
		{"a new key", "settings/claude.json", `{"model": "opus", "theme": "dark"}`},
		{"no longer planned", "install.yml", "runtimes:\n  claude:\n"},
	} {
		write(t, filepath.Join(cfg.RepoRoot, filepath.FromSlash(c.file)), c.text)
		out, err := do(cfg, home, "install", "--dry-run")
		if !errors.Is(err, errReported) {
			t.Errorf("%s: err = %v", c.name, err)
		}
		mustSay(t, c.name, out, `✗ Install would stop, something is in the way

  ✗ ~/.claude   claude   a link to ~/dotfiles, DotCrate needs a real directory

→ dotcrate import   says whose the links are
`)
		if out, err := do(cfg, home, "install"); err == nil {
			t.Errorf("%s: install ran\n%s", c.name, out)
		}
	}
}

// What the config dropped and is gone already leaves a record behind, which
// status reports and install drops. The dry run names it, so "nothing to
// change" means that install has nothing to do.
func TestDryRunNamesWhatIsAlreadyGone(t *testing.T) {
	const all = "runtimes:\n  claude:\n    agents: [aide]\n    settings: settings/claude.json\n"
	cfg, home := settingsConfig(t, `{"model": "opus", "theme": "dark"}`)
	write(t, filepath.Join(cfg.RepoRoot, "agents", "aide.md"), "---\nname: aide\ndescription: d\n---\n")
	aide, dest := filepath.Join(home, ".claude", "agents", "aide.md"), filepath.Join(home, ".claude", "settings.json")
	for _, c := range []struct {
		name, yml, fragment string
		gone                func()
		want                string
	}{
		{"a file", strings.Replace(all, "[aide]", "[]", 1), "", func() { _ = os.Remove(aide) }, "1 component\n\n  - agents/aide   claude   already gone\n"},
		{"a settings file", strings.Replace(all, "    settings: settings/claude.json\n", "", 1), "", func() { _ = os.Remove(dest) }, "2 settings\n\n  - settings.json   claude   model, already gone\n  - settings.json   claude   theme, already gone\n"},
		{"one key", all, `{"model": "opus"}`, func() { write(t, dest, `{"model": "opus"}`) }, "1 setting\n\n  - settings.json   claude   theme, already gone\n"},
	} {
		write(t, filepath.Join(cfg.RepoRoot, "install.yml"), all)
		write(t, filepath.Join(cfg.RepoRoot, "settings", "claude.json"), `{"model": "opus", "theme": "dark"}`)
		mustDo(t, cfg, home, "install")
		write(t, filepath.Join(cfg.RepoRoot, "install.yml"), c.yml)
		if c.fragment != "" {
			write(t, filepath.Join(cfg.RepoRoot, "settings", "claude.json"), c.fragment)
		}
		c.gone()
		mustSay(t, c.name, mustDo(t, cfg, home, "install", "--dry-run"), "Nothing to write, DotCrate would stop managing "+c.want+"\n→ dotcrate install\n")
		mustSay(t, c.name, mustDo(t, cfg, home, "install"), "✓ Installed, nothing to write, DotCrate stopped managing "+c.want)
		if out := mustDo(t, cfg, home, "install", "--dry-run"); !strings.HasPrefix(out, "✓ Nothing to change") {
			t.Errorf("%s: after the install, the dry run says\n%s", c.name, out)
		}
	}
}

// Install fetches a source that is out of sync first, which can change more
// than the list shows, so the dry run does not say that nothing changes.
func TestDryRunClaimsNothingAheadOfAFetch(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [alpha]\n")
	// an agent definition, since a skill that goes also changes the skill index
	source := filepath.Join(cfg.RepoRoot, "upstream", "src-a")
	if err := os.RemoveAll(source); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(source, "agents", "aide.md"), "---\nname: aide\ndescription: d\n---\n")
	if _, err := do(cfg, home, "install"); err != nil {
		t.Fatal(err)
	}
	mustSay(t, "in sync, the dry run", mustDo(t, cfg, home, "install", "--dry-run"), "✓ Nothing to change, 1 component in place\n")
	lock := filepath.Join(cfg.RepoRoot, "dotcrate.lock")
	if err := os.Rename(lock, lock+".away"); err != nil {
		t.Fatal(err)
	}
	for verb, want := range map[string]string{"install --dry-run": "✗ Install would stop, dotcrate.lock is missing", "install": "✗ Nothing installed, dotcrate.lock is missing"} {
		out, err := do(cfg, home, strings.Fields(verb)...)
		if err == nil {
			t.Errorf("without a lock, %s succeeded", verb)
		}
		mustSay(t, "without a lock, "+verb, out, want+"\n→ dotcrate update\n")
	}
	if err := os.Rename(lock+".away", lock); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(source); err != nil {
		t.Fatal(err)
	}
	mustSay(t, "ahead of a fetch, the dry run", outputOf(cfg, home, "install", "--dry-run"), `Install would fetch src-a first, only then it is clear what changes
→ dotcrate install
`)
}

// The note behind the tab holds the component's name, which is escaped too.
func TestVerboseEscapesTheComponentName(t *testing.T) {
	cfg, home := importHome(t)
	write(t, filepath.Join(cfg.RepoRoot, "skills", "a\u202eb", "SKILL.md"), "---\nname: a\ndescription: d\n---\n")
	out, _ := do(cfg, home, "install", "--dry-run", "-v") // check may refuse the name
	if strings.Contains(out, "\u202e") || !strings.Contains(out, "\t# own/a\\u202eb, selected by all\n") {
		t.Errorf("verbose dry run:\n%q", out)
	}
}

// The flag of v0.2.0 names the one that replaced it, as a removed verb does.
func TestExplainNamesItsReplacement(t *testing.T) {
	for _, args := range [][]string{{"--dry-run", "--explain"}, {"--explain", "--dry-run"}, {"--explain"}} {
		out, err := do(plan.Config{}, "", append([]string{"install"}, args...)...)
		if want := "✗ dotcrate install --explain is gone\n→ dotcrate install --dry-run --verbose\n"; err == nil || out != want {
			t.Errorf("install %v = %v\n%s", args, err, out)
		}
	}
}
