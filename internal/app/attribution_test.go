package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestComponentsCarryTheirDescription(t *testing.T) {
	repo, home := fixture(t)
	folded := filepath.Join(repo, "skills", "folded", "SKILL.md")
	write(t, folded, "---\nname: folded\ndescription: >\n  first line\n  second line\n\n  after a gap\n---\n")
	write(t, filepath.Join(repo, "skills", "bare", "SKILL.md"), "no frontmatter\n")
	s := load(t, repo, home)
	for _, c := range []struct {
		typ        ComponentType
		name, want string
	}{
		{Skills, "alpha", "alpha skill for tests"},
		{Skills, "gamma", "gamma skill for tests"}, // vendored
		{Agents, "helper", "helper agent for tests"},
		{Skills, "folded", "first line second line after a gap"},
		{Skills, "bare", ""},
	} {
		if got := component(t, s, c.typ, c.name).Description; got != c.want {
			t.Errorf("%s description = %q, want %q", c.name, got, c.want)
		}
	}

	// an edit of the manifest keeps it, and Refresh reads it again
	if _, err := s.Toggle("codex", Skills, "beta", false); err != nil {
		t.Fatal(err)
	}
	if got := component(t, s, Skills, "alpha").Description; got != "alpha skill for tests" {
		t.Errorf("after an edit: %q", got)
	}
	write(t, folded, "---\nname: folded\ndescription: another text\n---\n")
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	if got := component(t, s, Skills, "folded").Description; got != "another text" {
		t.Errorf("after a refresh: %q", got)
	}
}

// A main file that is a link is not read: it can lead out of the config.
func TestDescriptionFollowsNoLink(t *testing.T) {
	repo, home := fixture(t)
	outside := filepath.Join(home, "outside.md")
	write(t, outside, "---\nname: linked\ndescription: from outside\n---\n")
	dir := filepath.Join(repo, "skills", "linked")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "SKILL.md")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	s := load(t, repo, home)
	if got := component(t, s, Skills, "linked").Description; got != "" {
		t.Errorf("description of a linked file = %q, want none", got)
	}
}

// stale returns the STALE verdicts by destination under home.
func stale(t *testing.T, s *Session, home string) map[string]VerdictView {
	t.Helper()
	out := map[string]VerdictView{}
	for _, v := range s.Status() {
		if v.Code != "STALE" {
			continue
		}
		rel, err := filepath.Rel(home, v.Destination)
		if err != nil {
			t.Fatal(err)
		}
		if v.Owner != "" {
			t.Errorf("%s has owner %q: no record owns a STALE destination", rel, v.Owner)
		}
		out[filepath.ToSlash(rel)] = v
	}
	return out
}

func TestStaleVerdictsSayWhoseTheyWere(t *testing.T) {
	repo, home := fixture(t)
	write(t, filepath.Join(repo, "skills", "beta", "docs", "more.md"), "more\n")
	write(t, filepath.Join(repo, "rules.md"), "# rules\n")
	write(t, filepath.Join(repo, "install.yml"), installYML+"    instructions: rules.md\n")
	s := load(t, repo, home)
	if rep, err := s.Run("install"); err != nil {
		t.Fatalf("%v: %+v", err, rep)
	}
	for _, v := range s.Status() {
		want := v.Owner
		if want == "shared" {
			want = "" // the skill index is no runtime's file
		}
		if v.Runtime != want || v.ComponentID != "" && v.Type == "" {
			t.Errorf("%s: runtime %q, type %q, owner %q", v.Destination, v.Runtime, v.Type, v.Owner)
		}
	}

	// deselected on one runtime: the config still has the component
	if _, err := s.Toggle("codex", Skills, "beta", false); err != nil {
		t.Fatal(err)
	}
	got := stale(t, s, home)
	for _, file := range []string{".codex/skills/beta/SKILL.md", ".codex/skills/beta/docs/more.md"} {
		if v := got[file]; v.Runtime != "codex" || v.ComponentID != "skills/own/beta" || v.Installed != "beta" {
			t.Errorf("%s = %+v", file, v)
		}
	}
	if len(got) != 2 {
		t.Errorf("stale = %v, want beta's two files", got)
	}

	// gone from the config: the name is all that is left of it
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	if err := os.Remove(filepath.Join(repo, "agents", "helper.md")); err != nil {
		t.Fatal(err)
	}
	if err := s.Discard(); err != nil {
		t.Fatal(err)
	}
	got = stale(t, s, home)
	if v := got[".claude/agents/helper.md"]; v.Runtime != "claude" || v.ComponentID != "" || v.Installed != "helper" {
		t.Errorf("helper = %+v", v)
	}
	if v := got[".codex/AGENTS.md"]; v.Runtime != "codex" || v.Installed != "" || v.ComponentID != "" {
		t.Errorf("the instruction file = %+v", v)
	}
}

// Two components of a type can ship under one name, so the name alone
// does not say which of them a leftover file came from.
func TestStaleVerdictNamesNoComponentWhenTwoFit(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	if rep, err := s.Run("install"); err != nil {
		t.Fatalf("%v: %+v", err, rep)
	}
	write(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: [alpha]\n  codex:\n    skills: [alpha]\n")
	write(t, filepath.Join(repo, "upstream", "src-a", "skills", "beta", "SKILL.md"), "---\nname: beta\ndescription: the other beta\n---\n")
	if err := s.Discard(); err != nil {
		t.Fatal(err)
	}
	v, ok := stale(t, s, home)[".codex/skills/beta/SKILL.md"]
	if !ok || v.Runtime != "codex" || v.Installed != "beta" || v.ComponentID != "" {
		t.Errorf("beta = %+v (found %v)", v, ok)
	}
}
