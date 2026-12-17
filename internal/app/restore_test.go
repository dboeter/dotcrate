package app

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestRestoreBringsBackAGenerationThatThenReadsDriftedAndAdopts(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	if _, err := s.Run("install"); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(home, ".claude", "skills", "alpha", "SKILL.md")
	edited := "---\nname: alpha\ndescription: alpha skill for tests\n---\n\n# alpha, edited\n"
	write(t, dest, edited)
	if _, err := s.Run("install"); err != nil { // backs up the edit
		t.Fatal(err)
	}
	gens, err := s.Backups(dest)
	if err != nil || len(gens) != 1 {
		t.Fatalf("backups %v, err %v", gens, err)
	}
	changed, err := s.Restore(dest, gens[0])
	if err != nil || !changed {
		t.Fatalf("Restore = %v, %v", changed, err)
	}
	if got := read(t, dest); got != edited {
		t.Fatalf("restored %q", got)
	}
	if v := verdictOf(s, dest); v.Code != "DRIFTED" {
		t.Fatalf("after restore %+v, want DRIFTED", v)
	}
	// the install state still names what install wrote, so the restored
	// runtime copy can become source
	if _, err := s.Adopt(dest); err != nil {
		t.Fatalf("adopt after restore: %v", err)
	}
	if got := read(t, filepath.Join(repo, "skills", "alpha", "SKILL.md")); got != edited {
		t.Fatalf("source after adopt %q", got)
	}
}

func TestRestoreRefusesUnknownGenerationAndUnmanagedPath(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	if _, err := s.Run("install"); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(home, ".claude", "skills", "alpha", "SKILL.md")
	if _, err := s.Restore(dest, "../../state.json"); !errors.Is(err, ErrNotRestorable) {
		t.Fatalf("unknown generation: %v, want ErrNotRestorable", err)
	}
	if _, err := s.Restore(filepath.Join(home, "nope"), "x"); err == nil {
		t.Fatal("an unmanaged destination was accepted")
	}
}

func verdictOf(s *Session, dest string) VerdictView {
	for _, v := range s.Status() {
		if v.Destination == dest {
			return v
		}
	}
	return VerdictView{}
}
