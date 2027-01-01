package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/vet/vettest"
)

// What a source brings is only clear once install has fetched it. So before
// that nobody says that something of it changes, goes or waits. The source has
// a line of its own, and install is next.
func TestNothingIsSaidOfASourceBeforeItsFetch(t *testing.T) {
	for _, bin := range []string{"git", "vendir"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not on PATH")
		}
	}
	home, src := t.TempDir(), t.TempDir()
	cfg := plan.Config{RepoRoot: filepath.Join(home, "cfg")}
	if err := initRepo(cfg.RepoRoot, home); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\n    hooks: all\n")
	mine := filepath.Join(cfg.RepoRoot, "skills", "mine", "SKILL.md")
	write(t, mine, skillText("mine"))
	for _, name := range []string{"one", "two"} {
		write(t, filepath.Join(src, "skills", name, "SKILL.md"), skillText(name))
	}
	write(t, filepath.Join(src, "hooks", "guard", "HOOK.md"), claudeStop)
	write(t, filepath.Join(src, "hooks", "guard", "g.sh"), "exit 0\n")
	url := gitSource(t, src)
	mustDo(t, cfg, home, "add", url, "--name", "acme", "--pick", "one,two,guard")
	vettest.Approve(cfg.RepoRoot)
	mustDo(t, cfg, home, "install")

	acme := filepath.Join(cfg.RepoRoot, "upstream", "acme")
	one := filepath.Join(acme, "skills", "one", "SKILL.md")
	const (
		next    = "→ dotcrate install   fetches acme first\n"
		clean   = "✓ 4 components installed, nothing to do\n"
		first   = "Install would fetch acme first, only then it is clear what changes\n→ dotcrate install\n"
		gone    = "! acme   not fetched yet\n"
		changed = "! acme   changed since the last fetch\n"
	)
	away := func() {
		if err := os.Rename(acme, filepath.Join(t.TempDir(), "acme")); err != nil {
			t.Fatal(err)
		}
	}
	// A script goes by the plan and the exit code (ADR 0024). So the dry run
	// fails when install would refuse the source as it is here.
	dry := func(name string, fails bool, want string) {
		t.Helper()
		for _, verbose := range []bool{false, true} {
			args := []string{"install", "--dry-run", "-v"}
			if !verbose {
				args = args[:2]
			}
			out, err := do(cfg, home, args...)
			if errors.Is(err, errReported) != fails || err != nil && !fails {
				t.Errorf("%s: %v = %v", name, args, err)
			}
			if !verbose {
				mustSay(t, name+": the dry run", out, want)
			}
		}
	}
	for _, c := range []struct {
		name   string
		change func()
		status string
		waits  bool // something in the source is not approved as it is now
	}{
		{"the source is gone", away, "! 1 source needs attention\n\n  " + gone, false},
		{"a file changed", func() { write(t, one, skillText("one")+"more\n") }, "! 1 source needs attention\n\n  " + changed, true},
		{"a file is broken", func() { write(t, one, "no front matter\n") }, "! 1 source needs attention\n\n  " + changed, true},
		{"a file is gone", func() { _ = os.Remove(one) }, "! 1 source needs attention\n\n  " + changed, false},
		{"a link is in it", func() { link(t, one, filepath.Join(filepath.Dir(one), "l")) }, "! 1 source needs attention\n\n  " + changed, true},
	} {
		c.change()
		mustSay(t, c.name+": status", mustDo(t, cfg, home, "status"), c.status+"\n"+next)
		if _, err := do(cfg, home, "status", "--strict"); !errors.Is(err, errReported) {
			t.Errorf("%s: status --strict = %v", c.name, err)
		}
		dry(c.name, true, first)
		lines, _, _ := strings.Cut(outputOf(cfg, home, "install", "--dry-run", "-v"), "\n\n")
		if two := strings.Contains(lines, "# acme/two, selected by all"); two == (c.name == "the source is gone") || !strings.Contains(lines, "# own/mine, selected by all") {
			t.Errorf("%s: the plan is\n%s", c.name, lines)
		}
		for _, args := range [][]string{{"review"}, {"review", "skills/one"}} {
			out, err := do(cfg, home, args...)
			if !strings.HasSuffix(out, " Nothing to review yet\n"+next) || c.waits && !errors.Is(err, errReported) {
				t.Errorf("%s: %v = %v\n%s", c.name, args, err, out)
			}
		}
		if c.waits { // the other one is approved as it is now
			mustSay(t, c.name+": a review of another", mustDo(t, cfg, home, "review", "skills/two"), "✓ Approved already\n"+next)
		}
		for _, args := range [][]string{{"check"}, {"add", "acme"}} { // a browse cannot see what of it is here
			if out := outputOf(cfg, home, args...); !strings.HasSuffix(out, "\n"+next) || strings.Count(out, "→") != 1 {
				t.Errorf("%s: %v says\n%s", c.name, args, out)
			}
		}
		mustHave(t, c.name+": install", mustDo(t, cfg, home, "install"), "✓ Already up to date, 4 components\n")
		mustHave(t, c.name+": status after it", mustDo(t, cfg, home, "status"), clean)
	}

	// one that keeps the config from a plan is of the source too
	for name, doc := range map[string]string{
		"a broken hook": "no front matter\n", "a hook for another runtime": codexStop,
		"a hook requires another": strings.Replace(claudeStop, "claude:", "requires: [lib]\nclaude:", 1),
	} {
		write(t, filepath.Join(acme, "hooks", "guard", "HOOK.md"), doc)
		mustSay(t, name+": status", mustDo(t, cfg, home, "status"), "! 1 source needs attention\n\n  "+changed+"\n"+next)
		dry(name, true, first)
		mustSay(t, name+": uninstall", outputOf(cfg, home, "uninstall"), "✗ Nothing removed, acme must be fetched first\n"+next)
		mustHave(t, name+": install", mustDo(t, cfg, home, "install"), "✓ Already up to date, 4 components\n")
	}

	// and so is what only the plan sees: an agent definition that a runtime cannot
	// have, and a file that an own hook runs
	yml := filepath.Join(cfg.RepoRoot, "install.yml")
	all := read(t, yml)
	write(t, yml, all+"  codex:\n    agents: all\n")
	write(t, filepath.Join(acme, "agents", "aide.md"), "---\nname: aide\ndescription: d\nskills: one\n---\n")
	mustSay(t, "an agent definition: status", mustDo(t, cfg, home, "status"), "! 1 source needs attention\n\n  "+changed+"\n"+next)
	dry("an agent definition", true, first)
	mustDo(t, cfg, home, "install")
	write(t, yml, all)
	own := filepath.Join(cfg.RepoRoot, "hooks", "own")
	write(t, filepath.Join(own, "HOOK.md"), strings.NewReplacer("claude:", "requires: [guard]\nclaude:", "{dir}/", "{dir}/../guard/").Replace(claudeStop))
	mustDo(t, cfg, home, "install")
	if err := os.Remove(filepath.Join(acme, "hooks", "guard", "g.sh")); err != nil {
		t.Fatal(err)
	}
	mustSay(t, "a file of a hook: status", mustDo(t, cfg, home, "status"), "! 1 source needs attention\n\n  "+changed+"\n"+next)
	dry("a file of a hook", true, first)
	mustSay(t, "a file of a hook: uninstall", outputOf(cfg, home, "uninstall"), "✗ Nothing removed, acme must be fetched first\n"+next)
	if err := os.Rename(own, filepath.Join(t.TempDir(), "own")); err != nil {
		t.Fatal(err)
	}
	mustDo(t, cfg, home, "install")

	// a component of it that is changed and not approved is no reason for a review
	settings := filepath.Join(home, ".claude", "settings.json")
	was := read(t, settings)
	write(t, settings, "{\n")
	write(t, one, skillText("one")+"more\n")
	for _, args := range [][]string{{"status"}, {"install", "--dry-run"}} {
		if out := outputOf(cfg, home, args...); strings.Contains(out, "→") || !strings.Contains(out, "✗ settings.json") {
			t.Errorf("with something in the way, %v says\n%s", args, out)
		}
	}
	mustSay(t, "with something in the way, review", outputOf(cfg, home, "review"), "! Nothing to review yet\n→ dotcrate status   says what is in the way of dotcrate install\n")
	write(t, filepath.Join(home, ".claude", "skills", "foreign", "SKILL.md"), skillText("foreign"))
	mustHave(t, "with something in the way, the preview of an import", mustDo(t, cfg, home, "import", "skills/foreign", "--from", "claude", "-v"),
		"cannot run yet, also without this import: dotcrate install --dry-run says why\n      ✗ ~/.claude/settings.json: not one valid JSON object\n")
	write(t, settings, was)
	mustDo(t, cfg, home, "install")

	// add cannot tell what the config has of it, also with an error elsewhere,
	// and an import says nothing of what goes
	away()
	for _, broken := range []bool{false, true} {
		if broken {
			write(t, mine, "no front matter\n")
		}
		for _, at := range []string{"acme", url} {
			if out := outputOf(cfg, home, "add", at); !strings.HasSuffix(out, "\n"+next) || strings.Count(out, "→") != 1 {
				t.Errorf("broken %v: add %s says\n%s", broken, at, out)
			}
		}
		out := mustDo(t, cfg, home, "import", "skills/foreign", "--from", "claude")
		mustHave(t, "the preview of an import", out, "  install   first fetches acme, only then it is clear what else changes\n")
		if strings.Contains(out, "to delete") || strings.Contains(out, "cannot run yet") != broken {
			t.Errorf("broken %v: the preview of an import says\n%s", broken, out)
		}
	}
	write(t, mine, skillText("mine"))
	mustDo(t, cfg, home, "install")

	// a name that is unknown now is no error in install.yml
	for name, c := range map[string]struct {
		selects string
		change  func()
		status  string
	}{
		"in a list, the source is gone": {"    skills: [mine, one, two]\n", away, "! 1 source needs attention\n\n  " + gone},
		"in a list, a skill is gone":    {"    skills: [mine, one, two]\n", func() { _ = os.Rename(filepath.Dir(one), filepath.Join(t.TempDir(), "one")) }, "! 1 source needs attention\n\n  " + changed},
		"left out, the source is gone": {"    skills: {all: true, exclude: [two]}\n", away,
			"! 1 component and 1 source need attention\n\n  ! acme                  not fetched yet\n  - skills/two   claude   no longer selected\n"},
		"overridden, the source is gone": {"    skills: all\noverrides:\n  acme/one: uno\n", away, "! 1 source needs attention\n\n  " + gone},
	} {
		write(t, yml, "runtimes:\n  claude:\n    hooks: all\n"+c.selects)
		c.change()
		mustSay(t, name+": status", mustDo(t, cfg, home, "status"), c.status+"\n"+next)
		for verb, what := range map[string]string{"uninstall": "removed", "status --runtimes": "checked"} {
			mustSay(t, name+": "+verb, outputOf(cfg, home, strings.Fields(verb)...), "✗ Nothing "+what+", acme must be fetched first\n"+next)
		}
		write(t, yml, all)
		mustDo(t, cfg, home, "install")
	}

	// what is the user's own is clear already
	away()
	write(t, mine, skillText("mine")+"more\n")
	mustSay(t, "an own change: status", mustDo(t, cfg, home, "status"), "! 1 component and 1 source need attention\n\n"+
		"  ! acme                   not fetched yet\n  ~ skills/mine   claude   out of date\n\n"+next)
	dry("an own change", true,
		"1 component would change\n\n  ~ skills/mine   claude\n\n  ! Install fetches acme first, which can change more than this shows\n\n→ dotcrate install\n")
	mustDo(t, cfg, home, "install")

	// what is here can be all that there is, as when sources.yml asks for more
	sources := filepath.Join(cfg.RepoRoot, "sources.yml")
	asks := read(t, sources)
	write(t, sources, strings.Replace(asks, "{one,two}", "{one,three,two}", 1))
	dry("more is asked for", false, first)
	mustDo(t, cfg, home, "install")

	// an edit of what the source brings stays in sight, but the fetch can leave
	// nothing that replaces it, as when sources.yml does not ask for it any more
	write(t, filepath.Join(home, ".claude", "skills", "one", "SKILL.md"), "my edit\n")
	write(t, sources, strings.Replace(asks, "{one,two}", "two", 1))
	write(t, filepath.Join(acme, "skills", "two", "SKILL.md"), skillText("two")+"more\n")
	mustSay(t, "an edit: status", mustDo(t, cfg, home, "status"), "! 1 component and 1 source need attention\n\n"+
		"  ! acme                  changed since the last fetch\n  ! skills/one   claude   edited there, install can replace your edit\n\n"+next)
	dry("an edit", true,
		strings.Replace(first, "\n", "\n\n  ! skills/one   claude   edited there, install can replace your edit\n\n", 1))
	mustSay(t, "an edit: install", mustDo(t, cfg, home, "install"),
		"✓ Installed, nothing to write, DotCrate stopped managing 1 component\n\n  Fetched acme first, as dotcrate.lock has it\n\n  ! skills/one   claude   left there, you edited it\n")
}

// Install does not fetch while another source has no pin. The checks say so.
func TestNoFetchIsNextWithoutAPin(t *testing.T) {
	cfg, home := vendoredRepo(t)
	upstream := filepath.Join(cfg.RepoRoot, "upstream")
	if err := os.Rename(upstream, upstream+".away"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(cfg.RepoRoot, "sources.yml"), read(t, filepath.Join(cfg.RepoRoot, "sources.yml"))+"      - path: src-b\n        git:\n          url: https://example.com/b\n          ref: v1\n")
	mustSay(t, "review", mustDo(t, cfg, home, "review"), "! Nothing to review yet\n→ dotcrate check   says what stops the install\n")
	if out := outputOf(cfg, home, "check"); !strings.HasSuffix(out, "\n→ dotcrate update\n") {
		t.Errorf("check says\n%s", out)
	}
}

// A source without a pin is not here before an update. What it brought to the
// runtimes is still selected, so nobody says that this goes.
func TestNothingIsSaidOfASourceBeforeItsPin(t *testing.T) {
	cfg, home := vendoredRepo(t)
	vettest.Approve(cfg.RepoRoot)
	mustDo(t, cfg, home, "install")
	lock := filepath.Join(cfg.RepoRoot, "dotcrate.lock")
	for _, gone := range []string{filepath.Join(cfg.RepoRoot, "upstream"), lock} {
		if err := os.Rename(gone, gone+".away"); err != nil {
			t.Fatal(err)
		}
	}
	const waits = " Nothing to review yet\n→ dotcrate check   says what stops the install\n"
	for _, c := range []struct{ name, lock, why string }{
		{"without a lock", "", "dotcrate.lock is missing"},
		{"without a pin", "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories: []\n", "src-a has no pin yet"},
	} {
		if c.lock != "" {
			write(t, lock, c.lock)
		}
		mustSay(t, c.name+": status", mustDo(t, cfg, home, "status"), "! 1 error needs attention\n\n"+
			"  ✗ src-a   named in sources.yml but missing from upstream/ and dotcrate.lock\n\n→ dotcrate update\n")
		mustSay(t, c.name+": the dry run", outputOf(cfg, home, "install", "--dry-run"), "✗ Install would stop, "+c.why+"\n→ dotcrate update\n")
		mustSay(t, c.name+": review", mustDo(t, cfg, home, "review"), "!"+waits)
		mustSay(t, c.name+": a review of one", outputOf(cfg, home, "review", "skills/gamma"), "✗"+waits)
	}
	yml := filepath.Join(cfg.RepoRoot, "install.yml")
	all := read(t, yml)
	write(t, yml, "runtimes:\n  claude:\n    skills: [alpha, gamma]\n")
	mustSay(t, "with names: status", mustDo(t, cfg, home, "status"), "! 1 error needs attention\n\n"+
		"  ✗ src-a   named in sources.yml but missing from upstream/ and dotcrate.lock\n\n→ dotcrate update\n")
	mustSay(t, "with names: uninstall", outputOf(cfg, home, "uninstall"), "✗ Nothing removed, src-a must be fetched first\n→ dotcrate update\n")
	write(t, yml, all)
	// what is the user's own is clear already
	write(t, filepath.Join(cfg.RepoRoot, "skills", "alpha", "SKILL.md"), skillText("alpha")+"more\n")
	mustSay(t, "an own change: the dry run", outputOf(cfg, home, "install", "--dry-run"),
		"✗ Install would stop, src-a has no pin yet\n\n  Otherwise it would change\n  ~ skills/alpha   claude\n\n→ dotcrate update\n")
}

// Install refuses what nobody approved, also after it has fetched. So a review
// of what is here comes before a source that is not, and says nothing of that.
func TestAReviewComesBeforeTheFetch(t *testing.T) {
	cfg, home := vendoredRepo(t) // with one component to approve
	for name, pin := range map[string]string{"sources.yml": "url: https://example.com/b\n          ref: v1", "dotcrate.lock": "sha: bbbb"} {
		at := filepath.Join(cfg.RepoRoot, name)
		write(t, at, read(t, at)+"      - path: src-b\n        git:\n          "+pin+"\n")
	}
	for args, next := range map[string]string{"status": "", "check": "", "history": "   1 component waits for your approval", "install --dry-run": ""} {
		if out := outputOf(cfg, home, strings.Fields(args)...); !strings.HasSuffix(out, "\n→ dotcrate review"+next+"\n") {
			t.Errorf("%s says\n%s", args, out)
		}
	}
	// what is asked for can be in the source that is not here
	mustSay(t, "a review of something else", outputOf(cfg, home, "review", "skills/delta"), "✗ Nothing to review yet\n→ dotcrate install   fetches src-b first\n")
	out, err := reviewWith(mustLoad(t, cfg, home), "", "y\n", true)
	if err != nil || !strings.HasSuffix(out, "\n✓ Approved\n") {
		t.Errorf("review = %v\n%s", err, out)
	}
	for _, args := range []string{"status", "check", "history", "review"} {
		if out := outputOf(cfg, home, args); !strings.HasSuffix(out, "\n→ dotcrate install   fetches src-b first\n") {
			t.Errorf("after the review, %s says\n%s", args, out)
		}
	}
}
