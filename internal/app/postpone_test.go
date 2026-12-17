package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
)

// Postponing writes one history record and nothing else: no pin, ledger,
// component, runtime or state file changes. A new session finds it, and
// resuming checks again before anything is reviewed.
func TestPostponeChangesNothingAndSurvivesARestart(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	if _, err := s.Run("install"); err != nil {
		t.Fatal(err)
	}
	bump(t, src, "v2")
	u := checkOne(t, s)
	markReviewed(t, s, u, "acme/go-profiling")
	before := snapshotFiles(t, home)
	if err := s.PostponeUpdate(u.ID, "after the release"); err != nil {
		t.Fatal(err)
	}
	after := snapshotFiles(t, home)
	path := core.HistoryPath(home, repo)
	if after[path] == before[path] {
		t.Error("the postponement is not recorded")
	}
	delete(before, path)
	delete(after, path)
	if !equalFiles(before, after) {
		t.Error("postponing changed a file besides the history")
	}
	if len(s.Updates()) != 0 {
		t.Errorf("the staged update and its consent stay: %+v", s.Updates())
	}

	s = load(t, repo, home)
	p := s.Postponements()
	if len(p) != 1 || p[0].Source != "acme" || p[0].Note != "after the release" || p[0].Pins[0] != u.ProposedPins[0] {
		t.Fatalf("after a restart %+v", p)
	}
	if got := needsReview(s); len(got) != 0 {
		t.Errorf("a postponed update asks for review: %v", got)
	}

	// a bulk check finds the same revision and does not bring it up again
	again := checkOne(t, s)
	if !again.Postponed {
		t.Errorf("not marked postponed: %+v", again)
	}
	for _, c := range s.Components() {
		if c.Update != "" {
			t.Errorf("%s reads %q for a postponed update", c.ID, c.Update)
		}
	}

	// resumed: an ordinary update with nothing reviewed yet
	views, err := s.ResumeUpdate(context.Background(), "acme", nil)
	if err != nil || len(views) != 1 || views[0].Postponed || views[0].ID == again.ID || len(views[0].Blockers) != 2 {
		t.Fatalf("resumed %v %+v", err, views)
	}
	if err := s.CanApplyUpdate(views[0].ID); !errors.Is(err, ErrUpdateBlocked) {
		t.Errorf("resuming approved something: %v", err)
	}
	if len(s.Postponements()) != 1 {
		t.Error("resuming alone ended the postponement")
	}
	markReviewed(t, s, views[0], "acme/go-profiling")
	markReviewed(t, s, views[0], "acme/format-on-write")
	if _, err := s.ApplyUpdate(context.Background(), views[0].ID, "", nil); err != nil {
		t.Fatal(err)
	}
	if len(s.Postponements()) != 0 {
		t.Error("still postponed after it was applied")
	}
}

// A ref that moved on after the postponement names another revision,
// which shows as an ordinary update beside the postponed one.
func TestNewerRevisionThanThePostponedOneShows(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	bump(t, src, "v2")
	old := checkOne(t, s)
	if err := s.PostponeUpdate(old.ID, ""); err != nil {
		t.Fatal(err)
	}
	bump(t, src, "v3")
	u := checkOne(t, s)
	if u.Postponed || u.ProposedPins[0] == old.ProposedPins[0] {
		t.Fatalf("update %+v", u)
	}
	if p := s.Postponements(); len(p) != 1 || p[0].Pins[0] != old.ProposedPins[0] {
		t.Errorf("the postponed revision is gone: %+v", p)
	}
}

func TestPostponeRefusals(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	if err := s.PostponeUpdate("nope", ""); !errors.Is(err, ErrUnknownUpdate) {
		t.Error(err)
	}
	// a hand edit: only files differ, at the pin the source has
	own := filepath.Join(repo, "upstream/acme/skills/go-profiling/SKILL.md")
	data, err := os.ReadFile(own)
	if err != nil {
		t.Fatal(err)
	}
	write(t, own, string(data)+"edited\n")
	u := checkOne(t, s)
	if err := s.PostponeUpdate(u.ID, ""); err == nil || !strings.Contains(err.Error(), "no revision to postpone") {
		t.Errorf("same pin: %v", err)
	}
	write(t, own, string(data))

	bump(t, src, "v2")
	u = checkOne(t, s)
	if err := s.PostponeUpdate(u.ID, strings.Repeat("x", 3000)); err == nil {
		t.Error("accepted a reason over the limit")
	}
	write(t, own, string(data)+"edited\n")
	if err := s.PostponeUpdate(u.ID, ""); !errors.Is(err, ErrStaleUpdate) {
		t.Errorf("stale: %v", err)
	}
	if len(s.Postponements()) != 0 {
		t.Error("a refused postponement is recorded")
	}
}

// matrix: block
func TestPostponeThatCannotBeRecordedKeepsTheUpdate(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	bump(t, src, "v2")
	u := checkOne(t, s)
	path := core.HistoryPath(home, repo)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.PostponeUpdate(u.ID, ""); err == nil {
		t.Fatal("a postponement nobody recorded succeeded")
	}
	if got := s.Updates(); len(got) != 1 || got[0].ID != u.ID || got[0].Stale {
		t.Errorf("updates %+v", got)
	}
}
