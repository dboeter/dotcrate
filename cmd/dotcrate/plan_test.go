package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

func explainFixture(t *testing.T) (plan.Config, string) {
	t.Helper()
	cfg, home := minimalRepo(t)
	repo := cfg.RepoRoot
	write(t, filepath.Join(repo, "skills", "alpha", "SKILL.md"),
		"---\nname: alpha\ndescription: own alpha\n---\n")
	write(t, filepath.Join(repo, "upstream", "src-a", "skills", "alpha", "SKILL.md"),
		"---\nname: alpha\ndescription: vendored alpha\n---\n")
	write(t, filepath.Join(repo, "install.yml"),
		"runtimes:\n  claude:\n    skills: all\noverrides:\n  src-a/alpha: alpha-vendored\n")
	return cfg, home
}

func TestPlainPlanIsTheCanonicalSerialization(t *testing.T) {
	cfg, home := explainFixture(t)
	records, err := plan.Compose(cfg, home)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := planLines(cfg, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != len(records) {
		t.Fatalf("%d lines for %d records", len(lines), len(records))
	}
	for i, r := range records {
		if lines[i] != r.Line() {
			t.Fatalf("line %d = %q, want canonical %q", i, lines[i], r.Line())
		}
	}
}

// TestPlanGolden pins both serializations byte for byte. The temp home
// is written as $HOME so the files are stable across runs and machines.
func TestPlanGolden(t *testing.T) {
	cfg, home := explainFixture(t)
	for golden, explain := range map[string]bool{"plan.golden": false, "plan-explain.golden": true} {
		lines, err := planLines(cfg, home, explain)
		if err != nil {
			t.Fatal(err)
		}
		// slashes keep one golden valid on windows too
		got := filepath.ToSlash(strings.ReplaceAll(strings.Join(lines, "\n")+"\n", home, "$HOME"))
		want := read(t, filepath.Join("testdata", golden))
		if got != want {
			t.Errorf("%s mismatch\n got:\n%s\nwant:\n%s", golden, got, want)
		}
	}
}

// agentsFixture extends the explain fixture with agent definitions: an
// own one, and a vendored src-a/alpha that the src-a/alpha override
// renames along with the skill of the same key.
func agentsFixture(t *testing.T) (plan.Config, string) {
	t.Helper()
	cfg, home := explainFixture(t)
	repo := cfg.RepoRoot
	write(t, filepath.Join(repo, "agents", "reviewer.md"),
		"---\nname: reviewer\ndescription: own reviewer\n---\n")
	write(t, filepath.Join(repo, "upstream", "src-a", "agents", "alpha.md"),
		"---\nname: alpha\ndescription: vendored alpha agent definition\n---\n")
	write(t, filepath.Join(repo, "install.yml"),
		"runtimes:\n  claude:\n    skills: {all: true, exclude: [alpha]}\n    agents: all\n  codex:\n    skills: all\n"+
			"overrides:\n  src-a/alpha: alpha-vendored\n")
	return cfg, home
}

func TestPlanAgentsGolden(t *testing.T) {
	cfg, home := agentsFixture(t)
	for golden, explain := range map[string]bool{"plan-agents.golden": false, "plan-agents-explain.golden": true} {
		lines, err := planLines(cfg, home, explain)
		if err != nil {
			t.Fatal(err)
		}
		got := filepath.ToSlash(strings.ReplaceAll(strings.Join(lines, "\n")+"\n", home, "$HOME"))
		want := read(t, filepath.Join("testdata", golden))
		if got != want {
			t.Errorf("%s mismatch\n got:\n%s\nwant:\n%s", golden, got, want)
		}
	}
}
