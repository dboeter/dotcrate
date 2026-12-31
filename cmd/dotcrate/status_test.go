package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/plan"
)

// dotcrate status names a borrowed component nobody approved yet, and leaves
// an error in a skill no runtime selects to dotcrate check.
func TestStatusReportsWhatWaitsForReview(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills:\n      all: true\n      exclude: [beta]\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "beta", "SKILL.md"), "no front matter\n")
	mustSay(t, "status", mustDo(t, cfg, home, "status"), `! 2 components need attention

  ! skills/gamma   src-a    not approved yet
  + skills/alpha   claude   missing

→ dotcrate review
`)
	var beta bool
	for _, f := range mustCheck(t, cfg, home) {
		beta = beta || (f.Level == "error" && strings.Contains(f.Path, "beta"))
	}
	if !beta {
		t.Fatal("dotcrate check reports no error in beta: the test proves nothing")
	}
}

func mustCheck(t *testing.T, cfg plan.Config, home string) []check.Finding {
	t.Helper()
	fs, err := check.Run(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	return fs
}

// A config that does not compose still gets a report, exit 0: the plan
// gate's error is the check error that blocks install, and no drift can
// be read without a plan.
func TestStatusReportsAPlanThatDoesNotCompose(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [nope]\n")
	out := mustDo(t, cfg, home, "status")
	mustHave(t, "status", out, "! 1 error needs attention\n\n  ✗ install.yml   claude   skills: ", `unknown skill "nope"`)
	if strings.Contains(out, "missing") {
		t.Errorf("status = %s\nwant the plan error and no drift", out)
	}
}

// What a finding quotes from a component is escaped, and one that blocks
// nothing is dotcrate check's to show.
func TestStatusEscapesAFindingAndLeavesOutTheRest(t *testing.T) {
	f := finder{home: "/h"}
	got := f.errors([]app.FindingView{
		{Gate: "static", Level: "error", Path: "skills/alpha/SKILL.md", Message: "bad\x1b[31m"},
		{Gate: "junk", Level: "error", Path: "skills/off/x.tmp", Message: "junk", Unselected: true},
		{Gate: "static", Level: "warning", Path: "skills/alpha/SKILL.md", Message: "long"},
	})
	if len(got) != 1 || got[0].why != `bad\x1b[31m` {
		t.Errorf("errors = %+v, want the one error that blocks an install, escaped", got)
	}
}

// dotcrate status --strict prints what status prints, and fails when that
// names anything: here an installed file edited by hand.
// matrix: block
func TestStatusStrictFailsOnDrift(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	cfg := plan.Config{RepoRoot: repo}
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    instructions: CLAUDE.md\n")
	write(t, filepath.Join(repo, "CLAUDE.md"), "# me\n")
	mustDo(t, cfg, home, "install")
	mustSay(t, "clean", mustDo(t, cfg, home, "status", "--strict"), "✓ 1 instruction file installed, nothing to do\n\n  claude   1 instruction file\n")
	write(t, filepath.Join(home, ".claude", "CLAUDE.md"), "# edited\n")
	out, err := do(cfg, home, "status", "--strict")
	if !errors.Is(err, errReported) {
		t.Errorf("drift: err = %v", err)
	}
	mustSay(t, "drift", out, "! 1 instruction file needs attention\n\n  ~ CLAUDE.md   claude   edited there, install replaces your edit\n\n→ dotcrate install\n")
	if plain := mustDo(t, cfg, home, "status"); plain != out {
		t.Errorf("plain status says\n%s", plain)
	}
}

// One error in a skill that nothing selects does not hide the rest: here
// that install would update DotCrate's own list of the skills.
func TestStatusStrictSeesPastAnErrorThatBlocksNothing(t *testing.T) {
	home := t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, "repo")}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [a]\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "a", "SKILL.md"), skillText("a"))
	mustDo(t, cfg, home, "install")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "b", "SKILL.md"), "no front matter\n")
	out, err := do(cfg, home, "status", "--strict")
	if !errors.Is(err, errReported) {
		t.Errorf("status --strict = %v", err)
	}
	mustSay(t, "status", out, "! 1 file needs attention\n\n  ~ skill-index.txt   DotCrate's own list of your skills\n\n→ dotcrate install\n")
}

// A setting says who changed it: the user, in the runtime, or the config
// since the last install. Only the first keeps a line of its own in a long
// list, since install replaces it.
func TestStatusSaysWhoChangedASetting(t *testing.T) {
	home := t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, "repo")}
	settings, installed := filepath.Join(cfg.RepoRoot, "claude.json"), filepath.Join(home, ".claude", "settings.json")
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n    settings: claude.json\n")
	write(t, settings, `{"model": "opus", "theme": "dark", "effort": "low"}`)
	mustDo(t, cfg, home, "install")
	write(t, installed, `{"model": "mine", "theme": "dark"}`)
	write(t, settings, `{"model": "opus", "theme": "light", "effort": "low"}`)
	mustSay(t, "status", mustDo(t, cfg, home, "status"), `! 3 settings need attention

  + settings.json   claude   effort, missing
  ~ settings.json   claude   model, edited there, install replaces your edit
  ~ settings.json   claude   theme, out of date

→ dotcrate install
`)
	for i := range 17 {
		name := fmt.Sprintf("s%02d", i)
		write(t, filepath.Join(cfg.RepoRoot, "skills", name, "SKILL.md"), skillText(name))
	}
	mustSay(t, "a long status", mustDo(t, cfg, home, "status"), `! 17 components and 3 settings need attention

  + claude   17 skills · 1 setting   missing
  ~ claude   1 setting               out of date
  -v names each of them

  ~ settings.json   claude   model, edited there, install replaces your edit

→ dotcrate install
`)
}

// The key that registers a hook follows from the hook, so it is no news next to
// it, and a hook with an error is only that.
func TestStatusNamesAHookOnce(t *testing.T) {
	cfg, home := minimalRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    hooks: all\n")
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "HOOK.md"), claudeStop)
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "g.sh"), "exit 0\n")
	mustSay(t, "status", outputOf(cfg, home, "status"), "! 1 component needs attention\n\n  + hooks/guard   claude   missing\n\n→ dotcrate install\n")
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "node_modules", "x.js"), "x")
	mustSay(t, "status with an error", outputOf(cfg, home, "status"), "! 1 error needs attention\n\n  ✗ hooks/guard   node_modules   node_modules directory\n")
	if err := os.RemoveAll(filepath.Join(cfg.RepoRoot, "hooks", "guard", "node_modules")); err != nil {
		t.Fatal(err)
	}
	mustDo(t, cfg, home, "install")
	write(t, filepath.Join(home, ".claude", "settings.json"), "{}")
	mustSay(t, "status without the key", outputOf(cfg, home, "status"), "! 1 setting needs attention\n\n  + settings.json   claude   hooks.Stop, missing\n\n→ dotcrate install\n")
}

// Nobody but the user can have set a value that DotCrate has no record of.
func TestStatusNamesAValueThatWasThereFirst(t *testing.T) {
	home := t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, "repo")}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    settings: claude.json\n")
	write(t, filepath.Join(cfg.RepoRoot, "claude.json"), `{"model": "opus"}`)
	write(t, filepath.Join(home, ".claude", "settings.json"), `{"model": "mine"}`)
	mustSay(t, "status", mustDo(t, cfg, home, "status"), "! 1 setting needs attention\n\n  ~ settings.json   claude   model, another value is there, install replaces it\n\n→ dotcrate install\n")
}

// When only a part of a component is not as in the config, the line says
// which part, and does not call the whole component missing or dropped.
func TestStatusNamesThePartOfAComponent(t *testing.T) {
	setup := func(t *testing.T) (cfg plan.Config, home, source, installed string) {
		home = t.TempDir()
		cfg = plan.Config{RepoRoot: filepath.Join(home, "repo")}
		write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n  codex:\n    skills: all\n")
		source, installed = filepath.Join(cfg.RepoRoot, "skills", "a"), filepath.Join(home, ".claude", "skills", "a")
		write(t, filepath.Join(source, "SKILL.md"), skillText("a"))
		for _, name := range []string{"one.md", "two.md", "three.md", "four.md"} {
			write(t, filepath.Join(source, "ref", name), name)
		}
		mustDo(t, cfg, home, "install")
		return cfg, home, source, installed
	}
	remove := func(t *testing.T, dir string, names ...string) {
		t.Helper()
		for _, name := range names {
			if err := os.Remove(filepath.Join(dir, "ref", name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Run("missing", func(t *testing.T) {
		cfg, home, _, installed := setup(t)
		remove(t, installed, "one.md")
		mustSay(t, "one file", mustDo(t, cfg, home, "status"), "! 1 component needs attention\n\n  ~ skills/a   claude   ref/one.md missing\n\n→ dotcrate install\n")
		remove(t, installed, "two.md", "three.md", "four.md")
		mustSay(t, "four files", mustDo(t, cfg, home, "status"), "! 1 component needs attention\n\n  ~ skills/a   claude   4 files missing\n\n→ dotcrate install\n")
	})
	t.Run("dropped", func(t *testing.T) {
		cfg, home, source, _ := setup(t)
		remove(t, source, "one.md")
		mustSay(t, "status", mustDo(t, cfg, home, "status"), "! 1 component needs attention\n\n  ~ skills/a   claude, codex   out of date\n\n→ dotcrate install\n")
	})
	t.Run("dropped and edited", func(t *testing.T) {
		cfg, home, source, installed := setup(t)
		remove(t, source, "one.md")
		write(t, filepath.Join(installed, "ref", "one.md"), "mine")
		mustSay(t, "status", mustDo(t, cfg, home, "status"), `! 1 component needs attention

  ! skills/a   claude   ref/one.md stays because you edited it
  ~ skills/a   codex    out of date

→ dotcrate install
`)
		mustSay(t, "the dry run", mustDo(t, cfg, home, "install", "--dry-run"), `1 component would change

  ! skills/a   claude   ref/one.md stays, you edited it
  ~ skills/a   codex

→ dotcrate install
`)
		mustSay(t, "the install", mustDo(t, cfg, home, "install"), `✓ Installed, 1 component changed

  ! skills/a   claude   ref/one.md left there, you edited it
  ~ skills/a   codex
`)
	})
	t.Run("edited before an uninstall", func(t *testing.T) {
		cfg, home, _, installed := setup(t)
		write(t, filepath.Join(installed, "ref", "one.md"), "mine")
		mustSay(t, "the uninstall", mustDo(t, cfg, home, "uninstall"), `✓ Removed 1 component from claude and codex

  - skills/a   claude   ref/one.md left there, you edited it

→ dotcrate install   puts everything back
`)
	})
	t.Run("edited before an uninstall from one runtime", func(t *testing.T) {
		cfg, home, _, installed := setup(t)
		write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
		mustDo(t, cfg, home, "install")
		write(t, filepath.Join(installed, "ref", "one.md"), "mine")
		mustHave(t, "the uninstall", mustDo(t, cfg, home, "uninstall"), "✓ Removed 1 component from claude\n\n  - skills/a   claude   ref/one.md left there, you edited it\n")
	})
	// what of a component stays or is gone counts as files: the component
	// itself stays managed, unless all of it is meant
	names := []string{"one.md", "two.md", "three.md", "four.md"}
	for _, c := range []struct {
		name   string
		change func(t *testing.T, source, claude, codex string)
		want   string
	}{
		{"edited and gone", func(t *testing.T, source, claude, codex string) {
			remove(t, source, "one.md")
			write(t, filepath.Join(claude, "ref", "one.md"), "mine")
			remove(t, codex, "one.md")
		}, `Nothing to write, DotCrate would stop managing 2 files

  ! skills/a   claude   ref/one.md stays, you edited it
  ~ skills/a   codex    ref/one.md already gone
`},
		{"several", func(t *testing.T, source, claude, codex string) {
			for _, name := range names {
				write(t, filepath.Join(claude, "ref", name), "mine")
			}
			remove(t, source, names...)
			remove(t, codex, names...)
		}, `Nothing to write, DotCrate would stop managing 8 files

  ! skills/a   claude   4 files stay, you edited them
  ~ skills/a   codex    4 files already gone
`},
		{"edited, and the rest changes", func(t *testing.T, source, claude, codex string) {
			remove(t, source, "one.md")
			write(t, filepath.Join(source, "ref", "two.md"), "new")
			for _, installed := range []string{claude, codex} {
				write(t, filepath.Join(installed, "ref", "one.md"), "mine")
			}
		}, `1 component would change

  ~ skills/a   claude, codex   ref/one.md stays, you edited it
`},
		{"all of it gone", func(t *testing.T, source, claude, codex string) {
			for _, dir := range []string{source, claude, codex} {
				if err := os.RemoveAll(dir); err != nil {
					t.Fatal(err)
				}
			}
		}, `Nothing to write, DotCrate would stop managing 1 component

  - skills/a   claude, codex   already gone
`},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg, home, source, installed := setup(t)
			c.change(t, source, installed, filepath.Join(home, ".codex", "skills", "a"))
			mustSay(t, "the dry run", mustDo(t, cfg, home, "install", "--dry-run"), c.want+"\n→ dotcrate install\n")
			if c.name == "several" {
				mustHave(t, "status", mustDo(t, cfg, home, "status"), "  ! skills/a   claude   4 files stay because you edited them\n")
			}
		})
	}
}

// Every command lists the same things in the same order.
func TestStatusAndTheDryRunHaveOneOrder(t *testing.T) {
	cfg, home := minimalRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n    agents: all\n    hooks: all\n    instructions: notes.md\n    settings: claude.json\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "s", "SKILL.md"), skillText("s"))
	write(t, filepath.Join(cfg.RepoRoot, "agents", "a.md"), skillText("a"))
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "h", "HOOK.md"), claudeStop)
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "h", "g.sh"), "exit 0\n")
	write(t, filepath.Join(cfg.RepoRoot, "notes.md"), "notes\n")
	write(t, filepath.Join(cfg.RepoRoot, "claude.json"), `{"model": "opus"}`)
	inOrder := func(mark string) {
		t.Helper()
		for _, args := range [][]string{{"install", "--dry-run"}, {"status"}} {
			var names []string
			for _, l := range strings.Split(mustDo(t, cfg, home, args...), "\n") {
				if f := strings.Fields(l); len(f) > 1 && f[0] == mark && !slices.Contains(names, f[1]) {
					names = append(names, f[1])
				}
			}
			if !slices.Equal(names, []string{"skills/s", "agents/a", "hooks/h", "CLAUDE.md", "settings.json"}) {
				t.Errorf("%v lists %q", args, names)
			}
		}
	}
	inOrder("+")
	mustDo(t, cfg, home, "install")
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes: {}\n")
	inOrder("-")
}

// An empty config needs nothing but DotCrate's own list of the skills, which is
// no news for a person. It is why --strict fails, so there it is named.
func TestStatusStrictNamesWhyAnEmptyConfigFails(t *testing.T) {
	cfg, home := minimalRepo(t)
	const empty = `Nothing to install yet, your config has no components

→ dotcrate import          copy in what your runtimes already have
→ dotcrate add <git-url>   borrow from a repository
`
	mustSay(t, "status", mustDo(t, cfg, home, "status"), empty)
	out, err := do(cfg, home, "status", "--strict")
	if !errors.Is(err, errReported) {
		t.Errorf("status --strict = %v", err)
	}
	mustSay(t, "status --strict", out, "! 1 file needs attention\n\n  + skill-index.txt   DotCrate's own list of your skills\n\n→ dotcrate install\n")
	mustDo(t, cfg, home, "install")
	mustSay(t, "status --strict after an install", mustDo(t, cfg, home, "status", "--strict"), empty)
}
