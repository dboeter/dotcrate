package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
