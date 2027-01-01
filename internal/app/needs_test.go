package app

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
)

func needKinds(ns []Need) []string {
	var out []string
	for _, n := range ns {
		out = append(out, n.Kind)
	}
	return out
}

func TestNeedsFreshFixtureWantsInstall(t *testing.T) {
	repo, home := fixture(t)
	ns := load(t, repo, home).Needs()
	if got := needKinds(ns); !slices.Equal(got, []string{NeedDrift}) {
		t.Fatalf("kinds = %v, want [drift]", got)
	}
	if ns[0].Command != "dotcrate install" || ns[0].Count == 0 {
		t.Fatalf("drift need = %+v", ns[0])
	}
}

func TestNeedsNothingAfterInstall(t *testing.T) {
	repo, home := fixture(t)
	s := load(t, repo, home)
	if _, err := s.Run("install"); err != nil {
		t.Fatal(err)
	}
	if ns := s.Needs(); len(ns) != 0 {
		t.Fatalf("needs after install = %+v", ns)
	}
}

func TestNeedsReviewBeforeDrift(t *testing.T) {
	repo, home := unvetted(t)
	ns := load(t, repo, home).Needs()
	if got := needKinds(ns); !slices.Equal(got, []string{NeedReview, NeedDrift}) {
		t.Fatalf("kinds = %v, want [review drift]", got)
	}
	if ns[0].Count != 1 || ns[0].Command != "dotcrate review" || ns[0].Text != "1 vendored component awaits approval" {
		t.Fatalf("review need = %+v", ns[0])
	}
}

func TestNeedsUnsavedAndUnpinned(t *testing.T) {
	repo, home := fixture(t)
	write(t, filepath.Join(repo, "dotcrate.lock"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories: []\n")
	s := load(t, repo, home)
	if _, err := s.Toggle("codex", Skills, "alpha", false); err != nil {
		t.Fatal(err)
	}
	ns := s.Needs()
	if got := needKinds(ns); len(got) < 2 || got[0] != NeedUnsaved || got[len(got)-1] != NeedUnpinned {
		t.Fatalf("kinds = %v, want unsaved first and unpinned last", got)
	}
	if ns[0].Command != "" || ns[len(ns)-1].Command != "dotcrate update" {
		t.Fatalf("needs = %+v", ns)
	}
}

// A check error in a component nothing selects blocks no install (ADR
// 0014), so it is no need; Findings still lists it, marked.
func TestNeedsIgnoreErrorsInUnselectedComponents(t *testing.T) {
	repo, home := fixture(t)
	write(t, filepath.Join(repo, "skills", "alpha", "node_modules", "x.js"), "var x\n")
	s := load(t, repo, home)
	if got := needKinds(s.Needs()); len(got) == 0 || got[0] != NeedCheck {
		t.Fatalf("selected alpha: kinds = %v, want check first", got)
	}
	for _, rt := range []string{"claude", "codex"} {
		if _, err := s.Toggle(rt, Skills, "alpha", false); err != nil {
			t.Fatal(err)
		}
	}
	if slices.Contains(needKinds(s.Needs()), NeedCheck) {
		t.Fatalf("unselected alpha still blocks: %+v", s.Needs())
	}
	marked := false
	for _, f := range s.Findings() {
		if f.Gate == "junk" && f.Level == "error" {
			marked = f.Unselected
		}
	}
	if !marked {
		t.Fatalf("the junk error is not marked unselected: %+v", s.Findings())
	}
}

// Install refuses a destination that is not as it must be, so it is no
// answer to that. The user repairs it by hand.
func TestNeedsNameNoInstallThatWouldRefuse(t *testing.T) {
	repo, home := fixture(t)
	write(t, filepath.Join(home, ".claude", "skills", "alpha", "SKILL.md", "in-the-way"), "x")
	ns := load(t, repo, home).Needs()
	if len(ns) != 1 || ns[0].Kind != NeedDrift || ns[0].Command != "" {
		t.Fatalf("needs = %+v, want drift without a command", ns)
	}
	// nor one that must remove what it cannot read
	ns = NeedsOf(nil, "", nil, []VerdictView{{Code: "STALE", Action: core.ActionDelete}, {Code: "STALE", Action: core.ActionRefuse}}, nil)
	if len(ns) != 1 || ns[0].Kind != NeedDrift || ns[0].Command != "" {
		t.Fatalf("needs = %+v, want drift without a command", ns)
	}
}
