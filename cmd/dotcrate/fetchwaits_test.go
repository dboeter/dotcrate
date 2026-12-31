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
		away  = "not fetched yet\n"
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
				"status":            "! 1 component and 1 source need attention\n\n  ! src-a                   " + away + "  ! skills/gamma   claude   " + edit + "\n" + next,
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
				"status":            "! 1 component and 1 source need attention\n\n  ! src-a                   " + away + "  ! skills/gamma   claude   something else is in its place\n\n" + next,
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
				"status": "! 1 file and 1 source need attention\n\n  ! src-a                             " + away +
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
				"status":            "! 1 component and 1 source need attention\n\n  ! src-a                   " + away + "  ! skills/gamma   claude   something else is in its place\n\n" + next,
				"install --dry-run": first + "  ! skills/gamma   claude   something else is in its place\n\n→ dotcrate install\n",
			},
		},
		"a hook is taken out of the settings": {
			after: func(t *testing.T, c config) { write(t, installed(c, "settings.json"), "{}\n") },
			want: map[string]string{
				"status":            "! 1 setting and 1 source need attention\n\n  ! src-a                    " + away + "  + settings.json   claude   hooks.Stop, missing\n\n" + next,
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
				"status":            "! 2 components and 1 source need attention\n\n  ! src-a                   " + away + "  ~ skills/alpha   claude   edited there, install replaces your edit\n  ! skills/gamma   claude   " + edit + "\n" + next,
				"install --dry-run": "1 component would change\n\n  ~ skills/alpha   claude   replaces your edit, after a backup\n  ! skills/gamma   claude   " + edit + more + "\n→ dotcrate install\n",
			},
		},
		"nothing else is left to select": {
			before: func(t *testing.T, c config) { selects(t, c, "    skills: {all: true, exclude: [alpha]}\n") },
			want: map[string]string{
				"status":            "! 1 source needs attention\n\n  ! src-a   " + away + "\n" + next,
				"install --dry-run": strings.TrimSuffix(first, "\n") + "→ dotcrate install\n",
			},
		},
		"a file that is not there": {
			after: func(t *testing.T, c config) {
				selects(t, c, "    skills: all\n    hooks: all\n    instructions: missing.md\n")
			},
			want: map[string]string{
				"status":            "! 1 error and 1 source need attention\n\n  ✗ install.yml   claude   instructions \"missing.md\" for runtime claude is not a file in the config\n  ! src-a                  " + away,
				"install --dry-run": "✗ Install would stop, 1 error to fix first\n\n  ✗ install.yml   claude   instructions \"missing.md\" for runtime claude is not a file in the config\n" + more,
			},
		},
		"an own hook with an error": {
			after: func(t *testing.T, c config) {
				write(t, filepath.Join(c.RepoRoot, "hooks", "g", "HOOK.md"), strings.Replace(claudeStop, "Stop:", "Stopp:", 1))
			},
			want: map[string]string{
				"status":            "! 1 error and 1 source need attention\n\n  ✗ hooks/g   HOOK.md   claude block: unknown claude event \"Stopp\"\n  ! src-a               " + away,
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
				"status":    "! 1 source needs attention\n\n  ! src-a   " + away + "\n" + next,
				"uninstall": "✗ Nothing removed, src-a must be fetched first\n" + next,
			},
		},
		// no fetch brings back what install.yml does not ask for any more
		"a runtime is taken out": {
			before: func(t *testing.T, c config) {
				selects(t, c, "    skills: all\n    hooks: all\n  codex:\n    skills: all\n")
			},
			after: func(t *testing.T, c config) { selects(t, c, "    skills: all\n    hooks: all\n") },
			want: map[string]string{
				"status":            "! 2 components and 1 source need attention\n\n  ! src-a                  " + away + "  - skills/alpha   codex   no longer selected\n  - skills/gamma   codex   no longer selected\n\n" + next,
				"install --dry-run": "2 components would change\n\n  - skills/alpha   codex\n  - skills/gamma   codex\n" + more + "\n→ dotcrate install\n",
			},
		},
		"the hooks are taken out": {
			after: func(t *testing.T, c config) { selects(t, c, "    skills: all\n") },
			want: map[string]string{
				"status":            "! 1 component and 1 source need attention\n\n  ! src-a              " + away + "  - hooks/g   claude   no longer selected\n\n" + next,
				"install --dry-run": "1 component would change\n\n  - hooks/g   claude\n" + more + "\n→ dotcrate install\n",
			},
		},
		"an own skill is taken out of a list": {
			before: func(t *testing.T, c config) { selects(t, c, "    skills: [alpha, gamma]\n") },
			after:  func(t *testing.T, c config) { selects(t, c, "    skills: [gamma]\n") },
			want: map[string]string{
				"status":            "! 1 component and 1 source need attention\n\n  ! src-a                   " + away + "  - skills/alpha   claude   no longer selected\n\n" + next,
				"install --dry-run": "1 component would change\n\n  - skills/alpha   claude\n" + more + "\n→ dotcrate install\n",
			},
		},
		"a borrowed skill is left out": {
			after: func(t *testing.T, c config) {
				selects(t, c, "    skills: {all: true, exclude: [gamma]}\n    hooks: all\n")
			},
			want: map[string]string{
				"status": "! 1 component and 1 source need attention\n\n  ! src-a                   " + away + "  - skills/gamma   claude   no longer selected\n\n" + next,
			},
		},
		"an own skill loses a file": {
			before: func(t *testing.T, c config) {
				write(t, filepath.Join(c.RepoRoot, "skills", "alpha", "ref.md"), "more\n")
			},
			after: func(t *testing.T, c config) {
				at := filepath.Join(c.RepoRoot, "skills", "alpha", "ref.md")
				if err := os.Rename(at, filepath.Join(c.home, "ref.md")); err != nil {
					t.Fatal(err)
				}
			},
			want: map[string]string{
				"status":            "! 1 component and 1 source need attention\n\n  ! src-a                   " + away + "  ~ skills/alpha   claude   out of date\n\n" + next,
				"install --dry-run": "1 component would change\n\n  ~ skills/alpha   claude\n" + more + "\n→ dotcrate install\n",
			},
		},
		// a settings file that nobody can read stops an install only when
		// something can still have a key for it
		"the settings of a runtime that is taken out": {
			before: func(t *testing.T, c config) {
				write(t, filepath.Join(c.RepoRoot, "hooks", "g", "HOOK.md"), strings.Replace(claudeStop, "claude:", strings.TrimSuffix(strings.SplitN(codexStop, "\n", 3)[2], "---\n")+"claude:", 1))
				selects(t, c, "    skills: all\n    hooks: all\n  codex:\n    hooks: all\n")
			},
			after: func(t *testing.T, c config) {
				write(t, filepath.Join(c.home, ".codex", "hooks.json"), "{\n")
				selects(t, c, "    skills: all\n    hooks: all\n")
			},
			want: map[string]string{
				"status": "! 1 component, 1 settings file and 1 source need attention\n\n  ! src-a                " + away + "  - hooks/g      codex   no longer selected\n" +
					"  ! hooks.json   codex   stays as it is, no longer managed: not one valid JSON object\n\n" + next,
				"install --dry-run": "1 component would change\n\n  - hooks/g      codex\n  ! hooks.json   codex   stays as it is, no longer managed: not one valid JSON object\n" + more + "\n→ dotcrate install\n",
			},
		},
		"the settings of a runtime that has its hooks in another file": {
			before: func(t *testing.T, c config) {
				write(t, filepath.Join(c.RepoRoot, "hooks", "g", "HOOK.md"), strings.Replace(claudeStop, "claude:", strings.TrimSuffix(strings.SplitN(codexStop, "\n", 3)[2], "---\n")+"claude:", 1))
				write(t, filepath.Join(c.RepoRoot, "codex.toml"), "model = \"x\"\n")
				selects(t, c, "    skills: all\n    hooks: all\n  codex:\n    hooks: all\n    settings: codex.toml\n")
			},
			after: func(t *testing.T, c config) {
				write(t, filepath.Join(c.home, ".codex", "config.toml"), "[\n")
				selects(t, c, "    skills: all\n    hooks: all\n  codex:\n    hooks: all\n")
			},
			want: map[string]string{
				"status":            "! 1 settings file and 1 source need attention\n\n  ! src-a                 " + away + "  ! config.toml   codex   stays as it is, no longer managed: not valid TOML at line 1\n\n" + next,
				"install --dry-run": "Nothing to write, DotCrate would stop managing 1 settings file\n\n  ! config.toml   codex   stays as it is, no longer managed: not valid TOML at line 1\n" + more + "\n→ dotcrate install\n",
			},
		},
		"the settings that a borrowed hook can need": {
			before: func(t *testing.T, c config) {
				hooks := filepath.Join(c.RepoRoot, "upstream", "src-a", "hooks")
				if err := os.Rename(filepath.Join(c.RepoRoot, "hooks"), hooks); err != nil {
					t.Fatal(err)
				}
				vettest.Approve(c.RepoRoot)
			},
			after: func(t *testing.T, c config) { write(t, installed(c, "settings.json"), "{\n") },
			want: map[string]string{
				"status":            "! 1 settings file and 1 source need attention\n\n  ! src-a                    " + away + "  ✗ settings.json   claude   not one valid JSON object\n",
				"install --dry-run": "✗ Install would stop, something is in the way\n\n  ✗ settings.json   claude   not one valid JSON object\n" + more,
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

// An error, a review or something in the way that no fetch solves is known while
// a source is away, also when install.yml names what that source has. Install
// would fetch and then refuse, so it is not the next step.
func TestWhatNoFetchSolvesComesBeforeTheFetch(t *testing.T) {
	const (
		names  = "runtimes:\n  claude:\n    skills: [alpha, delta, gamma]\n"
		all    = "runtimes:\n  claude:\n    skills: all\n"
		more   = "\n  ! Install fetches src-a first, which can change more than this shows\n"
		broken = "SKILL.md   frontmatter: missing opening delimiter"
	)
	for name, c := range map[string]struct {
		yml    string
		change func(t *testing.T, repo, claude string)
		want   map[string]string
	}{
		"an override of an own component that is gone": {
			yml: all + "overrides:\n  own/nope: new\n",
			want: map[string]string{
				"status":            "! 1 error and 1 source need attention\n\n  ✗ install.yml   override key \"own/nope\" matches no discovered component (want origin/name)\n  ! src-a         not fetched yet\n",
				"install --dry-run": "✗ Install would stop, 1 error to fix first\n\n  ✗ install.yml   override key \"own/nope\" matches no discovered component (want origin/name)\n" + more,
				"uninstall":         "✗ Nothing removed, 1 error to fix first\n\n  ✗ install.yml   override key \"own/nope\" matches no discovered component (want origin/name)\n",
			},
		},
		"an override of what another source lacks": {
			yml: names + "overrides:\n  src-a/gamma: g2\n  src-b/nope: new\n",
			want: map[string]string{
				"status":            "! 1 error and 1 source need attention\n\n  ✗ install.yml   override key \"src-b/nope\" matches no discovered component (want origin/name)\n  ! src-a         not fetched yet\n",
				"install --dry-run": "✗ Install would stop, 1 error to fix first\n\n  ✗ install.yml   override key \"src-b/nope\" matches no discovered component (want origin/name)\n" + more,
			},
		},
		"an override to the same name": {
			yml: all + "overrides:\n  src-a/gamma: gamma\n",
			want: map[string]string{
				"status":            "! 1 error and 1 source need attention\n\n  ✗ install.yml   override src-a/gamma renames to its shipped name \"gamma\"; delete it\n  ! src-a         not fetched yet\n",
				"install --dry-run": "✗ Install would stop, 1 error to fix first\n\n  ✗ install.yml   override src-a/gamma renames to its shipped name \"gamma\"; delete it\n" + more,
				"uninstall":         "✗ Nothing removed, 1 error to fix first\n\n  ✗ install.yml   override src-a/gamma renames to its shipped name \"gamma\"; delete it\n",
				"status --runtimes": "✗ Nothing checked, 1 error to fix first\n\n  ✗ install.yml   override src-a/gamma renames to its shipped name \"gamma\"; delete it\n",
			},
		},
		"an override to no name": {
			yml: all + "overrides:\n  src-a/gamma: \"a b\"\n",
			want: map[string]string{
				"install --dry-run": "✗ Install would stop, 1 error to fix first\n\n  ✗ install.yml   override src-a/gamma: installed name \"a b\" is not a plain name (letters, digits, \".\", \"_\", \"-\"; starting with a letter, digit or \"_\")\n" + more,
			},
		},
		"an override of nothing to its own name": {
			yml: all + "overrides:\n  own/nope: nope\n",
			want: map[string]string{
				"uninstall": "✗ Nothing removed, 1 error to fix first\n\n  ✗ install.yml   override key \"own/nope\" matches no discovered component (want origin/name)\n",
				"review":    "✗ Nothing reviewed, 1 error to fix first\n\n  ✗ install.yml   override key \"own/nope\" matches no discovered component (want origin/name)\n",
			},
		},
		"a name twice": {
			yml: strings.Replace(names, "gamma", "gamma, gamma", 1),
			want: map[string]string{
				"status":            "! 1 error and 1 source need attention\n\n  ✗ install.yml   claude   skills: include list names skill \"gamma\" twice\n  ! src-a                  not fetched yet\n",
				"install --dry-run": "✗ Install would stop, 1 error to fix first\n\n  ✗ install.yml   claude   skills: include list names skill \"gamma\" twice\n" + more,
			},
		},
		"a name left out twice": {
			yml: "runtimes:\n  claude:\n    skills: {all: true, exclude: [gamma, gamma]}\n",
			want: map[string]string{
				"install --dry-run": "✗ Install would stop, 1 error to fix first\n\n  ✗ install.yml   claude   skills: exclude repeats \"gamma\"\n" + more,
			},
		},
		"an own skill with an error": {
			yml: names,
			change: func(t *testing.T, repo, claude string) {
				write(t, filepath.Join(repo, "skills", "alpha", "SKILL.md"), "no front matter\n")
			},
			want: map[string]string{
				"status":            "! 1 error and 1 source need attention\n\n  ✗ skills/alpha   " + broken + "\n  ! src-a                     not fetched yet\n",
				"install --dry-run": "✗ Install would stop, 1 error to fix first\n\n  ✗ skills/alpha   " + broken + "\n\n  Otherwise it would change\n  ~ skills/alpha   claude\n" + more,
			},
		},
		"a component to approve": {
			yml: names,
			change: func(t *testing.T, repo, claude string) {
				write(t, filepath.Join(repo, "upstream", "src-b", "skills", "delta", "SKILL.md"), skillText("delta")+"more\n")
			},
			want: map[string]string{
				"status":            "! 1 component and 1 source need attention\n\n  ! src-a                  not fetched yet\n  ! skills/delta   src-b   not approved yet\n\n→ dotcrate review\n",
				"install --dry-run": "✗ Install would stop, skills/delta is not approved\n\n  Otherwise it would change\n  ~ skills/delta   claude\n" + more + "\n→ dotcrate review\n",
				"import":            "✓ Nothing to import\n\n  DotCrate manages 3 components here already\n\n→ dotcrate review\n",
			},
		},
		"a linked directory": {
			yml: names,
			change: func(t *testing.T, repo, claude string) {
				at := filepath.Join(claude, "skills")
				if err := os.Rename(at, at+".old"); err != nil {
					t.Fatal(err)
				}
				link(t, at+".old", at)
			},
			want: map[string]string{
				"status":            "! 1 file and 1 source need attention\n\n  ! src-a                       not fetched yet\n  ✗ ~/.claude/skills   claude   a link to ~/.claude/skills.old, DotCrate needs a real directory\n\n→ dotcrate import   says whose the links are\n",
				"install --dry-run": "✗ Install would stop, something is in the way\n\n  ✗ ~/.claude/skills   claude   a link to ~/.claude/skills.old, DotCrate needs a real directory\n" + more + "\n→ dotcrate import   says whose the links are\n",
			},
		},
		"a file in place of a skill": {
			yml: names,
			change: func(t *testing.T, repo, claude string) {
				at := filepath.Join(claude, "skills", "alpha")
				if err := os.Rename(at, at+".old"); err != nil {
					t.Fatal(err)
				}
				write(t, at, "mine\n")
			},
			want: map[string]string{
				"status":            "! 1 file and 1 source need attention\n\n  ! src-a                             not fetched yet\n  ✗ ~/.claude/skills/alpha   claude   a file, DotCrate needs a directory there; move it away\n",
				"install --dry-run": "✗ Install would stop, something is in the way\n\n  ✗ ~/.claude/skills/alpha   claude   a file, DotCrate needs a directory there; move it away\n" + more,
			},
		},
	} {
		for args, want := range c.want {
			t.Run(name+"/"+args, func(t *testing.T) {
				cfg, home := vendoredRepo(t)
				for file, pin := range map[string]string{"sources.yml": "url: https://example.com/b\n          ref: v1", "dotcrate.lock": "sha: bbbb"} {
					at := filepath.Join(cfg.RepoRoot, file)
					write(t, at, read(t, at)+"      - path: src-b\n        git:\n          "+pin+"\n")
				}
				write(t, filepath.Join(cfg.RepoRoot, "upstream", "src-b", "skills", "delta", "SKILL.md"), skillText("delta"))
				vettest.Approve(cfg.RepoRoot)
				mustDo(t, cfg, home, "install")
				source := filepath.Join(cfg.RepoRoot, "upstream", "src-a")
				if err := os.Rename(source, filepath.Join(t.TempDir(), "src-a")); err != nil {
					t.Fatal(err)
				}
				write(t, filepath.Join(cfg.RepoRoot, "install.yml"), c.yml)
				if c.change != nil {
					c.change(t, cfg.RepoRoot, filepath.Join(home, ".claude"))
				}
				mustSay(t, args, outputOf(cfg, home, strings.Fields(args)...), want)
				if name == "a component to approve" {
					if out, err := reviewWith(mustLoad(t, cfg, home), "", "y\n", true); err != nil || !strings.HasPrefix(out, "skills/delta   src-b") || !strings.HasSuffix(out, "\n✓ Approved\n") {
						t.Errorf("review = %v\n%s", err, out)
					}
				}
			})
		}
	}
}

// An own component that cannot be rendered is an error of the config, which
// status lists as check does.
func TestStatusListsWhatCannotBeRendered(t *testing.T) {
	cfg, home := minimalRepo(t)
	write(t, filepath.Join(cfg.RepoRoot, "install.yml"), "runtimes:\n  claude:\n    skills: all\noverrides:\n  own/tidy: neat\n")
	write(t, filepath.Join(cfg.RepoRoot, "skills", "tidy", "SKILL.md"), "no front matter\n")
	const line = "\n  ✗ skills/neat   SKILL.md   frontmatter: missing opening delimiter\n"
	mustSay(t, "status", mustDo(t, cfg, home, "status"), "! 1 error needs attention\n"+line)
	mustSay(t, "the dry run", outputOf(cfg, home, "install", "--dry-run"), "✗ Install would stop, 1 error to fix first\n"+line)
	mustSay(t, "check", outputOf(cfg, home, "check"), "✗ 1 error\n"+line)
}

// In a long list each source keeps a line of its own, with its name.
func TestALongListNamesEachSource(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "upstream", "one"), 0o755); err != nil {
		t.Fatal(err)
	}
	items := awaited(repo, []string{"one", "two"}, nil)
	for i := range foldAbove + 1 {
		items = append(items, item{kind: kindSkill, name: fmt.Sprint(i), where: "claude", mark: changed, why: "out of date"})
	}
	var s screen
	s.list(items, false, "")
	mustSay(t, "the list", seen(screen{head: "h", blocks: s.blocks}), "h\n\n  ~ claude   16 skills   out of date\n\n  ! one   changed since the last fetch\n  ! two   not fetched yet\n")
}
