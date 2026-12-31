package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/plan"
)

func TestNextFor(t *testing.T) {
	review := app.Need{Kind: app.NeedReview, Count: 2, Command: "dotcrate review"}
	drift := app.Need{Kind: app.NeedDrift, Count: 1, Command: "dotcrate install"}
	links := app.Need{Kind: app.NeedDrift, Count: 1, Command: "dotcrate import"}
	blocked := app.Need{Kind: app.NeedDrift, Count: 1}
	check := app.Need{Kind: app.NeedCheck, Count: 1, Command: "dotcrate check"}
	plan := app.Need{Kind: app.NeedPlan, Count: 1}
	unpinned := app.Need{Kind: app.NeedUnpinned, Count: 1, Command: "dotcrate update"}
	for _, c := range []struct {
		name  string
		verb  string
		part  bool
		needs []app.Need
		want  hint
	}{
		{"nothing to do", "status", false, nil, hint{}},
		{"most urgent first", "add", true, []app.Need{review, drift}, hint{"dotcrate review", ""}},
		{"drift after status", "status", false, []app.Need{drift}, hint{"dotcrate install", ""}},
		// the output of these two does not show what is left to do
		{"after check", "check", false, []app.Need{review}, hint{"dotcrate review", "2 components wait for your approval"}},
		{"after history", "history", false, []app.Need{drift}, hint{"dotcrate install", "1 installed file differs from the config"}},
		// install does not write through a link
		{"a link", "status", false, []app.Need{links}, hint{"dotcrate import", whoseLinks}},
		// install would refuse; status names what the user must repair
		{"in the way, after status", "status", false, []app.Need{blocked}, hint{}},
		{"in the way, after install", "install", false, []app.Need{blocked}, hint{}},
		{"in the way, after a dry run", "install", true, []app.Need{blocked}, hint{}},
		{"in the way, after import", "import", false, []app.Need{blocked}, hint{"dotcrate status", inTheWayOfInstall}},
		// naming the verb just run sends the operator in a circle; its own
		// output already says what is wrong
		{"same verb", "check", false, []app.Need{check, review}, hint{}},
		// these show the errors themselves
		{"check after install", "install", false, []app.Need{check, review}, hint{}},
		{"check after add", "add", true, []app.Need{check, review}, hint{}},
		{"check after status", "status", false, []app.Need{check, review}, hint{}},
		{"an error that a command solves", "status", false, []app.Need{check, unpinned}, hint{"dotcrate update", ""}},
		{"check after review", "review", false, []app.Need{check, review}, hint{"dotcrate check", ""}},
		// a dry run applied nothing, so install is still the next step
		{"drift after dry run", "install", true, []app.Need{drift}, hint{"dotcrate install", ""}},
		// a need no command does was already printed as the verb's error
		{"no command", "install", false, []app.Need{plan, drift}, hint{}},
		{"bare update", "update", false, []app.Need{unpinned}, hint{}},
		// one source updated; another is still unpinned
		{"update of one source", "update", true, []app.Need{unpinned}, hint{"dotcrate update", ""}},
	} {
		if got := nextFor(c.verb, c.part, c.needs); got != c.want {
			t.Errorf("%s: nextFor(%q) = %+v, want %+v", c.name, c.verb, got, c.want)
		}
	}
}

// What did not do all it can still leaves room for the same verb.
func TestPartialVerbsCanSuggestThemselves(t *testing.T) {
	for _, c := range []struct {
		args []string
		want bool
	}{
		{[]string{"install", "--dry-run"}, true},
		{[]string{"install", "--dry-run", "-v"}, true},
		{[]string{"install"}, false},
		{[]string{"update", "acme"}, true},
		{[]string{"update"}, false},
		{[]string{"review", "skills/tdd"}, true},
		{[]string{"review"}, false},
	} {
		inv, err := route(c.args, false)
		if err != nil || inv.part != c.want {
			t.Errorf("route(%q): part %v, %v; want %v", c.args, inv.part, err, c.want)
		}
	}
}

// What the user must repair by hand has no command. So no command names
// dotcrate install, which would refuse, and none sends the user round.
func TestNoNextStepThatInstallWouldRefuse(t *testing.T) {
	for name, c := range map[string]struct {
		install  string
		inTheWay func(t *testing.T, home string)
		says     string
	}{
		"a link for a settings file": {"settings: claude.json", func(t *testing.T, home string) {
			write(t, filepath.Join(home, "theirs.json"), "{}")
			link(t, filepath.Join(home, "theirs.json"), filepath.Join(home, ".claude", "settings.json"))
		}, "✗ settings.json   claude   a link to ~/theirs.json, replace it with a regular file\n"},
		"a settings file that is no JSON": {"settings: claude.json", func(t *testing.T, home string) {
			write(t, filepath.Join(home, ".claude", "settings.json"), "{bad")
		}, "✗ settings.json   claude   not valid JSON"},
		"a file where a directory must be": {"skills: all", func(t *testing.T, home string) {
			write(t, filepath.Join(home, ".claude", "skills", "a"), "a file")
		}, "✗ skills/a   claude   ~/.claude/skills/a is a file, and ~/.claude/skills/a/SKILL.md needs a directory there; move it away\n"},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			cfg := plan.Config{RepoRoot: filepath.Join(home, "repo")}
			write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    "+c.install+"\n")
			write(t, filepath.Join(cfg.RepoRoot, "claude.json"), `{"model": "opus"}`)
			write(t, filepath.Join(cfg.RepoRoot, "skills", "a", "SKILL.md"), skillText("a"))
			if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
				t.Fatal(err)
			}
			c.inTheWay(t, home)
			for _, args := range [][]string{{"status"}, {"install", "--dry-run"}, {"install"}} {
				out, _ := do(cfg, home, args...)
				mustHave(t, args[0], out, c.says)
				if strings.Contains(out, "→") || strings.Contains(out, "skill-index") {
					t.Errorf("%v names a command that does not help, or DotCrate's own list:\n%s", args, out)
				}
			}
			for _, verb := range []string{"import", "review"} {
				if out := mustDo(t, cfg, home, verb); !strings.HasSuffix(out, "→ dotcrate status   "+inTheWayOfInstall+"\n") {
					t.Errorf("%s says\n%s", verb, out)
				}
			}
		})
	}
}

// On a second computer the sources are not there yet. That is an error to
// the checks, and dotcrate install solves it.
func TestNextStepWhenOnlyAFetchIsMissing(t *testing.T) {
	cfg, home := vendoredRepo(t)
	upstream := filepath.Join(cfg.RepoRoot, "upstream")
	if err := os.Rename(upstream, upstream+".away"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"status"}, {"check"}} {
		out, _ := do(cfg, home, args...)
		if !strings.HasSuffix(out, "\n→ dotcrate install   fetches what is missing\n") || strings.Contains(out, "skill-index") {
			t.Errorf("%v says\n%s", args, out)
		}
	}
	write(t, filepath.Join(cfg.RepoRoot, "skills", "broken", "SKILL.md"), "no front matter\n")
	if out, _ := do(cfg, home, "check"); strings.Contains(out, "→") {
		t.Errorf("with another error, check says\n%s", out)
	}
}

// Without a source there is nothing to update, but the config can need
// something else first.
func TestUpdateWithoutSourcesNamesWhatIsNext(t *testing.T) {
	home := t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, "cfg")}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	mustDo(t, cfg, home, "install")
	mustSay(t, "update", mustDo(t, cfg, home, "update"), "✓ No sources to update yet\n→ dotcrate add <git-url>   borrow from a repository\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "tidy", "SKILL.md"), skillText("tidy"))
	mustSay(t, "update before an install", mustDo(t, cfg, home, "update"), "✓ No sources to update yet\n→ dotcrate install\n")
}
