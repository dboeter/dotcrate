package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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
	const found = "skills/tidy: shared variant 1 ok unmanaged, can be imported"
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
	sameLines(t, listing(t, load(t, repo, home)), []string{
		"skills/nicely-form: shared variant 1 ok unmanaged, can be imported",
		"skills/nicely-form: config whole/form variant 1",
		"skills/nicely-form: npx skills from https://github.com/acme/form.git",
		"skills/other: shared variant 1 ok unmanaged, can be imported",
		"skills/other: npx skills from https://github.com/acme/skills.git",
		"skills/tidy: shared variant 1 ok unmanaged, can be imported",
		"skills/tidy: config acme/tidy-skill variant 1",
		"skills/tidy: npx skills from https://github.com/acme/skills.git",
		"add https://github.com/acme/skills.git : skills/other",
		"take nicely-form out of npx skills",
		"take tidy out of npx skills",
	})
}

// npx skills remove deletes every copy of the name, so one that holds
// something the config does not is named apart. A file that only the config
// has is no loss.
func TestImportsNameACopyToSaveFirst(t *testing.T) {
	for _, c := range []struct {
		name, want string
		setup      func(config, shared, claude string)
	}{
		{"equal", "take tidy out of npx skills", func(_, _, _ string) {}},
		{"more in the config", "take tidy out of npx skills", func(config, _, _ string) { write(t, config+"/more.md", "x\n") }},
		{"more in the copy", "take tidy out of npx skills, save its copy first", func(_, shared, _ string) { write(t, shared+"/more.md", "x\n") }},
		{"other text in the copy", "take tidy out of npx skills, save its copy first", func(config, _, _ string) { write(t, config+"/SKILL.md", tidy+"more\n") }},
		{"another copy with other text", "take tidy out of npx skills, save its copy first", func(_, _, claude string) { write(t, claude+"/SKILL.md", tidy+"more\n") }},
		{"a copy that is not read in full", "take tidy out of npx skills, save its copy first", func(_, shared, _ string) { write(t, shared+"/.env", "x\n") }},
	} {
		repo, home := emptyConfig(t)
		config, shared, claude := repo+"/skills/tidy", home+"/.agents/skills/tidy", home+"/.claude/skills/tidy"
		write(t, config+"/SKILL.md", tidy)
		write(t, shared+"/SKILL.md", tidy)
		c.setup(config, shared, claude)
		npxList(t, filepath.Join(home, ".agents", ".skill-lock.json"), map[string]npxEntry{"tidy": fromGitHub("acme/skills", "tidy/SKILL.md")})
		if got := listing(t, load(t, repo, home)); !slices.Contains(got, c.want) {
			t.Errorf("%s: %q lacks %q", c.name, got, c.want)
		}
	}
}
