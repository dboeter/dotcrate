package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestEndToEndToggleSaveInstall drives the real facade over a hermetic
// config: exclude one skill in the matrix, save (comments survive),
// install, and check the runtime directory.
func TestEndToEndToggleSaveInstall(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	t.Setenv("PATH", t.TempDir()) // no git, no vendir
	for _, name := range []string{"alpha", "beta"} {
		writeFile(t, filepath.Join(repo, "skills", name, "SKILL.md"),
			"---\nname: "+name+"\ndescription: "+name+" skill for tests\n---\n\n# "+name+"\n")
	}
	writeFile(t, filepath.Join(repo, "install.yml"), "# header kept\nruntimes:\n  claude:\n    skills: all # every skill\n")
	s, err := app.Load(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	h := drive(t, s, 140, 40)
	h.press("3") // Status
	h.contains("MISSING")
	h.press("2", "l", "space") // alpha off on claude (runtimes sort: antigravity, claude, codex)
	h.contains("● unsaved: install.yml", "Deselected alpha on claude")
	h.press("w", "enter")
	got, err := os.ReadFile(filepath.Join(repo, "install.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "# header kept") || !strings.Contains(string(got), "exclude: [alpha]") {
		t.Fatalf("install.yml after save:\n%s", got)
	}
	h.press("i")
	h.contains("Installed: all 2 destinations match the plan.")
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "beta", "SKILL.md")); err != nil {
		t.Fatal("beta not installed:", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "alpha")); err == nil {
		t.Fatal("excluded alpha was installed")
	}
}

// TestEndToEndVetThenInstall: the gate refuses a vendored skill the
// ledger does not approve; V, scroll to the end, y, and install passes.
func TestEndToEndVetThenInstall(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	t.Setenv("PATH", t.TempDir()) // no git, no vendir
	writeFile(t, filepath.Join(repo, "upstream", "src", "skills", "theirs", "SKILL.md"),
		"---\nname: theirs\ndescription: vendored skill for tests\n---\n\n# Theirs\n")
	writeFile(t, filepath.Join(repo, "sources.yml"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n"+
		"  - path: upstream\n    contents:\n      - path: src\n        git:\n          url: https://example.com/src\n          ref: v1\n")
	writeFile(t, filepath.Join(repo, "dotcrate.lock"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n"+
		"  - path: upstream\n    contents:\n      - path: src\n        git:\n          sha: aaaa\n")
	writeFile(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: [theirs]\n")
	s, err := app.Load(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	h := drive(t, s, 140, 40)
	h.m.approval = true
	h.press("i")
	h.contains("Install refused: vendored components not approved", "V review")
	h.press("V")
	h.contains("Review 1 of 1: src/theirs (skills)", "+# Theirs")
	h.press("G", "y")
	h.contains("Approved; every component this review listed is approved")
	for _, f := range s.Findings() {
		if f.Gate == "vetted" {
			t.Fatalf("a vetted finding stays after approval: %s", f.Message)
		}
	}
	h.press("esc", "i")
	h.contains("Installed: all 2 destinations match the plan.")
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "theirs", "SKILL.md")); err != nil {
		t.Fatal("theirs not installed:", err)
	}
}
