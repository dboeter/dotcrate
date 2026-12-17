package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/plan"
)

var (
	legacyHeader = regexp.MustCompile(`(?m)^-- (.+?)( \(no final newline\))? --\n`)
	legacyHash   = regexp.MustCompile(`\{\{SHA256 (.+?\}\])\}\}`)
)

// legacyInstall unpacks testdata/legacy/install.txtar into a new home:
// what a rig from before the DotCrate rename left behind
// (docs/plans/dotcrate-upgrade.md). capture.sh beside it documents the
// placeholders.
func legacyInstall(t *testing.T) (plan.Config, string) {
	t.Helper()
	home := t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, ".config", "rig")}
	// the snapshot directory's name comes from the config's resolved path
	if err := os.MkdirAll(cfg.RepoRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	key := filepath.Base(core.SnapshotDir(home, cfg.RepoRoot))
	slashHome := filepath.ToSlash(home)
	// backups mirror the destination, a volume's colon dropped (core.backupDir)
	backupHome := strings.TrimLeft(strings.Replace(slashHome, ":", "", 1), "/")

	archive := read(t, filepath.Join("testdata", "legacy", "install.txtar"))
	heads := legacyHeader.FindAllStringSubmatchIndex(archive, -1)
	if len(heads) == 0 {
		t.Fatal("install.txtar holds no files")
	}
	for i, h := range heads {
		end := len(archive)
		if i+1 < len(heads) {
			end = heads[i+1][0]
		}
		name, body := archive[h[2]:h[3]], archive[h[1]:end]
		if h[4] >= 0 {
			body = strings.TrimSuffix(body, "\n")
		}
		name = strings.NewReplacer("{{HOME}}", backupHome, "{{CONFIGKEY}}", key).Replace(name)
		body = strings.ReplaceAll(body, "{{HOME}}", slashHome)
		body = legacyHash.ReplaceAllStringFunc(body, func(m string) string {
			sum := sha256.Sum256([]byte(legacyHash.FindStringSubmatch(m)[1]))
			return hex.EncodeToString(sum[:])
		})
		if name == ".downhaul/state.json" {
			body = nativeStatePaths(t, body)
		}
		write(t, filepath.Join(home, filepath.FromSlash(name)), body)
	}
	return cfg, home
}

// nativeStatePaths gives the state's destinations this system's separators.
func nativeStatePaths(t *testing.T, body string) string {
	t.Helper()
	var st struct {
		Entries map[string]json.RawMessage `json:"entries"`
	}
	if err := json.Unmarshal([]byte(body), &st); err != nil {
		t.Fatal(err)
	}
	native := map[string]json.RawMessage{}
	for dest, e := range st.Entries {
		native[filepath.FromSlash(dest)] = e
	}
	st.Entries = native
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// homeFiles reads every file under home but the locks, by relative path.
func homeFiles(t *testing.T, home string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(home, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(home, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		for _, dir := range []string{".downhaul", ".dotcrate"} {
			if rel == dir+"/lock" || strings.HasPrefix(rel, dir+"/repos/") {
				return nil
			}
		}
		files[rel] = read(t, p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// The captured installation is clean, and installing it again changes no
// file: not a pin, an approval, a backup or a runtime's settings.
func TestLegacyInstallIsCleanAndASecondInstallChangesNothing(t *testing.T) {
	cfg, home := legacyInstall(t)
	t.Setenv("PATH", t.TempDir()) // no git or vendir: nothing is fetched
	before := homeFiles(t, home)
	for _, step := range []string{"as captured", "after install"} {
		var err error
		if out := captureStdout(t, func() { err = strictStatus(cfg, home) }); err != nil || out != "" {
			t.Fatalf("status --strict %s: %v\n%s", step, err, out)
		}
		if step == "after install" {
			break
		}
		captureStdout(t, func() { err = commands["install"](cfg, home) })
		if err != nil {
			t.Fatal(err)
		}
	}
	if exists(filepath.Join(home, ".dotcrate")) {
		t.Error("a second state directory appeared beside rig's")
	}
	if after := homeFiles(t, home); !maps.Equal(before, after) {
		for p := range after {
			if before[p] != after[p] {
				t.Errorf("install changed %s", p)
			}
		}
		for p := range before {
			if _, ok := after[p]; !ok {
				t.Errorf("install removed %s", p)
			}
		}
	}
}

// The managed hook is registered once and its command runs its script.
func TestLegacyInstallHookRunsOnce(t *testing.T) {
	_, home := legacyInstall(t)
	stop := decodeFile(t, filepath.Join(home, ".claude", "settings.json"))["hooks"].(map[string]any)["Stop"].([]any)
	if len(stop) != 1 {
		t.Fatalf("Stop has %d entries, want 1", len(stop))
	}
	handlers := stop[0].(map[string]any)["hooks"].([]any)
	if len(handlers) != 1 {
		t.Fatalf("Stop has %d handlers, want 1", len(handlers))
	}
	if runtime.GOOS == "windows" {
		return // a bare `bash` there may be WSL's, which has another home
	}
	run := exec.Command("sh", "-c", handlers[0].(map[string]any)["command"].(string))
	run.Env = append(os.Environ(), "HOME="+home)
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("hook: %v\n%s", err, out)
	}
	if got := read(t, filepath.Join(home, "mark.log")); got != "ran\n" {
		t.Fatalf("mark.log = %q, want one run", got)
	}
}

// The backup taken over the user's own file is found and restored.
func TestLegacyInstallBackupRestores(t *testing.T) {
	cfg, home := legacyInstall(t)
	dest := filepath.Join(home, ".claude", "CLAUDE.md")
	gens, err := core.Backups(home, dest)
	if err != nil || len(gens) != 1 {
		t.Fatalf("backups: %v, %v; want one", gens, err)
	}
	if _, err := core.Restore(cfg.RepoRoot, home, dest, filepath.Base(gens[0])); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dest); got != "Notes from before rig.\n" {
		t.Fatalf("restored %q", got)
	}
}

// Uninstall removes what rig placed and leaves the user's own settings,
// files, backups and config.
func TestLegacyInstallUninstallKeepsUnrelatedState(t *testing.T) {
	cfg, home := legacyInstall(t)
	before := homeFiles(t, home)
	var err error
	captureStdout(t, func() { err = commands["uninstall"](cfg, home) })
	if err != nil {
		t.Fatal(err)
	}
	after := homeFiles(t, home)
	for _, gone := range []string{
		".claude/CLAUDE.md", ".claude/hooks/mark/mark.sh", ".claude/skills/hello/SKILL.md",
		".claude/skills/greet/SKILL.md", ".codex/skills/hello/SKILL.md",
	} {
		if _, ok := after[gone]; ok {
			t.Errorf("uninstall left %s", gone)
		}
	}
	for p, was := range before {
		kept := p == ".claude/skills/mine/SKILL.md" || strings.HasPrefix(p, ".config/rig/") || strings.HasPrefix(p, ".downhaul/backups/")
		if kept && after[p] != was {
			t.Errorf("uninstall changed %s", p)
		}
	}
	got := decodeFile(t, filepath.Join(home, ".claude", "settings.json"))
	hooks, _ := got["hooks"].(map[string]any)
	env, _ := got["env"].(map[string]any)
	if got["model"] != "opus" || env["MINE"] != "keep" || hooks["SessionStart"] == nil {
		t.Errorf("uninstall lost the user's settings: %v", got)
	}
	if got["cleanupPeriodDays"] != nil || env["SHARED"] != nil || hooks["Stop"] != nil {
		t.Errorf("uninstall left rig's settings: %v", got)
	}
	want := "# my own comment\nmodel = \"gpt-5\"\n\n[projects.\"/work/app\"]\ntrust_level = \"trusted\"\n"
	if codex := after[".codex/config.toml"]; strings.TrimSpace(codex) != strings.TrimSpace(want) {
		t.Errorf("config.toml after uninstall:\n%s", codex)
	}
}

// asUser points the process at home, as a shell there would, and runs
// args as dotcrate does: config discovery, conflict checks, then the verb.
func asUser(t *testing.T, home string) func(args ...string) (string, error) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("AppData", filepath.Join(home, ".config"))
	t.Setenv("DOTCRATE_CONFIG", "")
	t.Setenv("RIG_CONFIG", "")
	t.Setenv("PATH", t.TempDir()) // no git or vendir
	t.Chdir(t.TempDir())
	return func(args ...string) (string, error) {
		t.Helper()
		run, verb, arg, err := route(append([]string{"dotcrate"}, args...), false)
		if run == nil {
			t.Fatalf("route %v: %v", args, err)
		}
		out := captureStdout(t, func() { _, err = runResolved(run, verb, arg) })
		return out, err
	}
}

func mustRun(t *testing.T, run func(...string) (string, error), args ...string) {
	t.Helper()
	if out, err := run(args...); err != nil {
		t.Fatalf("dotcrate %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func mustBeClean(t *testing.T, run func(...string) (string, error)) {
	t.Helper()
	if out, err := run("status", "--strict"); err != nil || out != "" {
		t.Fatalf("status --strict: %v\n%s", err, out)
	}
}

// configDirIn reports whether os.UserConfigDir follows the environment
// asUser sets; on macOS it does not need to.
func configDirIn(home string) bool {
	dir, err := os.UserConfigDir()
	return err == nil && dir == filepath.Join(home, ".config")
}

// A fresh home gets the new names only.
func TestFreshInstallUsesOnlyTheNewNames(t *testing.T) {
	home := t.TempDir()
	run := asUser(t, home)
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	mustRun(t, run, "init")
	write(t, filepath.Join(cfgDir, "dotcrate", "skills", "hello", "SKILL.md"), "---\nname: hello\ndescription: Says hello.\n---\n\nSay hello.\n")
	mustRun(t, run, "install")
	mustBeClean(t, run)
	before := homeFiles(t, home)
	mustRun(t, run, "install")
	if !maps.Equal(before, homeFiles(t, home)) {
		t.Error("a second install changed a file")
	}
	for _, old := range []string{filepath.Join(home, ".downhaul"), filepath.Join(cfgDir, "rig")} {
		if exists(old) {
			t.Errorf("a fresh install created %s", old)
		}
	}
	if !exists(filepath.Join(home, ".dotcrate", "state.json")) {
		t.Error("no state in ~/.dotcrate")
	}
}

// Each way a rig installation can be reached works, and changes nothing.
// matrix: proceed
func TestLegacyInstallIsFoundWhereItIs(t *testing.T) {
	for _, how := range []string{"default directory", "RIG_CONFIG", "DOTCRATE_CONFIG", "current directory", "moved to the new default"} {
		t.Run(how, func(t *testing.T) {
			cfg, home := legacyInstall(t)
			run := asUser(t, home)
			switch how {
			case "RIG_CONFIG", "DOTCRATE_CONFIG":
				t.Setenv(how, cfg.RepoRoot)
			case "current directory":
				t.Chdir(cfg.RepoRoot)
			default:
				if !configDirIn(home) {
					return // macOS fixes the config directory
				}
			}
			if how == "moved to the new default" {
				if err := os.Rename(cfg.RepoRoot, filepath.Join(home, ".config", "dotcrate")); err != nil {
					t.Fatal(err)
				}
			}
			before := homeFiles(t, home)
			mustBeClean(t, run)
			mustRun(t, run, "install")
			mustBeClean(t, run)
			if !maps.Equal(before, homeFiles(t, home)) {
				t.Error("install changed a file")
			}
			if exists(filepath.Join(home, ".dotcrate")) {
				t.Error("a second state directory appeared")
			}
		})
	}
}

// Every conflict stops every verb before a write.
// matrix: block
func TestConflictsBetweenOldAndNewStopEveryVerb(t *testing.T) {
	conflicts := map[string]struct {
		set  func(t *testing.T, repo, home string)
		want string
	}{
		"two state directories": {func(t *testing.T, _, home string) {
			write(t, filepath.Join(home, ".dotcrate", "state.json"), "{}")
		}, "two install records"},
		"two lock files": {func(t *testing.T, repo, _ string) {
			write(t, filepath.Join(repo, "dotcrate.lock"), read(t, filepath.Join(repo, "downhaul.lock")))
		}, "holds both"},
		"a new ledger beside the old lock": {func(t *testing.T, repo, _ string) {
			write(t, filepath.Join(repo, "dotcrate.vetted"), "")
		}, "holds both"},
		"two variables": {func(t *testing.T, repo, home string) {
			other := filepath.Join(home, "other")
			write(t, filepath.Join(other, "install.yml"), "runtimes: {}\n")
			t.Setenv("DOTCRATE_CONFIG", other)
		}, "different configs"},
	}
	verbs := [][]string{{"check"}, {"status"}, {"status", "--strict"}, {"install", "--dry-run"}, {"install"}, {"update"}, {"review"}, {"uninstall"}}
	for name, c := range conflicts {
		t.Run(name, func(t *testing.T) {
			cfg, home := legacyInstall(t)
			run := asUser(t, home)
			t.Setenv("RIG_CONFIG", cfg.RepoRoot)
			c.set(t, cfg.RepoRoot, home)
			before := homeFiles(t, home)
			for _, v := range verbs {
				if _, err := run(v...); err == nil || !strings.Contains(err.Error(), c.want) {
					t.Errorf("%v: err = %v, want %q", v, err, c.want)
				}
			}
			if !maps.Equal(before, homeFiles(t, home)) {
				t.Error("a refused verb changed a file")
			}
		})
	}
}

// The documented way out of two state directories: move one away and
// install. Both ways leave a clean installation with one hook.
func TestTwoStateDirectoriesAreRecoverable(t *testing.T) {
	for _, drop := range []string{".downhaul", ".dotcrate"} {
		t.Run("without "+drop, func(t *testing.T) {
			cfg, home := legacyInstall(t)
			run := asUser(t, home)
			t.Setenv("DOTCRATE_CONFIG", cfg.RepoRoot)
			write(t, filepath.Join(home, ".dotcrate", "state.json"), "{}")
			if err := os.Rename(filepath.Join(home, drop), filepath.Join(t.TempDir(), "kept")); err != nil {
				t.Fatal(err)
			}
			mustRun(t, run, "install")
			mustBeClean(t, run)
			stop := decodeFile(t, filepath.Join(home, ".claude", "settings.json"))["hooks"].(map[string]any)["Stop"].([]any)
			if len(stop) != 1 {
				t.Errorf("Stop has %d entries, want 1", len(stop))
			}
		})
	}
}

// dotcrate waits on the lock a rig process holds: both use one file.
func TestLegacyInstallSharesRigsMachineLock(t *testing.T) {
	cfg, home := legacyInstall(t)
	release, err := flock.Acquire(filepath.Join(home, ".downhaul", "lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	captureStdout(t, func() { err = commands["install"](cfg, home) })
	if err == nil {
		t.Fatal("install ran while rig's machine lock was held")
	}
}
