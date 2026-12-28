package main

import (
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
// would refuse the config.
func TestDryRunNamesAFetchThePlanWaitsOn(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [alpha, gamma]\n")
	if err := os.RemoveAll(filepath.Join(cfg.RepoRoot, "upstream", "src-a")); err != nil {
		t.Fatal(err)
	}
	var err error
	captureStdout(t, func() { err = dryRun(t)(cfg, home) })
	if err == nil || !strings.Contains(err.Error(), "cannot show the plan before install fetches upstream/src-a") {
		t.Fatalf("err = %v, want the fetch the plan waits on", err)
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
	var err error
	out := captureStdout(t, func() { err = dryRun(t)(cfg, home) })
	if err != nil {
		t.Fatal(err)
	}
	want := "files\n" +
		"  + " + filepath.Join(home, ".dotcrate", "skill-index.txt") + " (dotcrate's own list of your skills)\n" +
		"settings " + dest + "\n" +
		"  + /model = \"opus\"\n" +
		"  ~ /theme = \"light\" -> \"dark\" (overwrites a local edit, after a backup)\n"
	if out != want {
		t.Fatalf("dry run output:\n%s\nwant:\n%s", out, want)
	}
	if read(t, dest) != `{"theme": "light", "trust": true}` {
		t.Fatal("the dry run wrote the settings file")
	}

	// installed, then the fragment drops a key and changes another
	if err := commands["install"](cfg, home); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(cfg.RepoRoot, "settings", "claude.json"), `{"model": "sonnet"}`)
	out = captureStdout(t, func() { err = dryRun(t)(cfg, home) })
	if err != nil {
		t.Fatal(err)
	}
	want = "settings " + dest + "\n" +
		"  ~ /model = \"opus\" -> \"sonnet\"\n" +
		"  - /theme (was \"dark\")\n"
	if out != want {
		t.Fatalf("dry run output:\n%s\nwant:\n%s", out, want)
	}
}

// The dry run lists each file that install changes and no other, and install
// then reports the ones whose content dotcrate did not write.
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
	if out, err := stdoutOf(t, func() error { return runInstall(cfg, home) }); err != nil || out != "" {
		t.Fatalf("first install: %v\n%s", err, out)
	}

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
	// a file name must not change what the terminal shows of the lines around it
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

	out, err := stdoutOf(t, func() error { return dryRunCommand(false)(cfg, home) })
	want := "files\n" +
		"  ~ " + filepath.Join(home, ".dotcrate", "skill-index.txt") + " (dotcrate's own list of your skills)\n" +
		"  ~ " + installed("changed") + "\n" +
		"  ~ " + installed("edited") + " (overwrites a local edit, after a backup)\n" +
		"  ~ " + installed("linked") + " (replaces a link to " + theirs + ", which stays unchanged)\n" +
		"  ~ " + installed("mine") + " (overwrites a file dotcrate has no record of placing, after a backup)\n" +
		"  ~ " + shownOdd + " (overwrites a file dotcrate has no record of placing, after a backup)\n" +
		"  + " + installed("new") + "\n" +
		"  ! " + installed("dropped-edited") + " left in place (it was edited since an install placed it)\n" +
		"  - " + installed("dropped") + "\n"
	if err != nil || out != want {
		t.Errorf("dry run = %v\n%s\nwant:\n%s", err, out, want)
	}

	out, err = stdoutOf(t, func() error { return runInstall(cfg, home) })
	want = "OVERWROTE " + installed("edited") + " (backed up)\n" +
		"OVERWROTE " + installed("linked") + " (a link to " + theirs + ", which is unchanged)\n" +
		"OVERWROTE " + installed("mine") + " (backed up)\n" +
		"OVERWROTE " + shownOdd + " (backed up)\n" +
		"DRIFTED " + installed("dropped-edited") + " left in place (backed up)\n"
	if err != nil || out != want {
		t.Errorf("install = %v\n%s\nwant:\n%s", err, out, want)
	}

	out, err = stdoutOf(t, func() error { return dryRunCommand(false)(cfg, home) })
	if err != nil || out != "no changes\n" {
		t.Errorf("after the install, the dry run = %v\n%s", err, out)
	}

	// --verbose adds the plan: every managed file, where it comes from and why
	// it is selected. The odd name is escaped there too, the tab is not.
	out, err = stdoutOf(t, func() error { return dryRunCommand(true)(cfg, home) })
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	oddLine := "render|claude|" + filepath.Join(filepath.Dir(source("mine")), `a\u202eb.md`) + "|" + shownOdd + "|managed\t# own/mine, selected by all"
	if err != nil || len(lines) != 10 || lines[8] != "" || lines[9] != "no changes" || !slices.Contains(lines, oddLine) ||
		!slices.Contains(lines, "render|claude|"+source("same")+"|"+installed("same")+"|managed\t# own/same, selected by all") {
		t.Errorf("verbose dry run = %v\n%s\nwant every managed file, among them:\n%s", err, out, oddLine)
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

	out, err := stdoutOf(t, func() error { return dryRunCommand(false)(cfg, home) })
	want := "files\n" +
		"  ~ " + index + " (overwrites a local edit, after a backup)\n" +
		"  + " + placed + "\n" +
		"  ~ " + installed("dead") + " (replaces a link to " + gone + ", which does not exist)\n" +
		"  ! " + installed("dropped") + " left in place (something that dotcrate did not place is there: a link, a directory or a special file)\n" +
		"  - " + rule + " (after a backup: it was edited since an install placed it, and a file with another name replaces it)\n"
	if err != nil || out != want {
		t.Errorf("dry run = %v\n%s\nwant:\n%s", err, out, want)
	}

	out, err = stdoutOf(t, func() error { return runInstall(cfg, home) })
	want = "OVERWROTE " + index + " (backed up)\n" +
		"OVERWROTE " + installed("dead") + " (a link to " + gone + ", which does not exist)\n" +
		"DRIFTED " + installed("dropped") + " left in place (a symlink dotcrate did not place)\n" +
		"DRIFTED " + rule + " removed (backed up); the installed file that replaces it has another name\n"
	if err != nil || out != want {
		t.Errorf("install = %v\n%s\nwant:\n%s", err, out, want)
	}
}

// A settings file install cannot merge fails the dry run as install
// would refuse it, after the file and the reason are printed.
// matrix: block
func TestDryRunRefusesAnUnmergeableSettingsFile(t *testing.T) {
	cfg, home := settingsConfig(t, `{"model": "opus"}`)
	write(t, filepath.Join(home, ".claude", "settings.json"), `{not json`)
	var err error
	out := captureStdout(t, func() { err = dryRun(t)(cfg, home) })
	if err == nil || !strings.HasPrefix(err.Error(), "install would refuse:") || !strings.Contains(err.Error(), "not valid JSON") {
		t.Fatalf("err = %v, want install would refuse on the malformed file", err)
	}
	if !strings.Contains(out, "settings "+filepath.Join(home, ".claude", "settings.json")+"\n  ! cannot merge: ") {
		t.Fatalf("dry run output:\n%s\nwant the file and the reason", out)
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
	var err error
	out := captureStdout(t, func() { err = commands["install"](cfg, home) })
	if err == nil || !strings.Contains(out+err.Error(), "vendored file under upstream/") {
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
	var err error
	out := captureStdout(t, func() { err = dryRun(t)(cfg, home) })
	if err == nil || !strings.Contains(err.Error(), "secret-shaped") || !strings.Contains(err.Error(), "exclude it for this runtime") {
		t.Fatalf("dry run err = %v, output:\n%s", err, out)
	}
	out = captureStdout(t, func() { err = runCheck(cfg, home) })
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
	out, err := stdoutOf(t, func() error { return dryRunCommand(false)(cfg, home) })
	if err == nil || !strings.Contains(err.Error(), "install would refuse: ") || !strings.Contains(err.Error(), at) || !strings.Contains(out, "\n  ! "+at+" stops the install: ") {
		t.Errorf("dry run = %v\n%s", err, out)
	}
	if err := runInstall(cfg, home); err == nil {
		t.Error("install ran")
	}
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
	out, err := stdoutOf(t, func() error { return dryRunCommand(false)(cfg, home) })
	want := "  ! " + at + " stops the install: it is a link to " + theirs + "; replace it with a real directory first\n"
	if err == nil || strings.Count(out, "stops the install") != 1 || !strings.Contains(out, want) {
		t.Errorf("dry run = %v\n%s\nwant once:\n%s", err, out, want)
	}
}

// A settings file below a linked directory stops install too. The dry run
// names it instead of keys that install never writes, or "no changes".
func TestDryRunNamesALinkAboveASettingsFile(t *testing.T) {
	cfg, home := settingsConfig(t, `{"model": "opus"}`)
	claude, theirs := filepath.Join(home, ".claude"), filepath.Join(home, "dotfiles")
	if err := runInstall(cfg, home); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(claude, theirs); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(theirs, claude); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(claude, "settings.json")
	for _, c := range []struct{ name, file, text, note string }{
		{"no change", "install.yml", "runtimes:\n  claude:\n    settings: settings/claude.json\n", ""},
		{"a new key", "settings/claude.json", `{"model": "opus", "theme": "dark"}`, ""},
		{"no longer planned", "install.yml", "runtimes:\n  claude:\n", " (no longer planned: install removes its owned keys)"},
	} {
		write(t, filepath.Join(cfg.RepoRoot, filepath.FromSlash(c.file)), c.text)
		out, err := stdoutOf(t, func() error { return dryRunCommand(false)(cfg, home) })
		reason := claude + " is a symlink to " + theirs + "; replace it with a real directory before dotcrate manages " + dest + " (core.md §Recovery, handover)"
		if err == nil || err.Error() != "install would refuse: "+reason {
			t.Errorf("%s: err = %v", c.name, err)
		}
		if want := "settings " + dest + c.note + "\n  ! cannot merge: " + reason + "\n"; out != want {
			t.Errorf("%s: the dry run prints\n%swant\n%s", c.name, out, want)
		}
		if err := runInstall(cfg, home); err == nil {
			t.Errorf("%s: install ran", c.name)
		}
	}
}

// What the config dropped and is gone already leaves a record behind, which
// status reports and install drops. The dry run names it, so "no changes"
// means that install has nothing to do.
func TestDryRunNamesWhatIsAlreadyGone(t *testing.T) {
	const all = "runtimes:\n  claude:\n    agents: [aide]\n    settings: settings/claude.json\n"
	cfg, home := settingsConfig(t, `{"model": "opus", "theme": "dark"}`)
	write(t, filepath.Join(cfg.RepoRoot, "agents", "aide.md"), "---\nname: aide\ndescription: d\n---\n")
	aide, dest := filepath.Join(home, ".claude", "agents", "aide.md"), filepath.Join(home, ".claude", "settings.json")
	for _, c := range []struct {
		name, yml, fragment string
		gone                func()
		want                []string
	}{
		{"a file", strings.Replace(all, "[aide]", "[]", 1), "", func() { _ = os.Remove(aide) }, []string{aide}},
		{"a settings file", strings.Replace(all, "    settings: settings/claude.json\n", "", 1), "", func() { _ = os.Remove(dest) }, []string{dest + "#/model", dest + "#/theme"}},
		{"one key", all, `{"model": "opus"}`, func() { write(t, dest, `{"model": "opus"}`) }, []string{dest + "#/theme"}},
	} {
		write(t, filepath.Join(cfg.RepoRoot, "install.yml"), all)
		write(t, filepath.Join(cfg.RepoRoot, "settings", "claude.json"), `{"model": "opus", "theme": "dark"}`)
		if err := runInstall(cfg, home); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(cfg.RepoRoot, "install.yml"), c.yml)
		if c.fragment != "" {
			write(t, filepath.Join(cfg.RepoRoot, "settings", "claude.json"), c.fragment)
		}
		c.gone()
		out, err := stdoutOf(t, func() error { return dryRunCommand(false)(cfg, home) })
		want := "already gone (install only drops dotcrate's record of it)\n  - " + strings.Join(c.want, "\n  - ") + "\n"
		if err != nil || out != want {
			t.Errorf("%s: dry run = %v\n%s\nwant:\n%s", c.name, err, out, want)
		}
		if err := runInstall(cfg, home); err != nil {
			t.Fatal(err)
		}
		if out, err := stdoutOf(t, func() error { return dryRunCommand(false)(cfg, home) }); err != nil || out != "no changes\n" {
			t.Errorf("%s: after the install, the dry run = %v\n%s", c.name, err, out)
		}
	}
}

// Install fetches a source that is out of sync first, which can change more
// than the list shows, so the dry run does not say "no changes".
func TestDryRunClaimsNothingAheadOfAFetch(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [alpha]\n")
	// an agent definition, since a skill that goes also changes the skill index
	source := filepath.Join(cfg.RepoRoot, "upstream", "src-a")
	if err := os.RemoveAll(source); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(source, "agents", "aide.md"), "---\nname: aide\ndescription: d\n---\n")
	if err := runInstall(cfg, home); err != nil {
		t.Fatal(err)
	}
	if out, err := stdoutOf(t, func() error { return dryRunCommand(false)(cfg, home) }); err != nil || out != "no changes\n" {
		t.Fatalf("in sync, the dry run = %v\n%s", err, out)
	}
	lock := filepath.Join(cfg.RepoRoot, "dotcrate.lock")
	if err := os.Rename(lock, lock+".away"); err != nil {
		t.Fatal(err)
	}
	if out, err := stdoutOf(t, func() error { return dryRunCommand(false)(cfg, home) }); err == nil || out != "" {
		t.Errorf("without a lock, the dry run = %v\n%s", err, out)
	}
	if err := os.Rename(lock+".away", lock); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(source); err != nil {
		t.Fatal(err)
	}
	if out, _ := stdoutOf(t, func() error { return dryRunCommand(false)(cfg, home) }); out != "" {
		t.Errorf("ahead of a fetch, the dry run prints\n%s", out)
	}
}

// The note behind the tab holds the component's name, which is escaped too.
func TestVerboseEscapesTheComponentName(t *testing.T) {
	cfg, home := importHome(t)
	write(t, filepath.Join(cfg.RepoRoot, "skills", "a\u202eb", "SKILL.md"), "---\nname: a\ndescription: d\n---\n")
	out, _ := stdoutOf(t, func() error { return dryRunCommand(true)(cfg, home) }) // check may refuse the name
	if strings.Contains(out, "\u202e") || !strings.Contains(out, "\t# own/a\\u202eb, selected by all\n") {
		t.Errorf("verbose dry run:\n%q", out)
	}
}

// The flag of v0.2.0 names the one that replaced it, as a removed verb does.
func TestExplainNamesItsReplacement(t *testing.T) {
	for _, args := range [][]string{{"--dry-run", "--explain"}, {"--explain", "--dry-run"}, {"--explain"}} {
		run, _, _, err := route(append([]string{"dotcrate", "install"}, args...), false)
		if want := "install --explain is gone: use dotcrate install --dry-run --verbose"; run != nil || err == nil || err.Error() != want {
			t.Errorf("install %v = %v, want %q", args, err, want)
		}
	}
}
