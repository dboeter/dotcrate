package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/configdir"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/history"
	"github.com/dboeter/dotcrate/internal/plan"
)

// The screens here are the format that every command shares: the answer in
// one line, what it is about, and what to type next.

func TestOverviewNamesEveryCommand(t *testing.T) {
	mustSay(t, "dotcrate --help", mustDo(t, plan.Config{}, "", "--help"), `One config of skills, agent definitions and hooks, for every runtime you use

  Set up    init        create an empty config
            import      copy in what your runtimes already have
  Borrow    add         take components from a git repository
            review      read and approve them
            update      get newer versions
            history     what changed in each source, and why
  Install   status      what needs attention, and what is installed where
            check       find problems in the config
            install     write the config to your runtimes
            uninstall   remove what DotCrate placed

→ dotcrate <command> --help   flags and examples
→ dotcrate                    all of this in one screen
`)
	if got, want := slices.Sorted(maps.Keys(helps)), slices.Sorted(maps.Keys(parsers)); !slices.Equal(got, want) {
		t.Errorf("help for %v, but the commands are %v", got, want)
	}
}

// Each command explains itself, exits 0 for it, and names no flag that it
// does not have.
func TestHelpOfACommand(t *testing.T) {
	mustSay(t, "dotcrate review --help", mustDo(t, plan.Config{}, "", "review", "--help"), `dotcrate review, read borrowed components and approve them

  dotcrate review              every borrowed component that waits for you
  dotcrate review skills/tdd   only this one

  -v, --verbose   add every file, path and reason
`)
	for verb, h := range helps {
		out := mustDo(t, plan.Config{}, "", verb, "-h")
		if out != mustDo(t, plan.Config{}, "", "help", verb) {
			t.Errorf("dotcrate %s -h and dotcrate help %s differ", verb, verb)
		}
		for _, f := range h.flags {
			args := []string{verb}
			for _, w := range strings.Fields(f.typed) {
				if strings.HasPrefix(w, "<") {
					w = "x"
				}
				args = append(args, w)
			}
			// some need an argument too: the parser says that, not that the flag is unknown
			if _, err := route(args, false); err != nil && strings.Contains(err.Error(), "is not a flag") {
				t.Errorf("the help of %s names %q: %v", verb, f.typed, err)
			}
		}
	}
}

// Help about help is the overview.
func TestHelpOfHelp(t *testing.T) {
	overview := mustDo(t, plan.Config{}, "", "--help")
	for _, args := range []string{"-h", "help", "help --help", "--help -h", "help help"} {
		mustSay(t, "dotcrate "+args, mustDo(t, plan.Config{}, "", strings.Fields(args)...), overview)
	}
}

func TestMistakesNameTheWayOut(t *testing.T) {
	for args, want := range map[string]string{
		"installl":                   "✗ \"installl\" is not a command\n→ dotcrate --help\n",
		"up":                         "✗ dotcrate up is gone\n→ dotcrate install\n",
		"help fetch":                 "✗ dotcrate fetch is gone\n→ dotcrate install   fetches when upstream/ is out of sync\n",
		"status now":                 "✗ dotcrate status takes no \"now\"\n→ dotcrate status --help\n",
		"status --strict --runtimes": "✗ --strict and --runtimes are two reports, ask for one\n→ dotcrate status --help\n",
		"update --ref v2":            "✗ --ref needs a source\n→ dotcrate update --help\n",
		"import tdd":                 "✗ \"tdd\" is not skills/<name>, agents/<name> or hooks/<name>\n→ dotcrate import --help\n",
		"x\x1b[2J":                   "✗ \"x\\x1b[2J\" is not a command\n→ dotcrate --help\n",
	} {
		out, err := do(plan.Config{}, "", strings.Fields(args)...)
		if err == nil {
			t.Errorf("%q was accepted", args)
		}
		mustSay(t, args, out, want)
	}
}

// What a command says goes to stdout, what stops it to stderr. A script reads
// the exit code: 2 for a command line that makes no sense, 1 for a command
// that did not do it.
func TestExitCodesAndStreams(t *testing.T) {
	home := t.TempDir()
	run := asUser(t, home) // also isolates the process
	exec := func(args ...string) (code int, stdout, stderr string) {
		stderr = capture(t, &os.Stderr, func() { stdout = captureStdout(t, func() { code = dotcrate(args, false) }) })
		return code, stdout, stderr
	}
	const none = "✗ No config in this folder or in ~/.config/dotcrate\n→ dotcrate init\n"
	for _, c := range []struct {
		args           string
		code           int
		stdout, stderr string
	}{
		{"--help", 0, seen(overview()), ""},
		{"", 2, "", seen(overview())},
		{"installl", 2, "", "✗ \"installl\" is not a command\n→ dotcrate --help\n"},
		{"status", 1, "", none},
	} {
		if code, stdout, stderr := exec(strings.Fields(c.args)...); code != c.code || stdout != c.stdout || filepath.ToSlash(stderr) != c.stderr {
			t.Errorf("dotcrate %s: exit %d\nstdout\n%s\nstderr\n%s", c.args, code, stdout, stderr)
		}
	}
	helloConfig(t, filepath.Join(home, ".config", "dotcrate"))
	const missing = "! 1 component needs attention\n\n  + skills/hello   claude   missing\n\n→ dotcrate install\n"
	for args, want := range map[string]int{"status": 0, "status --strict": 1} {
		if code, stdout, stderr := exec(strings.Fields(args)...); code != want || stdout != missing || stderr != "" {
			t.Errorf("dotcrate %s: exit %d, want %d\nstdout\n%s\nstderr\n%s", args, code, want, stdout, stderr)
		}
	}
	mustRun(t, run, "install")
}

// Off a terminal there is no color, and the marks still say the same.
func TestAPipeGetsNoColors(t *testing.T) {
	s := screen{head: answer(stopped, "a\x1b[31mb"), next: []hint{{"dotcrate check", "why"}}}
	s.add(table([]row{{mark: changed, what: component("skills", "x"), why: yellow("edited there")}}, false)...)
	if !strings.Contains(string(s.head), "\x1b[") {
		t.Fatal("the screen has no color: the test proves nothing")
	}
	out := captureStdout(t, func() {
		if err := show(os.Stdout, s); err != nil {
			t.Error(err)
		}
	})
	// a long command does not push the reasons of the others away
	long := "cd /" + strings.Repeat("long/", 12)
	mustSay(t, "hints", seen(screen{head: "h", next: []hint{{long, "why"}, {"dotcrate add", "one"}, {"dotcrate import", "two"}}}), "h\n\n→ "+long+"   why\n→ dotcrate add      one\n→ dotcrate import   two\n")
	mustSay(t, "show", out, "✗ a\\x1b[31mb\n\n  ~ skills/x   edited there\n\n→ dotcrate check   why\n")
}

// defaultConfig is the config in the default place below home, on every
// platform.
func defaultConfig(t *testing.T, home string) plan.Config {
	t.Helper()
	t.Setenv(configdir.Env, "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("AppData", filepath.Join(home, ".config"))
	return plan.Config{RepoRoot: filepath.Join(home, ".config", configdir.Name)}
}

func TestInitSaysWhatItMadeAndWhatIsNext(t *testing.T) {
	home := t.TempDir()
	for _, rt := range []string{".claude", ".codex"} {
		if err := os.MkdirAll(filepath.Join(home, rt), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cfg := defaultConfig(t, home)
	mustSay(t, "init", mustDo(t, cfg, home, "init"), `✓ Created ~/.config/dotcrate for claude and codex

→ dotcrate import          copy in what they already have
→ dotcrate add <git-url>   borrow from a repository
`)
	out, err := do(cfg, home, "init")
	if err == nil {
		t.Error("a second init succeeded")
	}
	mustSay(t, "a second init", out, `✗ Nothing created, ~/.config/dotcrate has a config already

→ dotcrate status             what it installs
→ dotcrate init <directory>   start one elsewhere
`)
	// the other commands would take the config in the default place
	elsewhere := plan.Config{RepoRoot: filepath.Join(home, "else", "where")}
	mustSay(t, "init elsewhere", mustDo(t, elsewhere, home, "init", "else/where"), `✓ Created ~/else/where for claude and codex

→ cd else/where            the other commands then use it
→ dotcrate import          copy in what they already have
→ dotcrate add <git-url>   borrow from a repository
`)
	out, _ = do(elsewhere, home, "init", "else/where")
	mustSay(t, "a second init elsewhere", out, `✗ Nothing created, ~/else/where has a config already

→ cd else/where               the other commands then use it
→ dotcrate status             what it installs
→ dotcrate init <directory>   start one elsewhere
`)
	// no config to the other commands, so a change of directory does not help
	write(t, filepath.Join(home, "mine", "skills", "x", "SKILL.md"), skillText("x"))
	write(t, filepath.Join(home, "mine", "hooks", "README"), "")
	out, err = do(plan.Config{RepoRoot: filepath.Join(home, "mine")}, home, "init", "mine")
	if err == nil {
		t.Error("init wrote into a folder in use")
	}
	mustSay(t, "init in a folder with skills", out, `✗ Nothing created, ~/mine has skills and hooks already, but no install.yml
→ dotcrate init <directory>   start one elsewhere
`)
	t.Setenv(configdir.Env, cfg.RepoRoot)
	elsewhere.RepoRoot = filepath.Join(home, "third")
	mustSay(t, "init while the environment names another", mustDo(t, elsewhere, home, "init", "third"), `✓ Created ~/third for claude and codex

  ! The other commands use ~/.config/dotcrate, as DOTCRATE_CONFIG says
`)
	home = t.TempDir()
	mustSay(t, "init without a runtime", mustDo(t, defaultConfig(t, home), home, "init"), `✓ Created ~/.config/dotcrate

  ! No runtime found on this computer, name yours in install.yml

→ dotcrate add <git-url>   borrow from a repository
`)
}

// manyHome has n skills of the user, selected for two runtimes.
func manyHome(t *testing.T, n int) (plan.Config, string) {
	t.Helper()
	cfg, home := minimalRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude: {skills: all}\n  codex: {skills: all}\n")
	for i := range n {
		name := fmt.Sprintf("s%02d", i+1)
		write(t, filepath.Join(cfg.RepoRoot, "skills", name, "SKILL.md"), skillText(name))
	}
	return cfg, home
}

// A list that nobody reads becomes a line for each runtime. What concerns the
// user's own work keeps a line of its own.
func TestALongListFoldsButKeepsWhatIsTheUsers(t *testing.T) {
	cfg, home := manyHome(t, foldAbove)
	if out := mustDo(t, cfg, home, "install", "--dry-run"); strings.Count(out, "claude, codex\n") != foldAbove {
		t.Errorf("a list of %d is not shown in full:\n%s", foldAbove, out)
	}
	cfg, home = manyHome(t, foldAbove+1)
	mustSay(t, "install", mustDo(t, cfg, home, "install"), `✓ Installed, 16 components changed

  + claude   16 skills
  + codex    16 skills
  dotcrate status -v names each of them
`)
	mustSay(t, "status", mustDo(t, cfg, home, "status"), `✓ 16 components installed, nothing to do

  claude   16 skills
  codex    16 skills
`)
	write(t, filepath.Join(home, ".claude", "skills", "s03", "SKILL.md"), "my edit\n")
	for i := range foldAbove + 1 {
		name := fmt.Sprintf("s%02d", i+1)
		write(t, filepath.Join(cfg.RepoRoot, "skills", name, "SKILL.md"), skillText(name)+"more\n")
	}
	mustSay(t, "status after a change", mustDo(t, cfg, home, "status"), `! 16 components need attention

  ~ claude   15 skills   out of date
  ~ codex    16 skills   out of date
  -v names each of them

  ~ skills/s03   claude   edited there, install replaces your edit, out of date

→ dotcrate install
`)
	mustSay(t, "the dry run", mustDo(t, cfg, home, "install", "--dry-run"), `16 components would change

  ~ claude   15 skills
  ~ codex    16 skills
  -v names each of them

  ~ skills/s03   claude   replaces your edit, after a backup

→ dotcrate install
`)
	mustHave(t, "the dry run -v", mustDo(t, cfg, home, "install", "--dry-run", "-v"), `
  ~ skills/s03   claude          replaces your edit, after a backup
      ~ ~/.claude/skills/s03/SKILL.md
  ~ skills/s03   codex
      ~ ~/.codex/skills/s03/SKILL.md
  ~ skills/s04   claude, codex
`)
}

// After an install, dotcrate status names all that is there. It cannot tell
// what of that is new, and it names nothing that went. So the install that knows
// it names each of them.
func TestALongListNamesWhatNoCommandCanNameLater(t *testing.T) {
	const names = "s01, s02, s03, s04, s05, s06, s07, s08, s09, s10, s11, s12, s13,\n             s14, s15, s16"
	cfg, home := manyHome(t, foldAbove+2)
	mustDo(t, cfg, home, "install")
	for i := range foldAbove + 1 {
		name := fmt.Sprintf("s%02d", i+1)
		write(t, filepath.Join(cfg.RepoRoot, "skills", name, "SKILL.md"), skillText(name)+"more\n")
	}
	mustSay(t, "a change of some", mustDo(t, cfg, home, "install"), "✓ Installed, 16 components changed\n\n  ~ claude   16 skills\n  ~ codex    16 skills\n\n  ~ skills   "+names+"\n")
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [s17]\n  codex:\n    skills: [s17]\n")
	mustSay(t, "a removal", mustDo(t, cfg, home, "install"), "✓ Installed, 16 components changed\n\n  - claude   16 skills\n  - codex    16 skills\n\n  - skills   "+names+"\n")

	// all of a runtime is what status -v lists for it
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude: {skills: all}\n  codex: {skills: [s17]}\n  pi: {skills: all}\n")
	if out := mustDo(t, cfg, home, "install"); !strings.HasSuffix(out, "\n  + claude   16 skills\n  + pi       17 skills\n\n  + skills   "+strings.Replace(names, "s16", "s16, s17", 1)+"\n") {
		t.Errorf("a new runtime, and more for an old one:\n%s", out)
	}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude: {skills: all}\n  codex: {skills: [s17]}\n  pi: {skills: all}\n  opencode: {skills: all}\n")
	mustSay(t, "a new runtime", mustDo(t, cfg, home, "install"), "✓ Installed, 17 components changed\n\n  + opencode   17 skills\n  dotcrate status -v names each of them\n")

	cfg, home = manyHome(t, foldAbove+2)
	noWrite(t, filepath.Join(home, ".codex", "skills"))
	mustSay(t, "a halfway stop", outputOf(cfg, home, "install"),
		"✗ Install stopped halfway, 17 components changed\n\n  ✗ mkdir ~/.codex/skills/s01: permission denied\n\n  + claude   17 skills\n\n  + skills   "+strings.Replace(names, "s16", "s16, s17", 1)+"\n\n→ dotcrate install   does the rest, once that is solved\n")
}

// A long list of the checks folds as that of status does.
func TestCheckFoldsALongList(t *testing.T) {
	cfg, home := vendoredRepo(t)
	for i := range foldAbove {
		name := fmt.Sprintf("s%02d", i+1)
		write(t, filepath.Join(cfg.RepoRoot, "upstream", "src-a", "skills", name, "SKILL.md"), skillText(name)+"eval $(x)\n")
	}
	write(t, filepath.Join(cfg.RepoRoot, "skills", "alpha", "SKILL.md"), skillText("alpha")+"eval $(x)\n")
	mustSay(t, "check", mustDo(t, cfg, home, "check"), `✓ No errors, 32 warnings

  ! src-a   16 skills   not approved yet
  -v names each of them

  Suspicious lines in 16 files, -v lists them

→ dotcrate review
`)
	mustHave(t, "check -v", mustDo(t, cfg, home, "check", "-v"), "\n  ! skills/s15     src-a   not approved yet\n", "\n  Suspicious lines, read them once\n", "\n  ! skills/s15     SKILL.md:5   eval\n")
	// and the refusal of an install says once that nobody approved them
	mustSay(t, "install", outputOf(cfg, home, "install"), "✗ Nothing installed, 16 components are not approved\n\n  ! src-a   16 skills\n  -v names each of them\n\n→ dotcrate review\n")
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [alpha, gamma, s01]\n")
	mustSay(t, "install of two", outputOf(cfg, home, "install"), "✗ Nothing installed, 2 components are not approved\n\n  ! skills/gamma   src-a\n  ! skills/s01     src-a\n\n→ dotcrate review\n")
	mustSay(t, "the dry run of two", outputOf(cfg, home, "install", "--dry-run"), `✗ Install would stop, 2 components are not approved

  Otherwise it would change
  + skills/alpha   claude
  + skills/gamma   claude   not approved yet
  + skills/s01     claude   not approved yet

→ dotcrate review
`)
	// what is true of every line tells nothing apart
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [gamma, s01]\n")
	mustSay(t, "the dry run of no others", outputOf(cfg, home, "install", "--dry-run"), `✗ Install would stop, 2 components are not approved

  Otherwise it would change
  + skills/gamma   claude
  + skills/s01     claude

→ dotcrate review
`)
	// one with something in its place still waits for the review
	write(t, filepath.Join(home, ".claude", "skills", "gamma"), "mine\n")
	const inTheWay = "  ✗ ~/.claude/skills/gamma   claude     a file, DotCrate needs a directory there; move it away\n"
	mustSay(t, "the dry run with one in the way", outputOf(cfg, home, "install", "--dry-run"), `✗ Install would stop, 2 components are not approved, and something is in the way

  ! skills/gamma             src-a
`+strings.Replace(inTheWay, "claude     ", "claude   ", 1)+`
  Otherwise it would change
  + skills/s01   claude

→ dotcrate review
`)
	write(t, filepath.Join(cfg.RepoRoot, "skills", "alpha", "SKILL.md"), "no name\n")
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: [alpha, gamma]\n")
	mustSay(t, "the dry run with an error and one in the way", outputOf(cfg, home, "install", "--dry-run"), `✗ Install would stop, 1 error to fix first, and something is in the way

  ✗ skills/alpha             SKILL.md   frontmatter: missing opening delimiter
`+inTheWay+`
  Otherwise it would change
  + skills/alpha   claude
`)
}

// What names each thing of a long list must still do so after the command ran.
func TestALongListNamesWhatListsAllOfIt(t *testing.T) {
	var comps []history.Component
	var lines []app.AddLine
	b := app.BrowseView{URL: "https://example.com/acme/skills", Ref: "main", Commit: "aaaaaaaaaa"}
	for i := range foldAbove + 1 {
		name := fmt.Sprintf("s%02d", i)
		comps = append(comps, history.Component{ID: "skills/acme/" + name, Change: fetch.ChangeAdded})
		b.Candidates = append(b.Candidates, app.CandidateView{Type: app.Skills, Name: name, Path: "skills/" + name})
		lines = append(lines, app.AddLine{Path: "skills/" + name, Source: "acme"})
	}
	if got := seen(screen{blocks: [][]text{changedComponents(comps, false)}}); got != "  + 16 skills\n  dotcrate history -v names each of them\n" {
		t.Errorf("an update says\n%s", got)
	}
	mustSay(t, "an add", seen(addedScreen(finder{}, nil, b, lines, app.Report{}, nil, false)), "✓ Added 16 components from acme/skills   main @ aaaaaaa\n\n  + acme   16 skills\n")
}

func TestUninstallSaysWhatWentAndWhatStays(t *testing.T) {
	cfg, home := manyHome(t, 3)
	mustDo(t, cfg, home, "install")
	write(t, filepath.Join(home, ".claude", "skills", "s02", "SKILL.md"), "my edit\n")
	for _, rt := range []string{".claude", ".codex"} { // removed by hand, so not by uninstall
		if err := os.RemoveAll(filepath.Join(home, rt, "skills", "s03")); err != nil {
			t.Fatal(err)
		}
	}
	mustSay(t, "uninstall", mustDo(t, cfg, home, "uninstall"), `✓ Removed 2 components from claude and codex

  ! skills/s02   claude   left there, you edited it

→ dotcrate install   puts everything back
`)
	mustSay(t, "a second uninstall", mustDo(t, cfg, home, "uninstall"), "✓ Nothing to remove, DotCrate has nothing installed\n→ dotcrate install\n")
}

// An error comes once: what the same component lacks follows from it.
func TestStatusNamesABrokenComponentOnce(t *testing.T) {
	cfg, home := manyHome(t, 2)
	write(t, filepath.Join(cfg.RepoRoot, "skills", "s01", "SKILL.md"), "no front matter\n")
	mustSay(t, "status", mustDo(t, cfg, home, "status"), `! 1 error and 1 component need attention

  ✗ skills/s01   SKILL.md        frontmatter: missing opening delimiter
  + skills/s02   claude, codex   missing
`)
	for verb, head := range map[string]string{
		"check":   "✗ 1 error\n",
		"install": "✗ Nothing installed, 1 error to fix first\n",
	} {
		out, err := do(cfg, home, verb)
		if err == nil {
			t.Errorf("%s succeeded", verb)
		}
		mustSay(t, verb, out, head+"\n  ✗ skills/s01   SKILL.md   frontmatter: missing opening delimiter\n")
	}
}

// dotcrate check gives each problem a line, and counts what is none.
func TestCheckScreen(t *testing.T) {
	at := func(typ components.Type, origin, name string) components.Component {
		dir := filepath.Join("/r", typ.Dir(), name)
		if origin != components.OriginOwn {
			dir = filepath.Join("/r", "upstream", origin, typ.Dir(), name)
		}
		return components.Component{Type: typ, Origin: origin, Name: name, Path: dir}
	}
	guard, tdd := at(components.Hook, components.OriginOwn, "guard"), at(components.Skill, "acme", "tdd")
	f := finder{cfg: plan.Config{RepoRoot: "/r"}, home: "/h", comps: []components.Component{guard, tdd}}
	in := func(c components.Component, file string) string { return filepath.Join(c.Path, file) }
	warnings := []app.FindingView{
		{Gate: "vetted", Level: "warning", Path: tdd.Path, Message: "acme/tdd is not approved"},
		{Gate: "injection", Level: "warning", Path: in(guard, "HOOK.md"), Message: "line 17: eval"},
		{Gate: "injection", Level: "warning", Path: in(guard, "HOOK.md"), Message: "line 18: base64 decode"},
		{Gate: "static", Level: "warning", Path: in(guard, "g.sh"), Message: "code file flagged for review"},
		{Gate: "static", Level: "warning", Path: in(guard, "h.sh"), Message: "code file flagged for review"},
	}
	mustSay(t, "warnings", seen(checkScreen(f, warnings, false)), `✓ No errors, 5 warnings

  ! skills/tdd   acme   not approved yet

  Suspicious lines, read them once
  ! hooks/guard   HOOK.md:17, 18   eval, base64 decode

  2 code files in 1 component, -v lists them
`)
	mustHave(t, "warnings -v", seen(checkScreen(f, warnings, true)), "\n  2 code files in 1 component\n    hooks/guard   g.sh\n    hooks/guard   h.sh\n")
	errs := append(warnings[:1:1],
		app.FindingView{Gate: "plan", Level: "error", Path: "compose", Message: "planner codex: hook guard: bad \x1b[2J event"},
		app.FindingView{Gate: "static", Level: "error", Path: in(tdd, "SKILL.md"), Message: "no name", Unselected: true})
	mustSay(t, "errors", seen(checkScreen(f, errs, false)), `✗ 2 errors, 1 warning

  ✗ install.yml   codex      hook guard: bad \x1b[2J event
  ✗ skills/tdd    SKILL.md   no name (no runtime selects it)

  ! skills/tdd   acme   not approved yet
`)
	own := []app.FindingView{{Gate: "plan", Level: "error", Path: "compose", Message: "planner pi: install.yml selects agents for runtime pi, which has no place for them"}}
	mustSay(t, "an error that names install.yml", seen(checkScreen(f, own, false)), "✗ 1 error\n\n  ✗ install.yml   pi   selects agents for runtime pi, which has no place for them\n")
	mustSay(t, "nothing", seen(checkScreen(f, nil, false)), "✓ No problems found\n")
}

// An install can run where others read along, so a value that can be a secret
// is never shown, and a long one is left out: the ends of two can differ.
func TestSettingsValuesThatAreShown(t *testing.T) {
	for _, c := range []struct {
		key, old, new, want string
	}{
		{"/model", `"opus"`, `"sonnet"`, `: "opus" → "sonnet"`},
		{"/model", "", `"opus"`, `: "opus"`},
		{"/tui/theme", `"dark"`, "", `: "dark"`},
		{"/env/GITHUB", "", `"ghp_x"`, ""},
		{"/mcp/x/headers/X-Auth", "", `"x"`, ""},
		{"/apiKeyHelper", "", `"x"`, ""},
		{"/provider/x/options/apiKey", "", `"x"`, ""},
		{"/hooks/Stop", "", `[]`, ""},
		{"/statusLine/command", "", `"x"`, ""},
		{"/permissions/allow", `["a"]`, `["a","` + strings.Repeat("b", 40) + `"]`, ""},
		{"/name", "", "\"a\x1b[2J\"", `: "a\x1b[2J"`},
		{"/passphrase", "", `"x"`, ""},
		{"/x/cookie", "", `"x"`, ""},
		{"/github/pat", "", `"x"`, ""},
		{"/githubPat", "", `"x"`, ""},
		{"/pathToTheme", "", `"x"`, `: "x"`},
		{"/webhook", "", `"x"`, ""},
		{"/pwd", "", `"x"`, ""},
		{"/x/access", "", `"x"`, ""},
		{"/x/refresh", "", `"x"`, ""},
		{"/dbCreds", "", `"x"`, ""},
		{"/jwt", "", `"x"`, ""},
		{"/x/otp", "", `"x"`, ""},
		{"/psk", "", `"x"`, ""},
		{"/pin", "", `"x"`, ""},
		{"/githubPAT", "", `"x"`, ""},
		{"/GH_PAT", "", `"x"`, ""},
		{"/connectionString", "", `"x"`, ""},
		{"/notify", "", `["say","x"]`, ""},
		{"/upstream", "", `"http://u:p@h"`, ""}, // an address can hold one
		{"/pinned", "", `"x"`, `: "x"`},
		{"/pattern", "", `"x"`, `: "x"`},
		{"/tui/notifications", "", `"x"`, `: "x"`},
		{"/includeCoAuthoredBy", "true", "false", ": true → false"},
	} {
		if got := values(core.KeyChange{Key: c.key, Old: c.old, New: c.new}); got != c.want {
			t.Errorf("%s: %q, want %q", c.key, got, c.want)
		}
	}
	if got := values(core.KeyChange{Key: "/servers", New: `[{t = "x"}]`, Fields: []string{"name", "token"}}); got != "" {
		t.Errorf("a secret below a key: %q", got)
	}
	for _, c := range []struct {
		k    core.KeyChange
		want string
	}{
		{core.KeyChange{Key: "/model", Op: core.ChangeSet, Old: `"opus"`, New: `"sonnet"`}, ""}, // the line has them
		{core.KeyChange{Key: "/env/TOKEN", Op: core.ChangeSet, Old: `"a"`, New: `"b"`}, "value left out, it can be a secret"},
		{core.KeyChange{Key: "/deny", Op: core.ChangeSet, Old: strings.Repeat("o", 40), New: "n", OldItems: []string{`"a"`, `"a"`, `"b"`, `"\u001b[2J"`}, NewItems: []string{`"b"`, `"a"`, `{c = 1}`}}, `- "a"|- "\u001b[2J"|+ {c = 1}`},
		{core.KeyChange{Key: "/deny", Op: core.ChangeSet, Old: strings.Repeat("o", 40), New: "n", OldItems: []string{"1", "2"}, NewItems: []string{"2", "1"}}, "the same entries in another order"},
		{core.KeyChange{Key: "/about", Op: core.ChangeAdd, New: `"a sentence that does not fit in a line"`}, `+ "a sentence that does not fit in a line"`},
		{core.KeyChange{Key: "/about", Op: core.ChangeRemove, Old: strings.Repeat("o", 40), OldItems: []string{"1", "2"}}, "- 1|- 2"},
		{core.KeyChange{Key: "/about", Op: core.ChangeLeave, Old: `"a sentence that does not fit in a line"`}, ""}, // nothing happens to it
	} {
		var got []string
		for _, l := range longValues(c.k) {
			got = append(got, strings.TrimSpace(ansi.Strip(string(l))))
		}
		if strings.Join(got, "|") != c.want {
			t.Errorf("%s %s: %q, want %q", c.k.Op, c.k.Key, got, c.want)
		}
	}
	if got := keyName("/projects/~1home~1me/a~0b"); got != "projects./home/me.a~b" {
		t.Errorf("keyName = %q", got)
	}
}

// People paste the commands that dotcrate shows, and the words in them come
// from other people.
func TestAShownCommandHoldsOnlyPlainWords(t *testing.T) {
	for s, want := range map[string]string{
		"https://github.com/acme/skills.git": "https://github.com/acme/skills.git",
		"git@github.com:acme/skills":         "git@github.com:acme/skills",
		"skills/tdd":                         "skills/tdd",
		"https://me:pw@example.com/x":        "<url>",
		"https://token@example.com/x":        "<url>",
		"x;touch pwned":                      "<url>",
		"$(touch pwned)":                     "<url>",
		"--upload-pack=pwned":                "<url>",
		"a b":                                "<url>",
		"":                                   "<url>",
	} {
		if got := word(s, "<url>"); got != want {
			t.Errorf("word(%q) = %q, want %q", s, got, want)
		}
	}
	for url, want := range map[string]string{
		"https://github.com/acme/skills.git": "acme/skills",
		"git@github.com:acme/skills.git":     "acme/skills",
		"https://me:pw@example.com/a/b":      "a/b",
		"https://me:pw@example.com":          "https://example.com",
	} {
		if got := repository(url); got != want {
			t.Errorf("repository(%q) = %q, want %q", url, got, want)
		}
	}
}
