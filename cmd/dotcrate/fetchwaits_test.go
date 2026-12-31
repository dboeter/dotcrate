package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/vet/vettest"
)

// While a source waits for its fetch, what somebody did at a runtime stays
// visible, and so does an error that no fetch solves.
func TestAWaitingSourceHidesNothingElse(t *testing.T) {
	const (
		away  = "named in sources.yml and dotcrate.lock but missing from upstream/\n"
		next  = "→ dotcrate install   fetches src-a first\n"
		first = "Install would fetch src-a first, only then it is clear what changes\n\n"
		more  = "\n  ! Install fetches src-a first, which can change more than this shows\n"
		edit  = "edited there, install can replace your edit\n"
	)
	type config struct {
		plan.Config
		home string
	}
	installed := func(c config, path string) string { return filepath.Join(c.home, ".claude", filepath.FromSlash(path)) }
	selects := func(t *testing.T, c config, which string) {
		write(t, filepath.Join(c.RepoRoot, "install.yml"), "runtimes:\n  claude:\n"+which)
	}
	for name, c := range map[string]struct {
		before, after func(t *testing.T, c config) // the install, and the loss of the source
		want          map[string]string
	}{
		"a borrowed skill is edited": {
			after: func(t *testing.T, c config) { write(t, installed(c, "skills/gamma/SKILL.md"), "mine\n") },
			want: map[string]string{
				"status":            "! 1 error and 1 component need attention\n\n  ✗ src-a                   " + away + "  ! skills/gamma   claude   " + edit + "\n" + next,
				"install --dry-run": first + "  ! skills/gamma   claude   " + edit + "\n→ dotcrate install\n",
			},
		},
		"a link is in the place of its file": {
			after: func(t *testing.T, c config) {
				at := installed(c, "skills/gamma/SKILL.md")
				if err := os.Rename(at, at+".old"); err != nil {
					t.Fatal(err)
				}
				link(t, at+".old", at)
			},
			want: map[string]string{
				"status":            "! 1 error and 1 component need attention\n\n  ✗ src-a                   " + away + "  ! skills/gamma   claude   something else is in its place\n\n" + next,
				"install --dry-run": first + "  ! skills/gamma   claude   something else is in its place\n\n→ dotcrate install\n",
			},
		},
		"a linked directory is in the place of the skill": {
			after: func(t *testing.T, c config) {
				at := installed(c, "skills/gamma")
				if err := os.Rename(at, filepath.Join(c.home, "gamma")); err != nil {
					t.Fatal(err)
				}
				link(t, filepath.Join(c.home, "gamma"), at)
			},
			want: map[string]string{
				"status": "! 1 error and 1 file need attention\n\n  ✗ src-a                             " + away +
					"  ✗ ~/.claude/skills/gamma   claude   a link to ~/gamma, DotCrate needs a real directory\n\n→ dotcrate import   says whose the links are\n",
				"install --dry-run": "✗ Install would stop, something is in the way\n\n  ✗ ~/.claude/skills/gamma   claude   a link to ~/gamma, DotCrate needs a real directory\n" +
					more + "\n→ dotcrate import   says whose the links are\n",
			},
		},
		"a directory is in the place of its file": {
			after: func(t *testing.T, c config) {
				at := installed(c, "skills/gamma/SKILL.md")
				if err := os.Rename(at, at+".old"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(at, 0o755); err != nil {
					t.Fatal(err)
				}
			},
			want: map[string]string{
				"status":            "! 1 error and 1 component need attention\n\n  ✗ src-a                   " + away + "  ! skills/gamma   claude   something else is in its place\n\n" + next,
				"install --dry-run": first + "  ! skills/gamma   claude   something else is in its place\n\n→ dotcrate install\n",
			},
		},
		"a hook is taken out of the settings": {
			after: func(t *testing.T, c config) { write(t, installed(c, "settings.json"), "{}\n") },
			want: map[string]string{
				"status":            "! 1 error and 1 setting need attention\n\n  ✗ src-a                    " + away + "  + settings.json   claude   hooks.Stop, missing\n\n" + next,
				"install --dry-run": "1 setting would change\n\n  + settings.json   claude   hooks.Stop\n" + more + "\n→ dotcrate install\n",
			},
		},
		"names in install.yml": {
			before: func(t *testing.T, c config) { selects(t, c, "    skills: [alpha, gamma]\n") },
			after: func(t *testing.T, c config) {
				write(t, installed(c, "skills/alpha/SKILL.md"), "mine\n")
				write(t, installed(c, "skills/gamma/SKILL.md"), "mine\n")
			},
			want: map[string]string{
				"status":            "! 1 error and 2 components need attention\n\n  ✗ src-a                   " + away + "  ! skills/alpha   claude   " + edit + "  ! skills/gamma   claude   " + edit + "\n" + next,
				"install --dry-run": "✗ Install fetches src-a first, only then it is clear what changes\n\n  ! skills/alpha   claude   " + edit + "  ! skills/gamma   claude   " + edit + "\n→ dotcrate install\n",
			},
		},
		"nothing else is left to select": {
			before: func(t *testing.T, c config) { selects(t, c, "    skills: {all: true, exclude: [alpha]}\n") },
			want: map[string]string{
				"status":            "! 1 error needs attention\n\n  ✗ src-a   " + away + "\n" + next,
				"install --dry-run": "✗ Install fetches src-a first, only then it is clear what changes\n→ dotcrate install\n",
			},
		},
		"a file that is not there": {
			after: func(t *testing.T, c config) {
				selects(t, c, "    skills: all\n    hooks: all\n    instructions: missing.md\n")
			},
			want: map[string]string{
				"status":            "! 2 errors need attention\n\n  ✗ src-a                  " + away + "  ✗ install.yml   claude   instructions \"missing.md\" for runtime claude is not a file in the config\n",
				"install --dry-run": "✗ Install would stop, 1 error to fix first\n\n  ✗ install.yml   claude   instructions \"missing.md\" for runtime claude is not a file in the config\n" + more,
			},
		},
		"an own hook with an error": {
			after: func(t *testing.T, c config) {
				write(t, filepath.Join(c.RepoRoot, "hooks", "g", "HOOK.md"), strings.Replace(claudeStop, "Stop:", "Stopp:", 1))
			},
			want: map[string]string{
				"status":            "! 2 errors need attention\n\n  ✗ src-a               " + away + "  ✗ hooks/g   HOOK.md   claude block: unknown claude event \"Stopp\"\n",
				"install --dry-run": "✗ Install would stop, 1 error to fix first\n\n  ✗ hooks/g   HOOK.md   claude block: unknown claude event \"Stopp\"\n" + more,
			},
		},
		"another error in an own skill": {
			before: func(t *testing.T, c config) { selects(t, c, "    skills: [alpha, gamma]\n") },
			after: func(t *testing.T, c config) {
				write(t, filepath.Join(c.RepoRoot, "skills", "alpha", "SKILL.md"), "no front matter\n")
			},
			want: map[string]string{
				"uninstall":         "✗ Nothing removed, src-a must be fetched first\n" + next,
				"status --runtimes": "✗ Nothing checked, src-a must be fetched first\n" + next,
			},
		},
		"a hook that an own hook requires": {
			before: func(t *testing.T, c config) {
				write(t, filepath.Join(c.RepoRoot, "upstream", "src-a", "hooks", "lib", "HOOK.md"), "---\ndescription: shared\n---\n")
				write(t, filepath.Join(c.RepoRoot, "hooks", "g", "HOOK.md"), strings.Replace(claudeStop, "claude:", "requires: [lib]\nclaude:", 1))
				vettest.Approve(c.RepoRoot)
			},
			want: map[string]string{
				"status":    "! 1 error needs attention\n\n  ✗ src-a   " + away + "\n" + next,
				"uninstall": "✗ Nothing removed, src-a must be fetched first\n" + next,
			},
		},
	} {
		for args, want := range c.want {
			t.Run(name+"/"+args, func(t *testing.T) {
				cfg, home := vendoredRepo(t)
				at := config{cfg, home}
				write(t, filepath.Join(cfg.RepoRoot, "hooks", "g", "HOOK.md"), claudeStop)
				write(t, filepath.Join(cfg.RepoRoot, "hooks", "g", "g.sh"), "exit 0\n")
				selects(t, at, "    skills: all\n    hooks: all\n")
				vettest.Approve(cfg.RepoRoot)
				if c.before != nil {
					c.before(t, at)
				}
				mustDo(t, cfg, home, "install")
				upstream := filepath.Join(cfg.RepoRoot, "upstream")
				if err := os.Rename(upstream, upstream+".away"); err != nil {
					t.Fatal(err)
				}
				if c.after != nil {
					c.after(t, at)
				}
				mustSay(t, args, outputOf(cfg, home, strings.Fields(args)...), want)
			})
		}
	}
}

// In a long list each source keeps a line of its own, with its name.
func TestALongListNamesEachSource(t *testing.T) {
	items := changedSources([]string{"one", "two"}, nil)
	for i := range foldAbove + 1 {
		items = append(items, item{kind: kindSkill, name: fmt.Sprint(i), where: "claude", mark: changed, why: "out of date"})
	}
	var s screen
	s.list(items, false, "")
	mustSay(t, "the list", seen(screen{head: "h", blocks: s.blocks}), "h\n\n  ~ claude   16 skills   out of date\n\n  ! one   changed since the last fetch\n  ! two   changed since the last fetch\n")
}
