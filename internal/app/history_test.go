package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/history"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/vet"
)

func historyOf(t *testing.T, s *Session, source string) HistoryView {
	t.Helper()
	views, err := s.History(source)
	if err != nil || len(views) != 1 {
		t.Fatalf("history of %s: %v %+v", source, err, views)
	}
	return views[0]
}

// A browser apply records the pins, the components, the approvals it
// wrote and the reason, and a new session reads them back.
func TestApplyIsRecordedAndSurvivesARestart(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	old := readPins(t, repo)["upstream/acme"]
	bump(t, src, "v2")
	u := checkOne(t, s)
	markReviewed(t, s, u, "acme/go-profiling")
	markReviewed(t, s, u, "acme/format-on-write")
	if n := len(historyOf(t, s, "acme").Entries); n != 1 { // updEnv's first update
		t.Fatalf("%d entries before the apply: a check or review was recorded", n)
	}
	if _, err := s.ApplyUpdate(context.Background(), u.ID, " needed for go 1.27 ", nil); err != nil {
		t.Fatal(err)
	}

	v := historyOf(t, load(t, repo, home), "acme")
	if len(v.Entries) != 2 || v.Untracked || v.Problem != "" {
		t.Fatalf("history %+v", v)
	}
	e := v.Entries[0]
	if e.Kind != "update" || e.Outcome != "applied" || e.Note != "needed for go 1.27" || e.At.IsZero() ||
		e.From[0].SHA != old || e.To[0].SHA != u.ProposedPins[0].SHA || e.Proposed[0].SHA != e.To[0].SHA {
		t.Errorf("entry %+v", e)
	}
	if len(e.Components) != 2 || e.Components[0].ID != "skills/acme/format-on-write" || !e.Components[0].Approved || e.Components[1].Change != ChangeChanged {
		t.Errorf("components %+v", e.Components)
	}
}

// A ledger write that fails after the pin moved is recorded as it
// happened: the new pin, the failure, and only the approvals written.
func TestFailedLedgerWriteIsRecordedAsPartial(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	bump(t, src, "v2")
	u := checkOne(t, s)
	markReviewed(t, s, u, "acme/go-profiling")
	markReviewed(t, s, u, "acme/format-on-write")
	writes := 0
	appendLedger = func(repo string, e vet.Entry) error {
		if writes++; writes > 1 {
			return errors.New("disk full")
		}
		return vet.Append(repo, e)
	}
	t.Cleanup(func() { appendLedger = vet.Append })
	if _, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); err == nil {
		t.Fatal("the apply succeeded")
	}
	e := historyOf(t, s, "acme").Entries[0]
	if e.Outcome != "partial" || e.To[0].SHA != u.ProposedPins[0].SHA || e.Error != "writing an approval failed: see the output of the run" {
		t.Fatalf("entry %+v", e)
	}
	if approved := len(needsReview(s)); approved != 1 || e.Components[0].Approved == e.Components[1].Approved {
		t.Errorf("components %+v with %d still to review, want one approval recorded", e.Components, approved)
	}
}

// A sync that fails is recorded with the reason and the pin it left.
func TestFailedSyncIsRecorded(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	old := readPins(t, repo)["upstream/acme"]
	if err := os.Rename(src, src+"-gone"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateSource(context.Background(), "acme", nil); err == nil {
		t.Fatal("the update succeeded")
	}
	e := historyOf(t, s, "acme").Entries[0]
	if e.Outcome != "failed" || e.From[0].SHA != old || e.To[0].SHA != old || e.Error == "" {
		t.Fatalf("entry %+v", e)
	}
}

// matrix: proceed
func TestUpdateGoesOnWithoutAHistory(t *testing.T) {
	repo, home, src := updEnv(t)
	path := core.HistoryPath(home, repo)

	// missing: the next change starts a new one
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	s := load(t, repo, home)
	if v := historyOf(t, s, "acme"); len(v.Entries) != 0 || v.Untracked || v.Problem != "" {
		t.Fatalf("missing history reads as %+v", v)
	}
	bump(t, src, "v2")
	if _, err := s.UpdateSource(context.Background(), "acme", nil); err != nil {
		t.Fatal(err)
	}
	if n := len(historyOf(t, s, "acme").Entries); n != 1 {
		t.Fatalf("%d entries", n)
	}

	// not writable: the update lands and its report says so
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "in-the-way"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := readPins(t, repo)["upstream/acme"]
	bump(t, src, "v3")
	rep, err := s.UpdateSource(context.Background(), "acme", nil)
	if err != nil || len(rep.Lines) != 1 || rep.Unrecorded == "" || !strings.Contains(rep.Lines[0], "not recorded in the source history") {
		t.Fatalf("update = %v %+v", err, rep)
	}
	if readPins(t, repo)["upstream/acme"] == before {
		t.Error("the pin did not move")
	}
	if _, err := load(t, repo, home).Run("check"); err != nil {
		t.Errorf("check with an unreadable history: %v", err)
	}
	if v := historyOf(t, s, "acme"); v.Problem == "" || len(v.Entries) != 0 {
		t.Errorf("unreadable history reads as %+v", v)
	}
}

// matrix: block
func TestHistoryNeverApprovesADigest(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	bump(t, src, "v2")
	u := checkOne(t, s)
	markReviewed(t, s, u, "acme/go-profiling")
	markReviewed(t, s, u, "acme/format-on-write")
	if _, err := s.ApplyUpdate(context.Background(), u.ID, "", nil); err != nil {
		t.Fatal(err)
	}
	// the history still says both were approved; the ledger is gone
	if err := os.Remove(vet.LedgerPath(repo)); err != nil {
		t.Fatal(err)
	}
	s = load(t, repo, home)
	if e := historyOf(t, s, "acme").Entries[0]; !e.Components[0].Approved || !e.Components[1].Approved {
		t.Fatalf("entry %+v", e)
	}
	if got := needsReview(s); len(got) != 2 {
		t.Errorf("needs review %v, want both", got)
	}
	if _, err := s.Run("install"); !errors.Is(err, vet.ErrUnapproved) {
		t.Errorf("install = %v, want the approval gate", err)
	}
}

// A pin that moved without a record (a git pull, an older tool) shows.
func TestPinMovedOutsideTheHistoryIsMarked(t *testing.T) {
	repo, home, _ := updEnv(t)
	s := load(t, repo, home)
	if historyOf(t, s, "acme").Untracked {
		t.Fatal("untracked after a recorded update")
	}
	lock := manifest.LockPath(repo)
	data, err := os.ReadFile(lock)
	if err != nil {
		t.Fatal(err)
	}
	next, err := manifest.SetLockPins(data, map[string]string{"acme": strings.Repeat("c", 40)})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock, next, 0o644); err != nil {
		t.Fatal(err)
	}
	if !historyOf(t, s, "acme").Untracked {
		t.Error("a pin no record left is not marked")
	}
	if _, err := s.History("nosuch"); err == nil {
		t.Error("history of an undeclared source without records")
	}
}

// An add is recorded too, one that was undone included.
func TestAddIsRecorded(t *testing.T) {
	repo, home, src := updEnv(t)
	s := load(t, repo, home)
	write(t, filepath.Join(src, "extra/late/SKILL.md"), "---\nname: late\ndescription: late\n---\n")
	commitAll(t, src)
	b, err := s.Browse(context.Background(), src, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(context.Background(), b, "more", []string{"extra/late"}); err != nil {
		t.Fatal(err)
	}
	e := historyOf(t, s, "more").Entries[0]
	if e.Kind != string(history.Add) || e.Outcome != "applied" || len(e.From) != 0 || e.To[0].SHA != b.Commit || len(e.Components) != 1 {
		t.Fatalf("entry %+v", e)
	}
	b.Commit = strings.Repeat("d", 40) // no such commit: the fetch fails
	if _, err := s.Add(context.Background(), b, "gone", []string{"extra/late"}); err == nil {
		t.Fatal("added a commit that does not exist")
	}
	e = historyOf(t, s, "gone").Entries[0]
	if e.Outcome != "failed" || len(e.To) != 0 || e.Proposed[0].SHA != b.Commit {
		t.Errorf("entry %+v", e)
	}
}
