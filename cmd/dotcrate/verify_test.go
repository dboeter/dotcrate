package main

import (
	"errors"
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
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "HOOK.md"), codexStop)
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "g.sh"), "exit 0\n")
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  codex:\n    hooks: all\n")
	out, err := do(cfg, home, "install")
	if err == nil {
		t.Fatal("install exited zero although status reports a non-OK verdict")
	}
	want := "DRIFTED|testunstable|" + filepath.Join(home, ".testrt", "unstable.txt")
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q does not name the verdict %q", err, want)
	}
	// all is written, so nothing stopped halfway
	const head = "✗ Installed, but 1 file is not as planned\n\n  ✗ ~/.testrt/unstable.txt\n\n"
	const next = "\n→ dotcrate status   says what differs\n"
	mustSay(t, "install", out, head+`  + hooks/guard              codex
  + ~/.testrt/unstable.txt   testunstable

  ! ~/.codex/hooks.json changed; Codex skips a new or changed hook until you trust it: run /hooks in Codex
`+next)
	mustSay(t, "a second install", outputOf(cfg, home, "install"), head+"  ~ ~/.testrt/unstable.txt   testunstable\n"+next)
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

// The files of a hook do nothing until the settings file names it.
func TestInstallThatCannotRegisterAHookSaysSo(t *testing.T) {
	cfg, home := minimalRepo(t)
	hook := func(name, event, about string) {
		write(t, filepath.Join(cfg.RepoRoot, "hooks", name, "HOOK.md"), strings.NewReplacer("Stop:", event+":", "description: d", "description: "+about).Replace(claudeStop))
		write(t, filepath.Join(cfg.RepoRoot, "hooks", name, "g.sh"), "exit 0\n")
	}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    hooks: all\n")
	hook("g", "Stop", "one")
	mustDo(t, cfg, home, "install")
	hook("g", "Stop", "two")
	hook("h", "SessionEnd", "one")
	noWrite(t, filepath.Join(home, ".claude"))
	mustSay(t, "install", outputOf(cfg, home, "install"), `✗ Install stopped halfway, 2 components changed

  ✗ write ~/.claude/settings.json: permission denied

  ~ hooks/g   claude
  + hooks/h   claude

  ! A hook does nothing until it is in ~/.claude/settings.json

→ dotcrate install   does the rest, once that is solved
`)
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

// A component of which a file is left does not count as removed.
func TestUninstallThatLeavesAPartDoesNotCountIt(t *testing.T) {
	cfg, home := minimalRepo(t)
	for _, name := range []string{"one", "two"} {
		write(t, filepath.Join(cfg.RepoRoot, "skills", name, "SKILL.md"), skillText(name))
	}
	write(t, filepath.Join(cfg.RepoRoot, "skills", "one", "Aa", "a.md"), "text\n") // the last one to go
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	mustDo(t, cfg, home, "install")
	noWrite(t, filepath.Join(home, ".claude", "skills", "one", "Aa"))
	out, err := do(cfg, home, "uninstall")
	if err == nil {
		t.Error("the uninstall succeeded")
	}
	mustSay(t, "uninstall", out, `✗ Uninstall stopped halfway, 1 component removed

  ✗ remove ~/.claude/skills/one/Aa/a.md: permission denied

  - skills/one   claude   only a part
  - skills/two   claude

→ dotcrate uninstall   does the rest, once that is solved
`)
}

// Without its own record DotCrate is not done, but each file is as it must be.
func TestAStopAtTheRecordDidTheRest(t *testing.T) {
	setup := func(t *testing.T) (cfg plan.Config, home string) {
		cfg, home = minimalRepo(t)
		for _, name := range []string{"one", "two"} {
			write(t, filepath.Join(cfg.RepoRoot, "skills", name, "SKILL.md"), skillText(name))
		}
		write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
		mustDo(t, cfg, home, "install")
		write(t, filepath.Join(home, ".dotcrate", "backups", "earlier"), "")
		return cfg, home
	}
	cfg, home := setup(t)
	write(t, filepath.Join(cfg.RepoRoot, "skills", "one", "SKILL.md"), skillText("one")+"more\n")
	noWrite(t, filepath.Join(home, ".dotcrate"))
	mustSay(t, "install", outputOf(cfg, home, "install"), `✗ Install stopped halfway, 1 component changed

  ✗ cannot save what DotCrate manages now: write ~/.dotcrate/state.json: permission denied

  ~ skills/one   claude

→ dotcrate install   does the rest, once that is solved
`)
	cfg, home = setup(t)
	noWrite(t, filepath.Join(home, ".dotcrate"))
	mustSay(t, "uninstall", outputOf(cfg, home, "uninstall"), `✗ Uninstall stopped halfway, 2 components removed

  ✗ remove ~/.dotcrate/skill-index.txt: permission denied

  - skills/one   claude
  - skills/two   claude

→ dotcrate uninstall   does the rest, once that is solved
`)
}

// A settings key that the config dropped and that is gone already is only in
// DotCrate's record. So an install that stops did something with it only when it
// saved that.
func TestAStopAndAKeyThatIsGoneAlready(t *testing.T) {
	cfg, home := minimalRepo(t)
	skill, settings := filepath.Join(cfg.RepoRoot, "skills", "one", "SKILL.md"), filepath.Join(cfg.RepoRoot, "claude.json")
	write(t, skill, skillText("one"))
	write(t, settings, `{"model": "opus", "theme": "dark"}`)
	yml := "runtimes:\n  claude:\n    skills: all\n    settings: claude.json\n"
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), yml)
	mustDo(t, cfg, home, "install")
	write(t, settings, `{"model": "opus"}`)
	write(t, filepath.Join(home, ".claude", "settings.json"), `{"model": "opus"}`)
	write(t, skill, skillText("one")+"more\n")
	state := filepath.Join(home, ".dotcrate")
	canWrite := func() {
		t.Helper()
		if err := os.Chmod(state, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	noWrite(t, state)
	mustSay(t, "before the first file", outputOf(cfg, home, "install"), "✗ Nothing installed, mkdir ~/.dotcrate/backups: permission denied\n")
	canWrite()
	write(t, filepath.Join(state, "backups", "earlier"), "")
	noWrite(t, state)
	mustSay(t, "at the record", outputOf(cfg, home, "install"), `✗ Install stopped halfway, 1 component changed

  ✗ cannot save what DotCrate manages now: write ~/.dotcrate/state.json: permission denied

  ~ skills/one   claude

→ dotcrate install   does the rest, once that is solved
`)
	canWrite()
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), yml+"  opencode:\n    skills: all\n")
	noWrite(t, filepath.Join(home, ".config", "opencode", "skills"))
	mustHave(t, "at the next runtime", outputOf(cfg, home, "install"), "\n  - settings.json   claude   theme, already gone\n")
}

// What stands in the way of an uninstall is worded as for an install.
func TestUninstallNamesWhatIsInTheWay(t *testing.T) {
	cfg, home := minimalRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "skills", "one", "SKILL.md"), skillText("one"))
	write(t, filepath.Join(cfg.RepoRoot, "claude.json"), `{"model": "opus"}`)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n    settings: claude.json\n")
	mustDo(t, cfg, home, "install")
	for _, c := range []struct{ at, says, next string }{
		{filepath.Join(home, ".claude", "settings.json"), "settings.json   claude   a link to ~/theirs, replace it with a regular file", ""},
		{filepath.Join(home, ".claude", "skills"), "~/.claude/skills   claude   a link to ~/theirs, DotCrate needs a real directory", "\n→ dotcrate import   says whose the links are\n"},
	} {
		theirs := filepath.Join(home, "theirs")
		if err := os.Rename(c.at, theirs); err != nil {
			t.Fatal(err)
		}
		link(t, theirs, c.at)
		out, err := do(cfg, home, "uninstall")
		if err == nil {
			t.Error("the uninstall succeeded")
		}
		mustSay(t, "uninstall", out, "✗ Nothing removed, something is in the way\n\n  ✗ "+c.says+"\n"+c.next)
		if err := errors.Join(os.Remove(c.at), os.Rename(theirs, c.at)); err != nil {
			t.Fatal(err)
		}
	}
}

// A component that the config dropped and that cannot be removed stops the
// install. The path is said once.
func TestInstallNamesOnceWhatItCannotRemove(t *testing.T) {
	cfg, home := minimalRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "skills", "one", "SKILL.md"), skillText("one"))
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	mustDo(t, cfg, home, "install")
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: []\n")
	noWrite(t, filepath.Join(home, ".claude", "skills", "one"))
	mustSay(t, "install", outputOf(cfg, home, "install"), "✗ Nothing installed, remove ~/.claude/skills/one/SKILL.md: permission denied\n")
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
