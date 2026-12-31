package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/plan"
)

// testunstable plans one render whose renderer returns different bytes
// on every call, so the bytes apply writes never match what status
// expects. It plans only when the fixture ships its marker source.
func init() {
	calls := 0
	core.RegisterRenderer("testunstable", func(plan.Config, string, string) ([]byte, error) {
		calls++
		return fmt.Appendf(nil, "call %d\n", calls), nil
	})
	plan.RegisterPlanner("testunstable", func(cfg plan.Config, home string) ([]plan.Record, error) {
		src := filepath.Join(cfg.RepoRoot, "unstable", "src.txt")
		if _, err := os.Stat(src); err != nil {
			return nil, nil
		}
		return []plan.Record{{
			Kind:        "render",
			Owner:       "testunstable",
			Source:      src,
			Destination: filepath.Join(home, ".testrt", "unstable.txt"),
			Argument:    core.PolicyManaged,
			Renderer:    "testunstable",
		}}, nil
	})
}

func minimalRepo(t *testing.T) (plan.Config, string) {
	t.Helper()
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	write(t, filepath.Join(repo, "install.yml"), "runtimes: {}\n")
	return plan.Config{RepoRoot: repo}, home
}

// matrix: block
func TestInstallFailsWhenInstalledStateDisagreesWithPlan(t *testing.T) {
	cfg, home := minimalRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "unstable", "src.txt"), "x\n")
	_, err := do(cfg, home, "install")
	if err == nil {
		t.Fatal("install exited zero although status reports a non-OK verdict")
	}
	want := "DRIFTED|testunstable|" + filepath.Join(home, ".testrt", "unstable.txt")
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q does not name the verdict %q", err, want)
	}
}

func TestCleanInstallPassesVerification(t *testing.T) {
	cfg, home := minimalRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "skills", "alpha", "SKILL.md"),
		"---\nname: alpha\ndescription: alpha\n---\n")
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	mustSay(t, "install", mustDo(t, cfg, home, "install"), "✓ Installed, 1 component changed\n\n  + skills/alpha   claude\n")
	if !exists(filepath.Join(home, ".claude", "skills", "alpha", "SKILL.md")) {
		t.Fatal("install placed nothing")
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	return capture(t, &os.Stdout, fn)
}

// capture returns what fn writes to f, which is os.Stdout or os.Stderr. It
// reads while fn runs, because a full pipe blocks fn, and on Windows a pipe
// holds only about 4 KB.
func capture(t *testing.T, f **os.File, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := *f
	*f = w
	defer func() { *f = orig }()
	out := make(chan string)
	go func() {
		data, err := io.ReadAll(r)
		if err != nil {
			t.Error(err)
		}
		out <- string(data)
	}()
	fn()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return <-out
}

// noWrite takes the write access from a directory that it makes.
func noWrite(t *testing.T, dir string) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("this user can write in every directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}

// An install that fails says what it did before that, with the note on it: a
// later install does not change that file again, so it does not say it.
// matrix: block
func TestInstallThatStopsHalfwaySaysWhatItDid(t *testing.T) {
	cfg, home := minimalRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "HOOK.md"), codexStop)
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "g.sh"), "exit 0\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "tidy", "SKILL.md"), skillText("tidy"))
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  codex:\n    hooks: all\n  opencode:\n    skills: all\n")
	noWrite(t, filepath.Join(home, ".config", "opencode", "skills"))
	out, err := do(cfg, home, "install")
	if err == nil {
		t.Error("the install succeeded")
	}
	mustSay(t, "install", out, `✗ Install stopped halfway, 1 component changed

  ✗ mkdir ~/.config/opencode/skills/tidy: permission denied

  + hooks/guard   codex

  ! ~/.codex/hooks.json changed; Codex skips a new or changed hook until you trust it: run /hooks in Codex

→ dotcrate install   does the rest, once that is solved
`)
	// nothing is written before the second one fails
	out, _ = do(cfg, home, "install")
	mustSay(t, "a second install", out, "✗ Nothing installed, mkdir ~/.config/opencode/skills/tidy: permission denied\n")
}

// An install that another one keeps waiting wrote nothing.
func TestInstallThatCannotStartWroteNothing(t *testing.T) {
	cfg, home := minimalRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "skills", "tidy", "SKILL.md"), skillText("tidy"))
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	mustDo(t, cfg, home, "install")
	release, err := flock.Acquire(filepath.Join(core.StateDir(home), "lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	for verb, starts := range map[string]string{"install": "✗ Nothing installed, lock held by ", "uninstall": "✗ Nothing removed, lock held by "} {
		write(t, filepath.Join(cfg.RepoRoot, "skills", "tidy", "SKILL.md"), skillText("tidy")+verb)
		out, err := do(cfg, home, verb)
		if err == nil || !strings.HasPrefix(out, starts) || strings.Count(out, "\n") != 1 {
			t.Errorf("%s: %v\n%s", verb, err, out)
		}
	}
}

// An uninstall that fails says the same.
func TestUninstallThatStopsHalfwaySaysWhatItDid(t *testing.T) {
	cfg, home := minimalRepo(t)
	for _, name := range []string{"one", "two"} {
		write(t, filepath.Join(cfg.RepoRoot, "skills", name, "SKILL.md"), skillText(name))
	}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	mustDo(t, cfg, home, "install")
	noWrite(t, filepath.Join(home, ".claude", "skills", "one"))
	out, err := do(cfg, home, "uninstall")
	if err == nil {
		t.Error("the uninstall succeeded")
	}
	mustSay(t, "uninstall", out, `✗ Uninstall stopped halfway, 1 component removed

  ✗ remove ~/.claude/skills/one/SKILL.md: permission denied

  - skills/two   claude

→ dotcrate uninstall   does the rest, once that is solved
`)
}
