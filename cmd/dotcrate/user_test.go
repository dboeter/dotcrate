package main

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
		if rel == ".dotcrate/lock" || strings.HasPrefix(rel, ".dotcrate/repos/") {
			return nil
		}
		files[rel] = read(t, p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// asUser points the process at home, as a shell there would, and runs
// args as dotcrate does: config discovery, then the verb.
func asUser(t *testing.T, home string) func(args ...string) (string, error) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("AppData", filepath.Join(home, ".config"))
	t.Setenv("DOTCRATE_CONFIG", "")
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

// helloConfig writes a config with one skill to dir.
func helloConfig(t *testing.T, dir string) {
	t.Helper()
	write(t, filepath.Join(dir, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	write(t, filepath.Join(dir, "skills", "hello", "SKILL.md"), "---\nname: hello\ndescription: Says hello.\n---\n\nSay hello.\n")
}

// A fresh home: init and install write the default config directory and
// ~/.dotcrate, and a second install changes nothing.
func TestFreshInstallThenASecondChangesNothing(t *testing.T) {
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
	if !exists(filepath.Join(home, ".dotcrate", "state.json")) {
		t.Error("no state in ~/.dotcrate")
	}
}

// Each way to name a config reaches it, from discovery to a clean install.
func TestInstallFindsTheConfig(t *testing.T) {
	for _, how := range []string{"default directory", "DOTCRATE_CONFIG", "current directory"} {
		t.Run(how, func(t *testing.T) {
			home := t.TempDir()
			run := asUser(t, home)
			dir := filepath.Join(home, "elsewhere")
			switch how {
			case "DOTCRATE_CONFIG":
				t.Setenv(how, dir)
			case "current directory":
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				t.Chdir(dir)
			default:
				if !configDirIn(home) {
					return // macOS fixes the config directory
				}
				dir = filepath.Join(home, ".config", "dotcrate")
			}
			helloConfig(t, dir)
			mustRun(t, run, "install")
			mustBeClean(t, run)
			if !exists(filepath.Join(home, ".claude", "skills", "hello", "SKILL.md")) {
				t.Error("install did not place the skill")
			}
		})
	}
}
