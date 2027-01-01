package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/vet/vettest"
)

func TestNextFor(t *testing.T) {
	review := app.Need{Kind: app.NeedReview, Count: 2, Command: "dotcrate review"}
	drift := app.Need{Kind: app.NeedDrift, Count: 1, Command: "dotcrate install"}
	links := app.Need{Kind: app.NeedDrift, Count: 1, Command: "dotcrate import"}
	blocked := app.Need{Kind: app.NeedDrift, Count: 1}
	check := app.Need{Kind: app.NeedCheck, Count: 1, Command: "dotcrate check"}
	plan := app.Need{Kind: app.NeedPlan, Count: 1} // the checks have it as an error too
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
		// check lists what waits for a review, and history lists nothing of what is left to do
		{"a review after check", "check", false, []app.Need{review}, hint{"dotcrate review", ""}},
		{"drift after check", "check", false, []app.Need{drift}, hint{"dotcrate install", "what is installed differs from the config"}},
		{"a review after history", "history", false, []app.Need{review}, hint{"dotcrate review", "2 components wait for your approval"}},
		{"after history", "history", false, []app.Need{drift}, hint{"dotcrate install", "what is installed differs from the config"}},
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
		{"check after review", "review", false, []app.Need{check, review}, hint{"dotcrate check", whatStops}},
		// a dry run applied nothing, so install is still the next step
		{"drift after dry run", "install", true, []app.Need{drift}, hint{"dotcrate install", ""}},
		{"no plan, after install", "install", false, []app.Need{plan, check, drift}, hint{}},
		{"no plan, after import", "import", false, []app.Need{plan, check, drift}, hint{"dotcrate check", whatStops}},
		{"no plan, after history", "history", false, []app.Need{plan, check}, hint{"dotcrate check", whatStops}},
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
		}, "✗ ~/.claude/skills/a   claude   a file, DotCrate needs a directory there; move it away\n"},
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
		if !strings.HasSuffix(out, "\n→ dotcrate install   fetches src-a first\n") || strings.Contains(out, "skill-index") {
			t.Errorf("%v says\n%s", args, out)
		}
	}
	mustSay(t, "review", mustDo(t, cfg, home, "review"), "! Nothing to review yet\n→ dotcrate install   fetches src-a first\n")
	// a name that only the source has is an error too, until it is there
	for name, yml := range map[string]string{
		"a component": "runtimes:\n  claude:\n    skills: [gamma]\n",
		"an override": "runtimes:\n  claude:\n    skills: all\noverrides:\n  src-a/gamma: g2\n",
	} {
		write(t, filepath.Join(cfg.RepoRoot, "install.yml"), yml)
		for _, verb := range []string{"status", "check"} {
			if out, _ := do(cfg, home, verb); !strings.HasSuffix(out, "\n→ dotcrate install   fetches src-a first\n") {
				t.Errorf("with %s that is not there yet, %s says\n%s", name, verb, out)
			}
		}
		const review = "Nothing to review yet\n→ dotcrate install   fetches src-a first\n"
		if out := outputOf(cfg, home, "review"); !strings.HasSuffix(out, " "+review) {
			t.Errorf("with %s that is not there yet, review says\n%s", name, out)
		}
		if out := outputOf(cfg, home, "review", "skills/gamma"); out != "✗ "+review {
			t.Errorf("with %s that is not there yet, a review of it says\n%s", name, out)
		}
	}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "broken", "SKILL.md"), "no front matter\n")
	if out, _ := do(cfg, home, "check"); strings.Contains(out, "→") {
		t.Errorf("with another error, check says\n%s", out)
	}
}

// A verb that has nothing to say about an error in the config sends the user
// to the one that does.
func TestAnErrorInTheConfigIsTheNextStep(t *testing.T) {
	for name, c := range map[string]struct{ yml, says string }{
		"a name that is not there": {"runtimes:\n  claude:\n    skills: [nope]\n", "check"},
		"no YAML":                  {"runtimes: [\n", "status"},
	} {
		home := t.TempDir()
		cfg := plan.Config{RepoRoot: filepath.Join(home, "cfg")}
		write(t, filepath.Join(cfg.RepoRoot, "install.yml"), c.yml)
		next := "→ dotcrate " + c.says + "   says what stops the install\n"
		mustSay(t, "with "+name+", update", mustDo(t, cfg, home, "update"), "✓ No sources to update yet\n"+next)
		if out := outputOf(cfg, home, c.says); !strings.Contains(out, "✗ ") || strings.Contains(out, "→") {
			t.Errorf("with %s, %s says\n%s", name, c.says, out)
		}
		if c.says == "check" { // else these fail themselves
			mustSay(t, "history", mustDo(t, cfg, home, "history"), "Your config has no sources\n"+next)
			mustSay(t, "import", mustDo(t, cfg, home, "import"), "✓ Nothing to import\n"+next)
		}
	}
}

// When check names the error that keeps the config from loading, no other verb
// has more to say about it.
func TestCheckNamesAManifestThatIsNoYAML(t *testing.T) {
	for _, name := range []string{"sources.yml", "dotcrate.lock"} {
		cfg, home := vendoredRepo(t)
		write(t, filepath.Join(cfg.RepoRoot, name), "directories: [\n")
		out, err := do(cfg, home, "check")
		if !errors.Is(err, errReported) || !strings.Contains(out, "\n  ✗ "+name+"   yaml: line 1: did not find expected node content\n") || strings.Contains(out, "→") {
			t.Errorf("with a broken %s, check = %v\n%s", name, err, out)
		}
	}
}

// The checks are about the config, so they do not need what DotCrate keeps
// about an install. Without that, status says what is wrong.
func TestCheckGoesOnWithoutTheInstallState(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(home, ".dotcrate", "state.json"), "{bad")
	mustSay(t, "check", mustDo(t, cfg, home, "check"), "✓ No errors, 1 warning\n\n  ! skills/gamma   src-a   not approved yet\n\n→ dotcrate status   says what stops the install\n")
	out, err := do(cfg, home, "status")
	if err == nil || !strings.HasPrefix(filepath.ToSlash(out), "✗ ~/.dotcrate/state.json cannot be used, ") {
		t.Errorf("status = %v\n%s", err, out)
	}
	write(t, filepath.Join(cfg.RepoRoot, "skills", "alpha", "SKILL.md"), "no front matter\n")
	if _, err := do(cfg, home, "check"); !errors.Is(err, errReported) {
		t.Errorf("check with an error = %v", err)
	}
}

// The dry run words an error of the config as install does.
func TestDryRunRefusesAnErrorAsInstallDoes(t *testing.T) {
	home := t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, "cfg")}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [nope]\n")
	const why = "1 error to fix first\n\n  ✗ install.yml   claude   skills: include list names unknown skill \"nope\"\n"
	for args, want := range map[string]string{"install": "✗ Nothing installed, " + why, "install --dry-run": "✗ Install would stop, " + why} {
		out, err := do(cfg, home, strings.Fields(args)...)
		if err == nil {
			t.Errorf("%s succeeded", args)
		}
		mustSay(t, args, out, want)
	}
	// without a lock no source is there, so its names are unknown too
	write(t, filepath.Join(cfg.RepoRoot, "sources.yml"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n      - path: a\n        git:\n          url: https://example.com/a\n          ref: v1\n")
	out, err := do(cfg, home, "install", "--dry-run")
	if err == nil {
		t.Error("the dry run succeeded without a lock")
	}
	mustSay(t, "without a lock", out, "✗ Install would stop, dotcrate.lock is missing\n→ dotcrate update\n")
}

// Uninstall and review need a plan too. They say what is wrong as the others do.
func TestUninstallNamesWhatIsWrongInTheConfig(t *testing.T) {
	home := t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, "cfg")}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [nope]\n")
	out, err := do(cfg, home, "uninstall")
	if err == nil {
		t.Error("the uninstall succeeded")
	}
	const why = "1 error to fix first\n\n  ✗ install.yml   claude   skills: include list names unknown skill \"nope\"\n"
	mustSay(t, "uninstall", out, "✗ Nothing removed, "+why)
	mustSay(t, "review", outputOf(cfg, home, "review"), "✗ Nothing reviewed, "+why)
}

// One name for two components stops the plan as well. It is one error, and
// nobody has to read the lines of the plan that are in the way of each other.
func TestAnErrorOfThePlanIsSaidOnce(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "skills", "gamma", "SKILL.md"), skillText("gamma"))
	const clash = "  ✗ skills/gamma   2 skills have this name, own/gamma and src-a/gamma; rename one with an override in install.yml\n"
	mustSay(t, "check", outputOf(cfg, home, "check"), "✗ 1 error, 1 warning\n\n"+clash+"\n  ! skills/gamma   src-a   not approved yet\n")
	mustSay(t, "install", outputOf(cfg, home, "install"), "✗ Nothing installed, 1 error to fix first\n\n"+clash)
	mustSay(t, "the dry run", outputOf(cfg, home, "install", "--dry-run"), "✗ Install would stop, 1 error to fix first\n\n"+clash)
	mustSay(t, "uninstall", outputOf(cfg, home, "uninstall"), "✗ Nothing removed, 1 error to fix first\n\n"+clash)
	mustHave(t, "status", outputOf(cfg, home, "status"), "! 1 error and 1 component need attention\n")

	// another error is not of that clash
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n    instructions: gone.md\n")
	mustSay(t, "install with another error", outputOf(cfg, home, "install"), "✗ Nothing installed, 2 errors to fix first\n\n"+
		strings.Replace(clash, "gamma   2", "gamma            2", 1)+"  ✗ install.yml    claude   instructions \"gone.md\" for runtime claude is not a file in the config\n")

	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\noverrides:\n  src-a/gamma: g2\n  src-a/gone: g3\n")
	mustSay(t, "check", outputOf(cfg, home, "check"), "✗ 1 error\n\n  ✗ install.yml   override key \"src-a/gone\" matches no discovered component (want origin/name)\n")

	// one of a hook, which cannot be renamed, stops the plan too
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    hooks: all\noverrides:\n  own/guard: g2\n")
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "HOOK.md"), claudeStop)
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "g.sh"), "exit 0\n")
	if out := outputOf(cfg, home, "install"); !strings.HasPrefix(out, "✗ Nothing installed, 2 errors to fix first\n") || strings.Contains(out, "compose") {
		t.Errorf("install says\n%s", out)
	}
}

// Two links to one file that is not there are one thing to repair.
func TestAnErrorIsCountedOnce(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [alpha]\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "alpha", "SKILL.md"), skillText("alpha")+"[a](x.md) and [b](x.md)\n")
	const link = "\n\n  ✗ skills/alpha   SKILL.md   broken relative link \"x.md\"\n"
	for verb, says := range map[string]string{"check": "✗ 1 error", "status": "! 1 error needs attention", "install": "✗ Nothing installed, 1 error to fix first"} {
		mustSay(t, verb, outputOf(cfg, home, verb), says+link)
	}
}

// What is wrong with one line of the plan is said of the file that it is about.
func TestAnErrorOfThePlanNamesItsFile(t *testing.T) {
	home := t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, "cfg")}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "hello", "SKILL.md"), skillText("hello"))
	write(t, filepath.Join(cfg.RepoRoot, "skills", "hello", "fixtures", "x.db"), "data")
	mustSay(t, "check", outputOf(cfg, home, "check"), "✗ 1 error\n\n  ✗ skills/hello   fixtures/x.db   is secret-shaped: file name \"x.db\" is a credential, session or history file, and dotcrate writes none. Remove the file, exclude the component for this runtime, or rename it with an override when its name is the reason\n")
	// what the component lacks follows from that
	mustHave(t, "status", outputOf(cfg, home, "status"), "! 1 error needs attention\n")
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    settings: settings/claude.json\n")
	write(t, filepath.Join(cfg.RepoRoot, "settings", "claude.json"), "[1]")
	mustSay(t, "check", outputOf(cfg, home, "check"), "✗ 1 error\n\n  ✗ settings/claude.json   does not hold a JSON object\n")
	mustSay(t, "uninstall", outputOf(cfg, home, "uninstall"), "✗ Nothing removed, 1 error to fix first\n\n  ✗ settings/claude.json   does not hold a JSON object\n")
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  codex:\n    agents: all\n")
	write(t, filepath.Join(cfg.RepoRoot, "agents", "aide.md"), "---\nname: aide\ndescription: d\nskills: [x]\n---\nbody\n")
	mustSay(t, "check", outputOf(cfg, home, "check"), "✗ 1 error\n\n  ✗ agents/aide   codex   frontmatter key \"skills\" has no codex equivalent; remove it or exclude the agent definition for codex\n")
	// a hook says in its HOOK.md what it registers
	hook := filepath.Join(cfg.RepoRoot, "hooks", "guard")
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    hooks: all\n")
	write(t, filepath.Join(hook, "g.sh"), "exit 0\n")
	for text, why := range map[string]string{
		strings.Replace(claudeStop, "Stop:", "Stopp:", 1):             "hooks/guard   HOOK.md   claude block: unknown claude event \"Stopp\"",
		strings.Replace(claudeStop, "claude:", "name: g\nclaude:", 1): "hooks/guard   HOOK.md   has a name key; the directory is the name, remove it",
		"no front matter\n": "hooks/guard   HOOK.md   frontmatter: missing opening delimiter",
		codexStop:           "install.yml   claude   hook guard has no claude: block, so its author has not checked it against claude; exclude it for claude or add a block",
	} {
		write(t, filepath.Join(hook, "HOOK.md"), text)
		mustSay(t, "check", outputOf(cfg, home, "check"), "✗ 1 error, 1 warning\n\n  ✗ "+why+"\n\n  1 code file in 1 component, -v lists it\n")
		mustSay(t, "install", outputOf(cfg, home, "install"), "✗ Nothing installed, 1 error to fix first\n\n  ✗ "+why+"\n")
	}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes: [\n")
	mustSay(t, "uninstall without a config", outputOf(cfg, home, "uninstall"), "✗ install.yml: yaml: line 1: did not find expected node content\n")
}

// Two lines of the plan can be in the way of each other. install.yml asks for
// both, so the error is about that, and nobody has to read those lines.
func TestAnErrorOfThePlanSaysWhatInstallYMLAsksForTwice(t *testing.T) {
	home := t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, "cfg")}
	write(t, filepath.Join(cfg.RepoRoot, "skills", "hello", "SKILL.md"), skillText("hello"))
	write(t, filepath.Join(cfg.RepoRoot, "agents", "aide.md"), "---\nname: aide\ndescription: d\n---\nbody\n")
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "HOOK.md"), claudeStop)
	write(t, filepath.Join(cfg.RepoRoot, "hooks", "guard", "g.sh"), "exit 0\n")
	write(t, filepath.Join(cfg.RepoRoot, "claude.json"), `{"hooks": {"Stop": [{"hooks": []}]}}`)
	for selects, why := range map[string]string{
		"skills: [hello, hello]":                `skills: include list names skill "hello" twice`,
		"skills: preset:p":                      `skills: include list names skill "hello" twice`,
		"agents: [aide, aide]":                  `agents: include list names agent definition "aide" twice`,
		"hooks: [guard, guard]":                 `hooks: include list names hook "guard" twice`,
		"hooks: all\n    settings: claude.json": "hooks.Stop comes from a hook and from its settings file, keep one",
	} {
		write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "presets:\n  p: [hello, hello]\nruntimes:\n  claude:\n    "+selects+"\n")
		row := "\n\n  ✗ install.yml   claude   " + why + "\n"
		mustHave(t, "check", outputOf(cfg, home, "check"), "✗ 1 error", row)
		mustSay(t, "install", outputOf(cfg, home, "install"), "✗ Nothing installed, 1 error to fix first"+row)
		mustSay(t, "uninstall", outputOf(cfg, home, "uninstall"), "✗ Nothing removed, 1 error to fix first"+row)
		mustSay(t, "status", outputOf(cfg, home, "status"), "! 1 error needs attention"+row)
	}
}

// A source that somebody wrote into sources.yml has no pin. Install does not
// ask vendir about it, which answers with a page of its own.
// matrix: block
func TestInstallRefusesASourceWithoutAPin(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "sources.yml"), read(t, filepath.Join(cfg.RepoRoot, "sources.yml"))+"      - path: src-b\n        git:\n          url: https://example.com/b\n          ref: v1\n")
	mustSay(t, "install", outputOf(cfg, home, "install"), "✗ Nothing installed, src-b has no pin yet\n→ dotcrate update\n")
	mustSay(t, "the dry run", outputOf(cfg, home, "install", "--dry-run"), `✗ Install would stop, src-b has no pin yet

  Otherwise it would change
  + skills/alpha   claude
  + skills/gamma   claude

→ dotcrate update
`)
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

// vendir fetches a source whole. So one entry of it without a pin stops that
// as well, while a source that is here needs no fetch. Its name comes once.
// matrix: block
func TestAFetchNeedsAPinForEachEntry(t *testing.T) {
	cfg, home := vendoredRepo(t)
	vettest.Approve(cfg.RepoRoot)
	mustDo(t, cfg, home, "install")
	sources, lock := filepath.Join(cfg.RepoRoot, "sources.yml"), filepath.Join(cfg.RepoRoot, "dotcrate.lock")
	for _, file := range []string{sources, lock} {
		write(t, file, strings.Replace(read(t, file), "path: src-a", "path: src-a/skills", 1))
	}
	write(t, sources, read(t, sources)+"      - path: src-a/agents\n        git:\n          url: https://example.com/a\n          ref: v1\n")
	mustSay(t, "install with the source here", mustDo(t, cfg, home, "install"), "✓ Already up to date, 2 components\n→ dotcrate update\n")
	upstream := filepath.Join(cfg.RepoRoot, "upstream")
	if err := os.Rename(upstream, upstream+".away"); err != nil {
		t.Fatal(err)
	}
	const why = "src-a/agents has no pin yet\n→ dotcrate update\n"
	const away = "! 1 source needs attention\n\n  ! src-a   not fetched yet\n\n→ dotcrate "
	mustSay(t, "install", outputOf(cfg, home, "install"), "✗ Nothing installed, "+why)
	out, err := do(cfg, home, "install", "--dry-run")
	mustSay(t, "the dry run", out, "✗ Install would stop, "+why)
	if !errors.Is(err, errReported) {
		t.Errorf("the dry run = %v", err)
	}
	mustSay(t, "status", mustDo(t, cfg, home, "status"), away+"update   pins src-a/agents first\n")
	mustSay(t, "review", mustDo(t, cfg, home, "review"), "! Nothing to review yet\n→ dotcrate update   pins src-a/agents first\n")
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [alpha, gamma]\n")
	mustSay(t, "uninstall", outputOf(cfg, home, "uninstall"), "✗ Nothing removed, src-a must be fetched first\n→ dotcrate update\n")
	write(t, lock, read(t, lock)+"      - path: src-a/agents\n        git:\n          sha: bbbb\n")
	mustSay(t, "status with both pins", mustDo(t, cfg, home, "status"), away+"install   fetches src-a first\n")
	mustSay(t, "uninstall with both pins", outputOf(cfg, home, "uninstall"), "✗ Nothing removed, src-a must be fetched first\n→ dotcrate install   fetches src-a first\n")
}

// vendir writes a path into the lock cleaned, and it locks what is no git
// repository too, without a commit. Neither lacks a pin.
func TestAPathInTheLockHasItsPin(t *testing.T) {
	const git = "        git:\n          url: https://example.com/a\n          ref: v1\n"
	for name, c := range map[string]struct{ entry, locked string }{
		"a slash at the end":  {"path: kit/\n" + git, "path: kit\n        git:\n          sha: aaaa\n"},
		"two slashes":         {"path: kit//skills\n" + git, "path: kit/skills\n        git:\n          sha: aaaa\n"},
		"a directory":         {"path: kit\n        directory:\n          path: ../elsewhere\n", "path: kit\n        directory: {}\n"},
		"files written there": {"path: kit\n        inline:\n          paths:\n            a.md: x\n", "path: kit\n        inline: {}\n"},
	} {
		cfg, home := vendoredRepo(t)
		for file, entry := range map[string]string{"sources.yml": c.entry, "dotcrate.lock": c.locked} {
			at := filepath.Join(cfg.RepoRoot, file)
			write(t, at, read(t, at)+"      - "+entry)
		}
		if err := refuseUnpinned(cfg.RepoRoot, home); err != nil {
			t.Errorf("%s: install refuses: %v", name, err)
		}
		vettest.Approve(cfg.RepoRoot)
		if out := outputOf(cfg, home, "status"); !strings.HasSuffix(out, "\n→ dotcrate install   fetches kit first\n") {
			t.Errorf("%s: status says\n%s", name, out)
		}
	}
}

// A name that dotcrate does not know is most often a mistake in it, so the next
// command lists the right ones.
func TestAWrongNameLeadsToTheList(t *testing.T) {
	cfg, home := minimalRepo(t)
	for args, want := range map[string]string{
		"update nosuch":                 "✗ Your config has no source nosuch\n→ dotcrate add   lists your sources\n",
		"update nosuch --ref v1":        "✗ Your config has no source nosuch\n→ dotcrate add   lists your sources\n",
		"history nosuch":                "✗ Your config and its history have no source nosuch\n→ dotcrate history   lists the changes to your sources\n",
		"import skills/x --from nosuch": "✗ No runtime is called nosuch\n→ dotcrate import   says where each component is\n",
		"import hooks/x --from pi":      "✗ pi takes no hooks\n→ dotcrate import   says where each component is\n",
	} {
		out, err := do(cfg, home, strings.Fields(args)...)
		if err == nil {
			t.Errorf("%s succeeded", args)
		}
		mustSay(t, args, out, want)
	}
}

// An approval that cannot be read names its line, and the file once.
func TestADamagedLedgerNamesItsLine(t *testing.T) {
	cfg, home := vendoredRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "dotcrate.vetted"), "one\n")
	for args, head := range map[string]string{"check": "✗ 1 error", "install": "✗ Nothing installed, 1 error to fix first"} {
		mustHave(t, args, outputOf(cfg, home, args), head+"\n\n  ✗ dotcrate.vetted   line 1: want ")
	}
}

// The facade ends some errors with the command that solves them, since the other
// interfaces have no other place for it. Here that is the next step, said once.
func TestTheCommandInAnErrorIsTheNextStep(t *testing.T) {
	cfg, home := vendoredRepo(t)
	sources, lock := filepath.Join(cfg.RepoRoot, "sources.yml"), filepath.Join(cfg.RepoRoot, "dotcrate.lock")
	write(t, sources, read(t, sources)+"      - path: src-b\n        git:\n          url: https://example.com/b\n          ref: v1\n")
	mustSay(t, "add", outputOf(cfg, home, "add", "src-b"), "✗ upstream/src-b has no pin in dotcrate.lock\n→ dotcrate update\n")
	if err := os.Rename(lock, lock+".away"); err != nil {
		t.Fatal(err)
	}
	mustSay(t, "update of one without a lock", outputOf(cfg, home, "update", "src-b"), "✗ Nothing updated, dotcrate.lock is missing\n→ dotcrate update   pins every source\n")
	mustSay(t, "a component that changed meanwhile", seen(explain("", fmt.Errorf("a/x: %w", app.ErrDigestChanged))), "✗ a/x: the component changed since it was shown\n→ dotcrate review\n")

	// core says it of an install, also when that was an uninstall
	conflict := fmt.Errorf("%w: %s changed during install; re-run dotcrate install", core.ErrMergeConflict, filepath.Join(home, "x.json"))
	for _, verb := range []string{"install", "uninstall"} {
		says := seen(explain("", stop{changes: changes{home: home}, verb: verb}.words(conflict, false)))
		mustSay(t, verb, says, "✗ Nothing "+map[string]string{"install": "installed", "uninstall": "removed"}[verb]+", merge conflict: ~/x.json changed during install\n→ dotcrate "+verb+"\n")
	}
}

// Without its record, DotCrate does not know what it placed. The way out is the
// one in docs/architecture/core.md, Recovery.
func TestADamagedInstallRecordNamesTheWayOut(t *testing.T) {
	cfg, home := vendoredRepo(t)
	vettest.Approve(cfg.RepoRoot)
	record := filepath.Join(home, ".dotcrate", "state.json")
	for content, why := range map[string]string{
		"":     "unexpected end of JSON input",
		"{bad": "invalid character 'b' looking for beginning of object key string",
		`{"home": "/other", "entries": {"/elsewhere/a": {"hash": "x"}}}`: "/elsewhere/a is outside the home directory /other",
	} {
		write(t, record, content)
		for _, verb := range []string{"status", "install", "uninstall", "import", "add"} {
			out, err := do(cfg, home, verb)
			if err == nil {
				t.Errorf("%s succeeded", verb)
			}
			mustSay(t, verb, out, "✗ ~/.dotcrate/state.json cannot be used, "+why+"\n\n  It says what DotCrate placed. Move it away, and an install makes a new one\n\n→ dotcrate install\n")
		}
	}
}
