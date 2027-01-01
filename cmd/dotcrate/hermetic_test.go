package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

// testseed lets the suite exercise seed semantics end to end; v1
// adapters emit only render records. It plans only when the fixture
// ships a seed source, so it is inert outside this suite.
func init() {
	plan.RegisterPlanner("testseed", func(cfg plan.Config, home string) ([]plan.Record, error) {
		src := filepath.Join(cfg.RepoRoot, "seeds", "cfg.toml")
		if _, err := os.Stat(src); err != nil {
			return nil, nil
		}
		return []plan.Record{{
			Kind:        "seed",
			Owner:       "testseed",
			Source:      src,
			Destination: filepath.Join(home, ".testrt", "cfg.toml"),
		}}, nil
	})
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// TestHermeticRoundTrip is the round-trip gate: a self-contained
// repo and fake HOME, no network — with nothing vendored, install
// fetches nothing.
func TestHermeticRoundTrip(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	cfg := plan.Config{RepoRoot: repo}
	t.Setenv("PATH", t.TempDir()) // the config is plain files: no git
	write(t, filepath.Join(repo, "skills", "alpha", "SKILL.md"),
		"---\nname: alpha\ndescription: alpha component for tests\n---\n\n# Alpha\n\nSee [notes](notes.md).\n")
	write(t, filepath.Join(repo, "skills", "alpha", "notes.md"), "Plain notes.\n")
	write(t, filepath.Join(repo, "seeds", "cfg.toml"), "seeded = true\n")
	write(t, filepath.Join(repo, "install.yml"),
		"runtimes:\n  claude:\n    skills: all\n  codex:\n    skills: all\n")

	foreign := filepath.Join(home, ".claude", "skills", "zzz-foreign", "keep.txt")
	write(t, foreign, "foreign\n")

	// clone → dotcrate install, through the repo-lock wrapper: core takes the
	// machine lock inside it
	if _, err := do(cfg, home, "install"); err != nil {
		t.Fatal(err)
	}
	claudeSkill := filepath.Join(home, ".claude", "skills", "alpha", "SKILL.md")
	codexSkill := filepath.Join(home, ".codex", "skills", "alpha", "SKILL.md")
	index := filepath.Join(home, ".dotcrate", "skill-index.txt")
	seeded := filepath.Join(home, ".testrt", "cfg.toml")
	for _, p := range []string{claudeSkill, codexSkill, index, seeded} {
		if !exists(p) {
			t.Fatalf("install did not place %s", p)
		}
	}
	if got := read(t, index); !strings.Contains(got, "alpha own/alpha") {
		t.Fatalf("index content %q", got)
	}

	assertClean := func() {
		t.Helper()
		if out, err := do(cfg, home, "status", "--strict"); err != nil {
			t.Fatalf("status not clean: %v\n%s", err, out)
		}
	}
	assertClean()

	// hand-edit an installed file → status names it, and no other
	orig := read(t, claudeSkill)
	write(t, claudeSkill, "hacked\n")
	mustSay(t, "status", mustDo(t, cfg, home, "status"), "! 1 component needs attention\n\n  ~ skills/alpha   claude   edited there, install replaces your edit\n\n→ dotcrate install\n")

	// reinstall restores
	if _, err := do(cfg, home, "install"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, claudeSkill); got != orig {
		t.Fatalf("reinstall did not restore: %q", got)
	}
	assertClean()

	// the user takes ownership of the seeded file; status never compares
	write(t, seeded, "user-owned\n")
	assertClean()

	// uninstall: no owned files remain; foreign and seeded survive
	if _, err := do(cfg, home, "uninstall"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{claudeSkill, codexSkill, index} {
		if exists(p) {
			t.Fatalf("uninstall left owned file %s", p)
		}
	}
	if !exists(foreign) {
		t.Fatal("uninstall removed a foreign entry")
	}
	if got := read(t, seeded); got != "user-owned\n" {
		t.Fatalf("uninstall touched the seeded file: %q", got)
	}

	// second install and uninstall are safe
	if _, err := do(cfg, home, "install"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, seeded); got != "user-owned\n" {
		t.Fatalf("re-seed overwrote the user-owned file: %q", got)
	}
	assertClean()
	if _, err := do(cfg, home, "uninstall"); err != nil {
		t.Fatal(err)
	}
	if exists(claudeSkill) || exists(codexSkill) || exists(index) {
		t.Fatal("second uninstall left owned files")
	}
	if !exists(foreign) || !exists(seeded) {
		t.Fatal("second uninstall removed a foreign or seeded file")
	}
}
