package main

import (
	"os"
	"path/filepath"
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

// The dry run shows, under the plan, which owned settings values install
// would add, change and remove, not only the merge record's line.
func TestDryRunShowsOwnedSettingsChanges(t *testing.T) {
	cfg, home := settingsConfig(t, `{"model": "opus", "theme": "dark"}`)
	dest := filepath.Join(home, ".claude", "settings.json")
	write(t, dest, `{"theme": "light", "trust": true}`)
	var err error
	out := captureStdout(t, func() { err = dryRun(t)(cfg, home) })
	if err != nil {
		t.Fatal(err)
	}
	want := "settings " + dest + "\n" +
		"  + /model = \"opus\"\n" +
		"  ~ /theme = \"light\" -> \"dark\" (overwrites a local edit, after a backup)\n"
	if !strings.HasSuffix(out, want) {
		t.Fatalf("dry run output:\n%s\nwant it to end with:\n%s", out, want)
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
	if !strings.HasSuffix(out, want) {
		t.Fatalf("dry run output:\n%s\nwant it to end with:\n%s", out, want)
	}
}

// The dry run names each existing file that install changes, and install
// then reports the ones whose content dotcrate did not write. A new file
// and one that stays as it is have only their line of the plan.
func TestDryRunNamesTheExistingFilesInstallChanges(t *testing.T) {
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
	want := "changes to existing files\n" + // but not dotcrate's own skill index, which changes too
		"  ~ " + installed("changed") + "\n" +
		"  ~ " + installed("edited") + " (overwrites a local edit, after a backup)\n" +
		"  ~ " + installed("linked") + " (replaces a link to " + theirs + ", which stays unchanged)\n" +
		"  ~ " + installed("mine") + " (overwrites a file dotcrate has no record of placing, after a backup)\n" +
		"  ~ " + shownOdd + " (overwrites a file dotcrate has no record of placing, after a backup)\n" +
		"  ! " + installed("dropped-edited") + " left in place (it was edited since an install placed it)\n" +
		"  - " + installed("dropped") + "\n"
	if err != nil || !strings.HasSuffix(out, want) {
		t.Errorf("dry run = %v\n%s\nwant it to end with:\n%s", err, out, want)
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
	if err != nil || strings.Contains(out, "existing files") {
		t.Errorf("after the install, the dry run = %v\n%s", err, out)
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
	var rule string
	for i, r := range records {
		if r.Owner == "antigravity" {
			rule = filepath.Join(filepath.Dir(r.Destination), "earlier.md")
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
	want := "changes to existing files\n" +
		"  ~ " + index + " (overwrites a local edit, after a backup)\n" +
		"  ~ " + installed("dead") + " (replaces a link to " + gone + ", which does not exist)\n" +
		"  ! " + installed("dropped") + " left in place (something that dotcrate did not place is there: a link, a directory or a special file)\n" +
		"  - " + rule + " (after a backup: it was edited since an install placed it, and a file with another name replaces it)\n"
	if err != nil || !strings.HasSuffix(out, want) {
		t.Errorf("dry run = %v\n%s\nwant it to end with:\n%s", err, out, want)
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
// would refuse it, after the plan and the reason are printed.
// matrix: block
func TestDryRunRefusesAnUnmergeableSettingsFile(t *testing.T) {
	cfg, home := settingsConfig(t, `{"model": "opus"}`)
	write(t, filepath.Join(home, ".claude", "settings.json"), `{not json`)
	var err error
	out := captureStdout(t, func() { err = dryRun(t)(cfg, home) })
	if err == nil || !strings.HasPrefix(err.Error(), "install would refuse:") || !strings.Contains(err.Error(), "not valid JSON") {
		t.Fatalf("err = %v, want install would refuse on the malformed file", err)
	}
	if !strings.Contains(out, "merge|claude|") || !strings.Contains(out, "  ! cannot merge: ") {
		t.Fatalf("dry run output:\n%s\nwant the plan and the reason", out)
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

// What stops install at a destination stops the dry run too, after the plan.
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
	if err == nil || !strings.Contains(err.Error(), "install would refuse: ") || !strings.Contains(err.Error(), at) || !strings.Contains(out, "|"+at+"|") {
		t.Errorf("dry run = %v\n%s", err, out)
	}
	if err := runInstall(cfg, home); err == nil {
		t.Error("install ran")
	}
}
