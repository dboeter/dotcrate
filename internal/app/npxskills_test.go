package app

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/vet/vettest"
)

// npxList writes the list that npx skills keeps to p.
func npxList(t *testing.T, p string, skills map[string]npxEntry) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"version": 3, "skills": skills})
	if err != nil {
		t.Fatal(err)
	}
	write(t, p, string(data))
}

func fromGitHub(repo, path string) npxEntry {
	return npxEntry{SourceType: "github", SourceURL: "https://github.com/" + repo + ".git", SkillPath: path}
}

// An origin gives an address to add from only when dotcrate add can use it
// and when every part is a plain word in a shell.
func TestNpxEntryOrigin(t *testing.T) {
	const url = "https://github.com/acme/skills.git"
	for _, c := range []struct {
		name string
		e    npxEntry
		want NpxOrigin
	}{
		{"a directory of a repository", fromGitHub("acme/skills", "skills/tidy/SKILL.md"), NpxOrigin{From: url, URL: url, Path: "skills/tidy"}},
		{"a whole repository", fromGitHub("acme/skills", "SKILL.md"), NpxOrigin{From: url, URL: url, Path: "."}},
		{"a branch", npxEntry{"gitlab", "https://gitlab.com/a/b/c.git", "feat/x", "tidy/SKILL.md"}, NpxOrigin{From: "https://gitlab.com/a/b/c.git", URL: "https://gitlab.com/a/b/c.git", Ref: "feat/x", Path: "tidy"}},
		{"ssh", npxEntry{"git", "git@example.com:a/b.git", "", "tidy/SKILL.md"}, NpxOrigin{From: "git@example.com:a/b.git", URL: "git@example.com:a/b.git", Path: "tidy"}},
		{"ssh as an address", npxEntry{"git", "ssh://git@example.com:2222/a/b.git", "", "tidy/SKILL.md"}, NpxOrigin{From: "ssh://git@example.com:2222/a/b.git", URL: "ssh://git@example.com:2222/a/b.git", Path: "tidy"}},
		{"a website", npxEntry{"well-known", "https://example.com/skills", "", "tidy/SKILL.md"}, NpxOrigin{From: "https://example.com/skills"}},
		{"a directory here", npxEntry{"local", "/home/me/my skills", "", ""}, NpxOrigin{From: "/home/me/my skills"}},
		{"no path", fromGitHub("acme/skills", ""), NpxOrigin{From: url}},
		{"a path that vendir would misread", fromGitHub("acme/skills", "skills/[x]/SKILL.md"), NpxOrigin{From: url}},
		{"a ref that is an option", npxEntry{"github", url, "--exec", "tidy/SKILL.md"}, NpxOrigin{From: url}},
		{"a ref that runs a command", npxEntry{"github", url, "a$(b)", "tidy/SKILL.md"}, NpxOrigin{From: url}},
		{"an address that runs a command", npxEntry{"git", "ext::sh -c x", "", "tidy/SKILL.md"}, NpxOrigin{}},
		{"an address with a query", npxEntry{"git", "https://example.com/a?token=x", "", "tidy/SKILL.md"}, NpxOrigin{}},
		{"an ssh user that is an option", npxEntry{"git", "-oProxyCommand=x@example.com:a", "", "tidy/SKILL.md"}, NpxOrigin{}},
		{"plain http", npxEntry{"git", "http://example.com/a.git", "", "tidy/SKILL.md"}, NpxOrigin{}},
		{"an address with a character that zsh can expand", npxEntry{"git", "https://git.example.com/~me/a.git", "", "tidy/SKILL.md"}, NpxOrigin{From: "https://git.example.com/~me/a.git"}},
		{"nothing", npxEntry{}, NpxOrigin{}},
	} {
		if got := c.e.origin("tidy"); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// npx skills keeps its list in XDG_STATE_HOME when that is set.
func TestNpxListInTheStateDirectory(t *testing.T) {
	repo, home := emptyConfig(t)
	state := t.TempDir()
	write(t, filepath.Join(home, ".agents", "skills", "tidy", "SKILL.md"), tidy)
	npxList(t, filepath.Join(home, ".agents", ".skill-lock.json"), map[string]npxEntry{"tidy": fromGitHub("acme/old", "tidy/SKILL.md")})
	npxList(t, filepath.Join(state, "skills", ".skill-lock.json"), map[string]npxEntry{"tidy": fromGitHub("acme/new", "tidy/SKILL.md")})
	for _, c := range []struct{ dir, want string }{
		{state, "add https://github.com/acme/new.git : tidy"},
		{"", "add https://github.com/acme/old.git : tidy"},
	} {
		t.Setenv("XDG_STATE_HOME", c.dir)
		if got := listing(t, load(t, repo, home)); !slices.Contains(got, c.want) {
			t.Errorf("XDG_STATE_HOME=%q: %q lacks %q", c.dir, got, c.want)
		}
	}
}

// A list that cannot be read is named and hides nothing else, and entries
// that make no sense hide only themselves.
// matrix: proceed
func TestImportsWithABrokenNpxList(t *testing.T) {
	const found = "skills/tidy: common variant 1 ok unmanaged, can be imported"
	for _, c := range []struct {
		name, list, want string
	}{
		{"no JSON", "{", "npx skills: "},
		{"not a list of skills", `{"skills": 1}`, "npx skills: "},
		{"too large", `{"skills": {}, "x": "` + strings.Repeat("x", npxLockLimit) + `"}`, "npx skills: .agents/.skill-lock.json is over "},
		{"an entry of another form", `{"skills": {"tidy": ["x"], "": {}, "../../up": {"sourceType": 1}}}`, "skills/tidy: npx skills from"},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo, home := emptyConfig(t)
			write(t, filepath.Join(home, ".agents", "skills", "tidy", "SKILL.md"), tidy)
			write(t, filepath.Join(home, ".agents", ".skill-lock.json"), c.list)
			got := listing(t, load(t, repo, home))
			if !slices.Contains(got, found) || !slices.ContainsFunc(got, func(l string) bool { return strings.HasPrefix(l, c.want) }) {
				t.Errorf("%q lacks %q or %q", got, found, c.want)
			}
			if _, err := preview(t, load(t, repo, home), Skills, "tidy", ""); err != nil {
				t.Errorf("the import stops: %v", err)
			}
		})
	}
	t.Run("a directory in its place", func(t *testing.T) {
		repo, home := emptyConfig(t)
		if err := os.MkdirAll(filepath.Join(home, ".agents", ".skill-lock.json"), 0o755); err != nil {
			t.Fatal(err)
		}
		if got := listing(t, load(t, repo, home)); len(got) != 1 || got[0] != "npx skills: .agents/.skill-lock.json is not a regular file" {
			t.Errorf("listing = %q", got)
		}
	})
}

// npx skills calls a skill by the name in its SKILL.md, and DotCrate by its
// directory in the repository, or by the repository when that is the skill.
// The skill that the config vendors from the same place is the one to hand
// over to, also when the address is written in another way.
func TestImportsFindASkillVendoredUnderAnotherName(t *testing.T) {
	repo, home := emptyConfig(t)
	write(t, filepath.Join(repo, "sources.yml"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n"+
		"      - path: acme\n        git: {url: https://github.com/Acme/skills, ref: main}\n        includePaths: [skills/tidy-skill/**]\n"+
		"      - path: whole/skills/form\n        git: {url: https://github.com/acme/form.git, ref: main}\n")
	write(t, filepath.Join(repo, "dotcrate.lock"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n  - path: upstream\n    contents:\n"+
		"      - path: acme\n        git: {sha: 0000000000000000000000000000000000000000}\n"+
		"      - path: whole/skills/form\n        git: {sha: 0000000000000000000000000000000000000000}\n")
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	write(t, filepath.Join(repo, "upstream", "acme", "skills", "tidy-skill", "SKILL.md"), tidy)
	write(t, filepath.Join(repo, "upstream", "whole", "skills", "form", "SKILL.md"), tidy)
	npxList(t, filepath.Join(home, ".agents", ".skill-lock.json"), map[string]npxEntry{
		"tidy":        fromGitHub("acme/skills", "skills/tidy-skill/SKILL.md"),
		"nicely-form": fromGitHub("acme/form", "SKILL.md"),
		"other":       fromGitHub("acme/skills", "skills/other/SKILL.md"),
	})
	for _, name := range []string{"tidy", "nicely-form", "other"} {
		write(t, filepath.Join(home, ".agents", "skills", name, "SKILL.md"), tidy)
	}
	vettest.Approve(repo)
	sameLines(t, listing(t, load(t, repo, home)), []string{
		"skills/nicely-form: common variant 1 ok unmanaged, can be imported",
		"skills/nicely-form: config whole/form variant 1",
		"skills/nicely-form: npx skills from https://github.com/acme/form.git",
		"skills/other: common variant 1 ok unmanaged, can be imported",
		"skills/other: npx skills from https://github.com/acme/skills.git",
		"skills/tidy: common variant 1 ok unmanaged, can be imported",
		"skills/tidy: config acme/tidy-skill variant 1",
		"skills/tidy: npx skills from https://github.com/acme/skills.git",
		"add https://github.com/acme/skills.git : skills/other",
		"take nicely-form out of npx skills",
		"take tidy out of npx skills",
	})
}

// npx skills remove deletes every copy of the name, so a skill is safe to
// take out only when DotCrate read each of them and the config has all they
// hold. A file that only the config has is no loss.
func TestImportsNameACopyToSaveFirst(t *testing.T) {
	const safe, save = "take tidy out of npx skills", "take tidy out of npx skills, save its copy first"
	elsewhere := t.TempDir()
	write(t, filepath.Join(elsewhere, "tidy", "SKILL.md"), tidy+"my own edits\n")
	for _, c := range []struct {
		name, want string
		setup      func(at func(string) string)
	}{
		{"equal", safe, func(at func(string) string) { write(t, at(".agents/skills/tidy/SKILL.md"), tidy) }},
		{"equal, with a link to it", safe, func(at func(string) string) {
			write(t, at(".agents/skills/tidy/SKILL.md"), tidy)
			link(t, filepath.Join("..", "..", ".agents", "skills", "tidy"), at(".claude/skills/tidy"))
		}},
		{"no copy left", safe, func(func(string) string) {}},
		{"more in the config", safe, func(at func(string) string) {
			write(t, at(".agents/skills/tidy/SKILL.md"), tidy)
			write(t, at("config/skills/tidy/more.md"), "x\n")
		}},
		{"more in the copy", save, func(at func(string) string) {
			write(t, at(".agents/skills/tidy/SKILL.md"), tidy)
			write(t, at(".agents/skills/tidy/more.md"), "x\n")
		}},
		{"other text in the copy", save, func(at func(string) string) { write(t, at(".agents/skills/tidy/SKILL.md"), tidy+"more\n") }},
		{"another copy with other text", save, func(at func(string) string) {
			write(t, at(".agents/skills/tidy/SKILL.md"), tidy)
			write(t, at(".claude/skills/tidy/SKILL.md"), tidy+"more\n")
		}},
		{"a copy that is not read in full", save, func(at func(string) string) {
			write(t, at(".agents/skills/tidy/SKILL.md"), tidy)
			write(t, at(".agents/skills/tidy/.env"), "x\n")
		}},
		{"a link to something else", save, func(at func(string) string) { link(t, filepath.Join(elsewhere, "tidy"), at(".claude/skills/tidy")) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo, home := emptyConfig(t)
			at := func(p string) string { return filepath.Join(home, filepath.FromSlash(p)) }
			write(t, at("config/install.yml"), "runtimes:\n  claude:\n    skills: all\n")
			write(t, at("config/skills/tidy/SKILL.md"), tidy)
			npxList(t, at(".agents/.skill-lock.json"), map[string]npxEntry{"tidy": fromGitHub("acme/skills", "tidy/SKILL.md")})
			c.setup(at)
			if got := listing(t, load(t, repo, home)); !slices.Contains(got, c.want) {
				t.Errorf("%q lacks %q", got, c.want)
			}
		})
	}
}

// npx skills also deletes copies in directories that DotCrate did not read:
// behind a link, or where an environment variable moves a runtime's
// directory. The listing names those that exist.
func TestImportsNameWhatNpxSkillsReachesUnread(t *testing.T) {
	const prefix = "npx skills: not read: "
	elsewhere := t.TempDir()
	write(t, filepath.Join(elsewhere, "skills", "tidy", "SKILL.md"), tidy+"my own edits\n")
	write(t, filepath.Join(elsewhere, "opencode", "skills", "tidy", "SKILL.md"), tidy+"my own edits\n")
	empty := t.TempDir()
	for _, c := range []struct {
		name  string
		setup func(at func(string) string)
		want  []string
	}{
		{"nothing", func(func(string) string) {}, nil},
		{"a link", func(at func(string) string) { link(t, filepath.Join(elsewhere, "skills"), at(".claude/skills")) }, []string{".claude/skills"}},
		{"a link above several", func(at func(string) string) { link(t, elsewhere, at(".config")) }, []string{".config"}},
		{"moved", func(func(string) string) {
			t.Setenv("CLAUDE_CONFIG_DIR", elsewhere)
			t.Setenv("CODEX_HOME", elsewhere)
			t.Setenv("XDG_CONFIG_HOME", elsewhere)
		}, []string{filepath.ToSlash(elsewhere) + "/skills", filepath.ToSlash(elsewhere) + "/opencode/skills"}},
		{"moved to where it was", func(at func(string) string) {
			write(t, at(".config/opencode/skills/other/SKILL.md"), tidy)
			t.Setenv("CLAUDE_CONFIG_DIR", at(".claude"))
			t.Setenv("CODEX_HOME", " ")
			t.Setenv("XDG_CONFIG_HOME", at(".config")+string(filepath.Separator))
		}, nil},
		{"moved, without skills", func(func(string) string) {
			t.Setenv("CLAUDE_CONFIG_DIR", empty)
			t.Setenv("CODEX_HOME", filepath.Join(empty, "gone"))
			t.Setenv("XDG_CONFIG_HOME", empty)
		}, nil},
	} {
		repo, home := emptyConfig(t)
		at := func(p string) string { return filepath.Join(home, filepath.FromSlash(p)) }
		for _, env := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "XDG_CONFIG_HOME"} {
			t.Setenv(env, "")
		}
		write(t, at("config/skills/tidy/SKILL.md"), tidy)
		write(t, at(".agents/skills/tidy/SKILL.md"), tidy)
		npxList(t, at(".agents/.skill-lock.json"), map[string]npxEntry{"tidy": fromGitHub("acme/skills", "tidy/SKILL.md")})
		c.setup(at)
		var got []string
		for _, l := range listing(t, load(t, repo, home)) {
			if p, ok := strings.CutPrefix(l, prefix); ok {
				got = append(got, p)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// Two names of the list can make one directory. Which of the two stands
// there is unknown, so there is no address to add it from.
func TestNpxSkillsWithTwoNamesForOneDirectory(t *testing.T) {
	home := t.TempDir()
	npxList(t, filepath.Join(home, ".agents", ".skill-lock.json"), map[string]npxEntry{
		"tidy up": fromGitHub("acme/skills", "tidy/SKILL.md"), "Tidy-Up": fromGitHub("other/x", "tidy/SKILL.md"),
		"form": fromGitHub("acme/skills", "form/SKILL.md"), "Form": fromGitHub("acme/skills", "form/SKILL.md"),
	})
	got, err := npxSkills(home)
	if err != nil || len(got) != 2 || got["tidy-up"] != (NpxOrigin{}) || got["form"].URL != "https://github.com/acme/skills.git" {
		t.Errorf("npxSkills = %+v, %v", got, err)
	}
}

// npx skills takes a skill away before install puts it back. So the listing
// names what would make install refuse then, and a skill that install.yml
// selects for no runtime, which install never puts back.
func TestImportsNameWhatHoldsInstallBack(t *testing.T) {
	const waits = "install waits: "
	for _, c := range []struct {
		name  string
		setup func(at func(string) string)
		want  []string
	}{
		{"nothing but links of npx skills", func(at func(string) string) {
			write(t, at("config/install.yml"), "runtimes:\n  claude: {skills: all}\n  codex: {skills: all}\n  opencode: {skills: all}\n  pi: {skills: all}\n  antigravity: {skills: all}\n")
			for _, dir := range []string{".codex/skills", ".config/opencode/skills", ".pi/agent/skills", ".gemini/config/skills"} {
				link(t, at(".agents/skills/tidy"), at(dir+"/tidy"))
			}
		}, nil},
		{"a skill to approve", func(at func(string) string) {
			write(t, at("config/sources.yml"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n      - path: acme\n        git: {url: https://github.com/acme/skills, ref: main}\n        includePaths: [skills/form/**]\n")
			write(t, at("config/dotcrate.lock"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n  - path: upstream\n    contents:\n      - path: acme\n        git: {sha: 0000000000000000000000000000000000000000}\n")
			write(t, at("config/upstream/acme/skills/form/SKILL.md"), strings.ReplaceAll(tidy, "tidy", "form"))
		}, []string{"1 vendored component awaits approval: dotcrate review"}},
		{"a check error", func(at func(string) string) { write(t, at("config/skills/form/SKILL.md"), "no frontmatter\n") }, []string{"1 check error blocks install: dotcrate check"}},
		{"a link of another tool", func(at func(string) string) {
			write(t, at("config/skills/form/SKILL.md"), strings.ReplaceAll(tidy, "tidy", "form"))
			link(t, at("config"), at(".claude/skills/form"))
		}, []string{"1 link that npx skills does not remove is in the way:"}},
		{"a link to the same copy in a runtime that npx skills does not know", func(at func(string) string) {
			write(t, at("config/install.yml"), "runtimes:\n  claude:\n    skills: all\n  freehand:\n    skills: all\n")
			link(t, filepath.Join("..", "..", ".agents", "skills", "tidy"), at(".freehand/skills/tidy"))
		}, []string{"1 link that npx skills does not remove is in the way:"}},
		{"a link of the same name to another place", func(at func(string) string) {
			write(t, at("config/install.yml"), "runtimes:\n  claude:\n    skills: all\n  codex:\n    skills: all\n")
			link(t, at("config"), at(".codex/skills/tidy"))
		}, []string{"1 link that npx skills does not remove is in the way:"}},
		{"a link of the same name to another place, in Claude Code", func(at func(string) string) {
			remove(t, at(".claude/skills/tidy"))
			link(t, at("config"), at(".claude/skills/tidy"))
		}, nil},
		{"the common directory behind a link", func(at func(string) string) {
			if err := os.Rename(at(".agents"), at("dotfiles")); err != nil {
				t.Fatal(err)
			}
			link(t, at("dotfiles"), at(".agents"))
		}, nil},
		{"a link to a copy that is gone", func(at func(string) string) {
			remove(t, at(".agents/skills/tidy/SKILL.md"))
			remove(t, at(".agents/skills/tidy"))
		}, nil},
		{"a config that does not compose", func(at func(string) string) {
			write(t, at("config/install.yml"), "runtimes:\n  claude:\n    skills: [tidy, nothere]\n")
		}, []string{"1 check error blocks install: dotcrate check"}},
		{"a file that install cannot write", func(at func(string) string) {
			write(t, at("config/install.yml"), "runtimes:\n  claude:\n    skills: all\n    settings: s.json\n")
			write(t, at("config/s.json"), `{"model": "x"}`)
			write(t, at(".claude/settings.json"), "{")
		}, []string{"1 file cannot be written: dotcrate status"}},
		{"a link in a directory that npx skills no longer uses", func(at func(string) string) {
			t.Setenv("CLAUDE_CONFIG_DIR", at("elsewhere"))
		}, []string{"1 link that npx skills does not remove is in the way:"}},
	} {
		repo, home := emptyConfig(t)
		at := func(p string) string { return filepath.Join(home, filepath.FromSlash(p)) }
		write(t, at("config/install.yml"), "runtimes:\n  claude:\n    skills: all\n")
		write(t, at("config/skills/tidy/SKILL.md"), tidy)
		write(t, at(".agents/skills/tidy/SKILL.md"), tidy)
		link(t, filepath.Join("..", "..", ".agents", "skills", "tidy"), at(".claude/skills/tidy"))
		npxList(t, at(".agents/.skill-lock.json"), map[string]npxEntry{"tidy": fromGitHub("acme/skills", "tidy/SKILL.md")})
		c.setup(at)
		var got []string
		for _, l := range listing(t, load(t, repo, home)) {
			if w, ok := strings.CutPrefix(l, waits); ok {
				got = append(got, w)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	repo, home := emptyConfig(t) // selects nothing
	write(t, filepath.Join(repo, "skills", "tidy", "SKILL.md"), tidy)
	npxList(t, filepath.Join(home, ".agents", ".skill-lock.json"), map[string]npxEntry{"tidy": fromGitHub("acme/skills", "tidy/SKILL.md")})
	if got, want := listing(t, load(t, repo, home)), "take tidy out of npx skills, selected for no runtime"; !slices.Contains(got, want) {
		t.Errorf("%q lacks %q", got, want)
	}
}

func remove(t *testing.T, p string) {
	t.Helper()
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
}

// One dotcrate add refuses some skills together, so they get a command each.
func TestNpxSkillsThatOneAddWouldRefuse(t *testing.T) {
	const url, other = "https://github.com/acme/skills.git", "https://github.com/acme/more.git"
	var in []NpxOrigin
	for _, p := range []string{"skills/tidy", ".", "form", "skills/form", "plugins/a/skills/tidy", "plugins/b/skills/sort", "skills/zip", "skills/tidy"} {
		in = append(in, NpxOrigin{URL: url, Path: p})
	}
	in = append(in, NpxOrigin{URL: other, Path: "x"}, NpxOrigin{URL: url, Ref: "v2", Path: "skills/tidy"})
	got := sourcesOf(in)
	seen := 0
	for _, s := range got {
		var picks []components.Candidate
		for _, p := range s.Paths {
			seen++
			picks = append(picks, components.Candidate{Type: components.Skill, Name: strings.Replace(path.Base(p), ".", "skills", 1), Path: p})
		}
		if _, _, err := components.Contents("x", s.URL, s.Ref, picks); err != nil {
			t.Errorf("dotcrate add refuses %+v: %v", s, err)
		}
	}
	if seen != 9 || len(got) != 5 {
		t.Errorf("%d skills in %d commands: %+v", seen, len(got), got)
	}
}

// Install says of every link in the way that the listing explains it, also
// of one that is no component and in no runtime's directory.
func TestImportsNameEveryLinkInTheWay(t *testing.T) {
	repo, home := emptyConfig(t)
	at := func(p string) string { return filepath.Join(home, filepath.FromSlash(p)) }
	elsewhere := t.TempDir()
	write(t, at("config/install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	write(t, at("config/skills/tidy/SKILL.md"), tidy)
	write(t, at("config/skills/tidy/ref/form.md"), "x\n")
	write(t, at(".claude/skills/tidy/SKILL.md"), tidy)
	link(t, elsewhere, at(".claude/skills/tidy/ref"))
	link(t, elsewhere, at(".dotcrate"))
	got := listing(t, load(t, repo, home))
	for _, want := range []string{
		"note claude .claude/skills/tidy/ref: a link to " + filepath.ToSlash(elsewhere) + "; in the way of dotcrate install, which needs a real directory here",
		"note shared .dotcrate: a link to " + filepath.ToSlash(elsewhere) + "; in the way of dotcrate install, which needs a real directory here",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
}
